package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config 全局配置。开发/部署通过 config.json 切换照片根目录。
type Config struct {
	PhotosRoot string   `json:"photos_root"`
	CacheDir   string   `json:"cache_dir"`
	TrashDir   string   `json:"trash_dir"`
	DBPath     string   `json:"db_path"`
	Listen     string   `json:"listen"`
	ThumbSizes []int    `json:"thumb_sizes"`
	MediaExts  []string `json:"media_exts"`
	CR2Tool    string   `json:"cr2_tool"`
}

var C Config

func Load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &C); err != nil {
		return err
	}
	base := filepath.Dir(path)
	resolve := func(p string) string {
		if p == "" {
			return p
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		return filepath.Clean(p)
	}
	C.PhotosRoot = resolve(C.PhotosRoot)
	C.CacheDir = resolve(C.CacheDir)
	C.TrashDir = resolve(C.TrashDir)
	C.DBPath = resolve(C.DBPath)
	if len(C.ThumbSizes) == 0 {
		C.ThumbSizes = []int{320, 1024}
	}
	if len(C.MediaExts) == 0 {
		C.MediaExts = []string{".jpg", ".jpeg", ".png", ".heic", ".heif", ".cr2", ".mp4", ".mov", ".avi", ".mts"}
	}
	if err := os.MkdirAll(C.CacheDir, 0755); err != nil {
		return err
	}
	return os.MkdirAll(C.TrashDir, 0755)
}

// IsMedia 判断是否纳入媒体库的扩展名。
func IsMedia(ext string) bool {
	for _, e := range C.MediaExts {
		if e == ext {
			return true
		}
	}
	return false
}
