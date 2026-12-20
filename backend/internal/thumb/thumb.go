package thumb

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

const (
	videoTimeout    = 120 * time.Second
	blackThreshold  = 32
	blackPixelRatio = 0.98
	frameWidth      = 64
	frameHeight     = 36
)

var (
	pathLocks  sync.Map // map[string]*sync.Mutex，防止同路径并发生成和清理
	videoSlots = make(chan struct{}, 2)
)

// Generate 为资产生成多级缩略图。文件大小和 mtime 参与缓存键，覆盖同名文件后自动失效。
func Generate(a *db.Asset) (string, error) {
	if err := Refresh(a); err != nil {
		return "", err
	}
	lock := pathLock(a.Path)
	lock.Lock()
	defer lock.Unlock()

	hash, err := hashPath(a.Path)
	if err != nil {
		return "", err
	}
	fp := fingerprint(a)
	var img image.Image
	abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(a.Path))
	if a.MediaType == "video" {
		img, err = decodeVideo(abs)
	} else {
		img, err = decode(abs, a.MediaType)
	}
	if err != nil {
		return "", err
	}

	current := make(map[string]bool, len(config.C.ThumbSizes))
	var outPath string
	for _, size := range config.C.ThumbSizes {
		outPath = cachePath(hash, fp, size)
		current[outPath] = true
		if info, err := os.Stat(outPath); err == nil && info.Size() > 0 {
			continue
		}
		if err := writeJPEG(outPath, resize(img, size)); err != nil {
			return "", err
		}
	}
	// 只有所有尺寸都成功后，才清理同路径的旧版本及旧版路径哈希缓存。
	cleanupOldCaches(hash, current)
	return outPath, nil
}

// Refresh 以文件现场信息刷新指纹，避免使用扫描后过期的数据库大小/mtime。
func Refresh(a *db.Asset) error {
	if a == nil || a.Path == "" {
		return fmt.Errorf("资产路径为空")
	}
	fi, err := os.Stat(filepath.Join(config.C.PhotosRoot, filepath.FromSlash(a.Path)))
	if err != nil {
		return err
	}
	a.SizeBytes = fi.Size()
	a.Mtime = fi.ModTime().Unix()
	a.MtimeNS = fi.ModTime().UnixNano()
	return nil
}

// CacheAbsPath 由资产指纹和尺寸定位缓存文件。
func CacheAbsPath(a *db.Asset, size int) string {
	if a == nil {
		return ""
	}
	hash, err := hashPath(a.Path)
	if err != nil {
		return ""
	}
	return cachePath(hash, fingerprint(a), size)
}

func fingerprint(a *db.Asset) string {
	// v3：改用纳秒级 mtime。连续快速编辑时文件 size 可能回到相同值（如 180° 连转两次
	// 回到原图），且落在该秒的同一秒内——秒级 mtime + size 会碰撞，导致缩略图缓存不失效，
	// 表现为"保存后缩略图仍是旧方向、放大加载原图才看到新方向"。
	// MtimeNS 为 0 的旧调用（如未走 Refresh 的构造）回退到秒级 * 1e9，行为等价且安全。
	mt := a.MtimeNS
	if mt == 0 {
		mt = a.Mtime * int64(time.Second)
	}
	return "v3-" + strconv.FormatInt(a.SizeBytes, 10) + "-" + strconv.FormatInt(mt, 10)
}

func pathLock(path string) *sync.Mutex {
	v, _ := pathLocks.LoadOrStore(path, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func hashPath(rel string) (string, error) {
	h := sha256.Sum256([]byte(rel))
	return hex.EncodeToString(h[:]), nil
}

func cacheDir(hash string) string {
	return filepath.Join(config.C.CacheDir, hash[:2], hash[2:4], hash)
}

func cachePath(hash, fp string, size int) string {
	return filepath.Join(cacheDir(hash), fp+"_"+strconv.Itoa(size)+".jpg")
}

func cleanupOldCaches(hash string, current map[string]bool) {
	entries, _ := os.ReadDir(cacheDir(hash))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jpg") {
			continue
		}
		path := filepath.Join(cacheDir(hash), entry.Name())
		if !current[path] {
			_ = os.Remove(path)
		}
	}
	// 清理旧结构 cache/xx/yy/<hash>_<size>.jpg。
	parent := filepath.Dir(cacheDir(hash))
	entries, _ = os.ReadDir(parent)
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), hash+"_") && strings.HasSuffix(entry.Name(), ".jpg") {
			_ = os.Remove(filepath.Join(parent, entry.Name()))
		}
	}
}

