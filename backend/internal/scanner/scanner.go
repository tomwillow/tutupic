package scanner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // 注册 jpeg 文件头解析（DecodeConfig 用）
	_ "image/png"  // 注册 png 文件头解析
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/rwcarlsen/goexif/exif"
	"github.com/rwcarlsen/goexif/tiff"
	"golang.org/x/sys/unix"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

// Scanner 负责索引：全量扫描 + inotify 增量。
type Scanner struct {
	stopCh chan struct{}

	// muted 是重命名操作的 inotify 抑制表：key 为相对路径（/ 分隔），
	// value 为抑制到期时间。重命名先改磁盘、再在事务里手动 UPDATE DB path，
	// 期间 inotify 会发出 MOVED_FROM/MOVED_TO，若不加抑制会把手动更新覆盖成
	// 「删旧 + 建新」，导致 taken_at/sha256 等元数据丢失、缩略图缓存错位。
	mu    sync.Mutex
	muted map[string]time.Time
}

func New() *Scanner {
	return &Scanner{stopCh: make(chan struct{}), muted: map[string]time.Time{}}
}

// MutePaths 在 d 时长内抑制这些相对路径（/ 分隔）的 inotify 事件。
// 应在触发文件系统变更前调用，确保事件到达时抑制已生效。
func (s *Scanner) MutePaths(rels []string, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	until := time.Now().Add(d)
	for _, r := range rels {
		s.muted[filepath.ToSlash(r)] = until
	}
}

// isMuted 判断相对路径当前是否处于抑制期；到期条目顺手清理。
func (s *Scanner) isMuted(rel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.muted[filepath.ToSlash(rel)]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(s.muted, rel)
		return false
	}
	return true
}

// ScanFull 全量扫描照片根目录，只索引不搬文件。
// onAsset 回调让调用方在入库后决定是否入队缩略图任务。
func (s *Scanner) ScanFull(onAsset func(*db.Asset)) error {
	root := config.C.PhotosRoot
	log.Printf("[scan] 全量扫描开始: %s", root)
	count := 0
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // 单文件错误不中断全量扫描
		}
		if info.IsDir() {
			base := filepath.Base(path)
			if strings.HasPrefix(base, ".") && path != root {
				return filepath.SkipDir // 隐藏目录（含派生/回收站）不进
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if !config.IsMedia(ext) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if db.IsExcludedPath(rel) {
			return nil
		}
		a, err := BuildAsset(rel, path, info, ext)
		if err != nil {
			log.Printf("[scan] 跳过 %s: %v", rel, err)
			return nil
		}
		if err := db.UpsertAsset(a); err != nil {
			log.Printf("[scan] 入库失败 %s: %v", rel, err)
			return nil
		}
		if onAsset != nil {
			onAsset(a)
		}
		count++
		if count%500 == 0 {
			log.Printf("[scan] 已索引 %d ...", count)
		}
		return nil
	})
	log.Printf("[scan] 全量扫描完成: %d 个媒体文件", count)
	return err
}

