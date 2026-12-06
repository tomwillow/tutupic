package scanner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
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
}

func New() *Scanner {
	return &Scanner{stopCh: make(chan struct{})}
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
	if f, err := os.Open(abs); err == nil {
		if x, err := exif.Decode(f); err == nil {
			if t, err := x.DateTime(); err == nil {
				// EXIF 时间合理性校验：年份须在 1990..当前年+1，否则回退 mtime
				y := t.Year()
				nowYear := time.Now().Year()
				if y >= 1990 && y <= nowYear+1 {
					a.TakenAt = t.Unix()
				}
			}
			if w, err := x.Get(exif.ImageWidth); err == nil {
				_ = w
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
		f.Close()
	}
	b, _ := json.Marshal(exifJSON)
	a.ExifJSON = string(b)
	return a, nil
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
				removed := ev.Mask&(unix.IN_DELETE|unix.IN_MOVED_FROM) != 0
				if onChange != nil {
					onChange(filepath.ToSlash(rel), removed)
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