func writeJPEG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".thumb-*.jpg")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 82}); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// decode 把源图解码为 image.Image。
func decode(abs, mediaType string) (image.Image, error) {
	if mediaType == "cr2" {
		return decodeCR2(abs)
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// decodeCR2 用 dcraw 把 CR2 转 PPM 再解码。
func decodeCR2(abs string) (image.Image, error) {
	tool := "dcraw"
	if config.C.CR2Tool != "" && config.C.CR2Tool != "auto" {
		tool = config.C.CR2Tool
	}
	if _, err := exec.LookPath(tool); err != nil {
		return nil, fmt.Errorf("CR2 需要 %s，请先安装 libraw-tools: %w", tool, err)
	}
	cmd := exec.Command(tool, "-c", "-q", "3", abs)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("dcraw 失败: %w", err)
	}
	img, _, err := image.Decode(&out)
	if err != nil {
		return nil, fmt.Errorf("dcraw 输出解码失败（需 PPM 解码器）: %w", err)
	}
	return img, nil
}

func resize(img image.Image, size int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= size && h <= size {
		return img
	}
	var nw, nh int
	if w > h {
		nw, nh = size, h*size/w
	} else {
		nw, nh = w*size/h, size
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// IsCR2ToolAvailable 检查 CR2 转码工具是否就绪。
func IsCR2ToolAvailable() bool {
	if config.C.CR2Tool != "" && config.C.CR2Tool != "auto" {
		_, err := exec.LookPath(config.C.CR2Tool)
		return err == nil
	}
	for _, t := range []string{"dcraw", "darktable-cli"} {
		if _, err := exec.LookPath(t); err == nil {
			return true
		}
	}
	return false
}

func init() {
	image.RegisterFormat("ppm", "P6", decodePPM, decodePPMConfig)
}

func decodePPMConfig(r io.Reader) (image.Config, error) {
	header, err := readPPMHeader(bufio.NewReader(r))
	if err != nil {
		return image.Config{}, err
	}
	return image.Config{Width: header.w, Height: header.h, ColorModel: color.RGBAModel}, nil
}

func decodePPM(r io.Reader) (image.Image, error) {
	br := bufio.NewReader(r)
	h, err := readPPMHeader(br)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, h.w, h.h))
	data := make([]byte, h.w*h.h*3)
	if _, err := io.ReadFull(br, data); err != nil {
		return nil, err
	}
	i := 0
	for y := 0; y < h.h; y++ {
		for x := 0; x < h.w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: data[i], G: data[i+1], B: data[i+2], A: 255})
			i += 3
		}
	}
	return img, nil
}

type ppmHeader struct{ w, h int }

func readPPMHeader(br *bufio.Reader) (ppmHeader, error) {
	tokens := make([]string, 0, 4)
	for len(tokens) < 4 {
		line, err := br.ReadString('\n')
		if err != nil && len(line) == 0 {
			return ppmHeader{}, err
		}
		for _, f := range strings.Fields(line) {
			if strings.HasPrefix(f, "#") {
				break
			}
			tokens = append(tokens, f)
		}
	}
	if tokens[0] != "P6" {
		return ppmHeader{}, fmt.Errorf("不是 P6 PPM: %s", tokens[0])
	}
	w, _ := strconv.Atoi(tokens[1])
	h, _ := strconv.Atoi(tokens[2])
	if w <= 0 || h <= 0 {
		return ppmHeader{}, fmt.Errorf("PPM 尺寸非法 %dx%d", w, h)
	}
	return ppmHeader{w, h}, nil
}