func BuildAsset(rel, abs string, info os.FileInfo, ext string) (*db.Asset, error) {
	a := &db.Asset{
		Path:      rel,
		Mtime:     info.ModTime().Unix(),
		MtimeNS:   info.ModTime().UnixNano(),
		SizeBytes: info.Size(),
		IndexedAt: time.Now().Unix(),
		TakenAt:   info.ModTime().Unix(),
	}
	switch ext {
	case ".mp4", ".mov", ".avi", ".mts":
		a.MediaType = "video"
	case ".cr2":
		a.MediaType = "cr2"
	default:
		a.MediaType = "image"
	}
	// EXIF：拍摄时间 + 全量字段（JSON）
	exifJSON := map[string]interface{}{}
	var x *exif.Exif
	if f, err := os.Open(abs); err == nil {
		x, _ = exif.Decode(f)
		f.Close()
	}
	if x != nil {
		if t, err := x.DateTime(); err == nil {
			// EXIF 时间合理性校验：年份须在 1990..当前年+1，否则回退 mtime
			y := t.Year()
			nowYear := time.Now().Year()
			if y >= 1990 && y <= nowYear+1 {
				a.TakenAt = t.Unix()
			}
		}
		// 全量 tag 存 JSON，为未来地图/人物视图预留
		x.Walk(walkFunc(func(name exif.FieldName, tag *tiff.Tag) error {
			if tag == nil {
				return nil
			}
			v, err := tag.StringVal()
			if err == nil {
				exifJSON[string(name)] = v
			}
			return nil
		}))
	}
	// HEIC 的 EXIF 嵌在 ISOBMFF 的 meta/item 里，goexif 解不开；
	// 用镜像自带的 exiftool 读取，修复 taken_at 回退 mtime 导致的时间线分组偏差。
	if isHeif(ext) {
		a.TakenAt, exifJSON = readHEICExif(abs, a.TakenAt)
	}

	// 尺寸：视频跳过；图片优先读文件头（image.DecodeConfig，代价极小），
	// 失败（HEIC 等无 Go 解码器的格式）回退 EXIF 像素尺寸 tag；
	// CR2 无 Go 解码器且 goexif 解不开，用 dcraw -i 快速识别（不解码像素）。
	if a.MediaType != "video" {
		if w, h := headerDims(abs); w > 0 && h > 0 {
			a.Width, a.Height = w, h
		} else if a.MediaType == "cr2" {
			a.Width, a.Height = dcrawDims(abs)
		} else if isHeif(ext) {
			a.Width, a.Height = heicDims(abs)
			applyHEICExifDims(a, exifJSON)
		} else if x != nil {
			if t, err := x.Get(exif.PixelXDimension); err == nil {
				if v, err := t.Int(0); err == nil {
					a.Width = v
				}
			}
			if t, err := x.Get(exif.PixelYDimension); err == nil {
				if v, err := t.Int(0); err == nil {
					a.Height = v
				}
			}
		}
	}
	b, _ := json.Marshal(exifJSON)
	a.ExifJSON = string(b)
	// hash 缓存：常规扫描不预回填全库 hash（避免启动时读满 293GiB）；
	// 指纹未变则沿用已有 hash，指纹变化则清空旧 hash 等待按需重算。
	if db.DB != nil {
		if old, err := db.GetByPath(rel); err == nil {
			if !NeedsRehash(old.SHA256, old.MtimeNS, old.SizeBytes, a.MtimeNS, a.SizeBytes) {
				a.SHA256 = old.SHA256
			}
		}
	}
	return a, nil
}

// NeedsRehash 判断 DB 缓存的 sha256 是否已失效。
// (mtime_ns, size_bytes) 只是缓存失效判据，绝不能当作重复判据。
func NeedsRehash(cachedSHA string, cachedNS, cachedSize, curNS, curSize int64) bool {
	return cachedSHA == "" || cachedNS != curNS || cachedSize != curSize
}

// EnsureHash 按需计算文件 SHA256 并写回 DB：
// 指纹未变且已有 hash 时直接命中缓存，否则流式计算并回填，让后续重复扫描越来越快。
func EnsureHash(rel, abs string) (string, error) {
	fi, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	ns, size := fi.ModTime().UnixNano(), fi.Size()
	if db.DB != nil {
		if old, err := db.GetByPath(rel); err == nil {
			if !NeedsRehash(old.SHA256, old.MtimeNS, old.SizeBytes, ns, size) {
				return old.SHA256, nil
			}
		}
	}
	h, err := HashFile(abs)
	if err != nil {
		return "", err
	}
	if db.DB != nil {
		_ = db.SetAssetHash(rel, h, ns)
	}
	return h, nil
}

// headerDims 只读文件头解析图片宽高（image.DecodeConfig 不解码像素数据，
// 每张图仅读几十字节，对 2 万+ 张的全量扫描几乎零成本）。
func headerDims(abs string) (int, int) {
	f, err := os.Open(abs)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0
	}
	// 防御极端脏数据（例如把非图片当图片索引）
	const maxDim = 100000
	if cfg.Width > maxDim || cfg.Height > maxDim {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// dcrawDims 用 dcraw -i 快速识别 CR2 尺寸（只读元数据，不解码像素）。
// dcraw 需系统安装；失败返回 0,0（与未提取一致，不阻塞扫描）。
func dcrawDims(abs string) (int, int) {
	tool := "dcraw"
	if config.C.CR2Tool != "" && config.C.CR2Tool != "auto" {
		tool = config.C.CR2Tool
	}
	if _, err := exec.LookPath(tool); err != nil {
		return 0, 0
	}
	cmd := exec.Command(tool, "-i", "-v", abs)
	out, err := cmd.Output()
	if err != nil {
		return 0, 0
	}
	return parseDcrawDims(string(out))
}

// parseDcrawDims 从 dcraw -i -v 输出解析 "Image size:  W x H" 行。
func parseDcrawDims(out string) (int, int) {
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "Image size:") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "Image size:"))
		if len(fields) < 3 || fields[1] != "x" {
			return 0, 0
		}
		w, err1 := strconv.Atoi(fields[0])
		h, err2 := strconv.Atoi(fields[2])
		if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
			return 0, 0
		}
		return w, h
	}
	return 0, 0
}

func isHeif(ext string) bool {
	return ext == ".heic" || ext == ".heif"
}

// applyHEICExifDims 优先采用 exiftool 读到的主图尺寸。
// HEIC 的 ispe 可能先命中内嵌缩略图（如 512x512），不能代表主图分辨率。
func applyHEICExifDims(a *db.Asset, fields map[string]interface{}) {
	if w, ok := intField(fields, "IFD0:ImageWidth", "File:ImageWidth"); ok {
		a.Width = w
	}
	if h, ok := intField(fields, "IFD0:ImageHeight", "File:ImageHeight"); ok {
		a.Height = h
	}
}

func intField(fields map[string]interface{}, keys ...string) (int, bool) {
	for _, k := range keys {
		switch v := fields[k].(type) {
		case float64:
			if v > 0 && v == float64(int(v)) {
				return int(v), true
			}
		case string:
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n, true
			}
		case int:
			if v > 0 {
				return v, true
			}
		}
	}
	return 0, false
}

// readHEICExif 用 exiftool 读取 HEIC 的完整 EXIF JSON，并返回 taken_at。
// 工具缺失、命令失败或输出异常时静默回退 mtime，不阻塞索引。
func readHEICExif(abs string, mtime int64) (int64, map[string]interface{}) {
	fallback := map[string]interface{}{}
	if _, err := exec.LookPath("exiftool"); err != nil {
		return mtime, fallback
	}
	out, err := exec.Command("exiftool", "-j", "-a", "-G1", abs).Output()
	if err != nil {
		return mtime, fallback
	}
	fields, err := parseExiftoolJSON(out)
	if err != nil {
		return mtime, fallback
	}
	return pickTakenAt(fields, mtime), fields
}

// parseExiftoolJSON 解析 exiftool -j 的数组输出，保留 group 前缀并剔除本机路径字段。
func parseExiftoolJSON(data []byte) (map[string]interface{}, error) {
	var rows []map[string]interface{}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return map[string]interface{}{}, nil
	}
	delete(rows[0], "SourceFile")
	return rows[0], nil
}

// pickTakenAt 按 DateTimeOriginal → CreateDate → mtime 的顺序取拍摄时间。
// EXIF 时间没有时区，沿用 goexif 的 UTC 解析口径，保证 JPG 与 HEIC 分组一致。
func pickTakenAt(fields map[string]interface{}, mtime int64) int64 {
	for _, key := range []string{"ExifIFD:DateTimeOriginal", "DateTimeOriginal", "ExifIFD:CreateDate", "CreateDate"} {
		v, ok := fields[key].(string)
		if !ok || v == "" {
			continue
		}
		if t, err := time.Parse("2006:01:02 15:04:05", v); err == nil {
			return t.Unix()
		}
	}
	return mtime
}

// heicDims 读 HEIC/HEIF 文件并解析 ISOBMFF 容器里的 ispe 属性盒拿宽高。
// 路径：meta(full box) → iprp → ipco → ispe(full box: ver+flags + width + height)。
// HEIC 一般几十 KB 到几 MB，整读代价可接受；解析失败返回 0,0。
func heicDims(abs string) (int, int) {
	data, err := os.ReadFile(abs)
	if err != nil {
		return 0, 0
	}
	return parseHeicDims(data)
}

// parseHeicDims 遍历 ISOBMFF 盒结构找第一个 ispe，返回其宽高。
func parseHeicDims(data []byte) (int, int) {
	w, h := walkIspe(data, 0, len(data))
	return w, h
}

// walkIspe 在 [off,end) 区间内递归寻找 ispe 盒。
func walkIspe(data []byte, off, end int) (int, int) {
	for off+8 <= end {
		size := int(be32(data[off:]))
		typ := string(data[off+4 : off+8])
		hdr := 8
		if size == 1 { // largesize（64 位）
			if off+16 > end {
				return 0, 0
			}
			size = int(be64(data[off+8:]))
			hdr = 16
		}
		if size < hdr || off+size > end {
			return 0, 0
		}
		body := off + hdr
		switch typ {
		case "meta": // full box：跳过 version+flags 4 字节
			if w, h := walkIspe(data, body+4, off+size); w > 0 {
				return w, h
			}
		case "iprp", "ipco": // 普通容器盒
			if w, h := walkIspe(data, body, off+size); w > 0 {
				return w, h
			}
		case "ispe": // full box：ver+flags(4) + width(4) + height(4)
			if body+12 <= off+size {
				w := int(be32(data[body+4:]))
				h := int(be32(data[body+8:]))
				if w > 0 && h > 0 {
					return w, h
				}
			}
		}
		off += size
	}
	return 0, 0
}

func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func be64(b []byte) uint64 {
	return uint64(be32(b[:4]))<<32 | uint64(be32(b[4:]))
}

// HashFile 计算文件 SHA256（查重和缓存 key 用）。大文件流式计算。
func HashFile(abs string) (string, error) {
	f, err := os.Open(abs)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Watch 用 inotify 监听照片根目录的增删改，增量更新索引。
// 注意：派生目录不在照片树内，回收站也不在，所以不会自触发循环。
func (s *Scanner) Watch(onChange func(rel string, removed bool)) error {
	root := config.C.PhotosRoot
	fd, err := unix.InotifyInit()
	if err != nil {
		return fmt.Errorf("inotify init: %w", err)
	}
	mask := uint32(unix.IN_CREATE | unix.IN_MOVED_TO | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_CLOSE_WRITE | unix.IN_ISDIR)
	// wd -> 该 watch 对应的绝对目录，用于把事件 name 还原成完整路径
	wd2dir := map[int32]string{}
	addWatch := func(dir string) {
		wd, err := unix.InotifyAddWatch(fd, dir, mask)
		if err == nil {
			wd2dir[int32(wd)] = dir
		}
	}
	addWatch(root)
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || !info.IsDir() || path == root {
			return nil
		}
		if strings.HasPrefix(filepath.Base(path), ".") {
			return filepath.SkipDir
		}
		addWatch(path)
		return nil
	})

	buf := make([]byte, 64*1024)
	go func() {
		for {
			n, err := unix.Read(fd, buf)
			if err != nil || n < unix.SizeofInotifyEvent {
				select {
				case <-s.stopCh:
					unix.Close(fd)
					return
				default:
					continue
				}
			}
			offset := 0
			for offset+unix.SizeofInotifyEvent <= n {
				ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[offset]))
				nameLen := int(ev.Len)
				name := ""
				if nameLen > 0 {
					end := offset + unix.SizeofInotifyEvent + nameLen
					if end <= n {
						name = string(bytesTrimZero(buf[offset+unix.SizeofInotifyEvent : end]))
					}
				}
				offset += unix.SizeofInotifyEvent + nameLen
				dir := wd2dir[ev.Wd]
				if dir == "" || name == "" || strings.HasPrefix(name, ".") {
					continue
				}
				abs := filepath.Join(dir, name)
				// 新目录：加 watch（目录创建事件）
				if ev.Mask&unix.IN_ISDIR != 0 && ev.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 {
					addWatch(abs)
					continue
				}
				ext := strings.ToLower(filepath.Ext(name))
				if !config.IsMedia(ext) {
					continue
				}
				rel, err := filepath.Rel(root, abs)
				if err != nil {
					continue
				}
				relSlash := filepath.ToSlash(rel)
				// 重命名抑制窗口：这段时间内跳过手动维护 DB 的路径，
				// 避免 inotify 的 MOVED_FROM/MOVED_TO 覆盖事务里的 path UPDATE。
				if s.isMuted(relSlash) {
					continue
				}
				removed := ev.Mask&(unix.IN_DELETE|unix.IN_MOVED_FROM) != 0
				if onChange != nil {
					onChange(relSlash, removed)
				}
			}
		}
	}()
	return nil
}

// walkFunc 把函数适配成 exif.Walker 接口。
type walkFunc func(exif.FieldName, *tiff.Tag) error

func (f walkFunc) Walk(name exif.FieldName, tag *tiff.Tag) error { return f(name, tag) }

func bytesTrimZero(b []byte) []byte {
	for len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return b
}

func (s *Scanner) Stop() { close(s.stopCh) }
