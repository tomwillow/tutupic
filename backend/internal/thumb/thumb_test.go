package thumb

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

func setupCache(t *testing.T) {
	t.Helper()
	config.C.PhotosRoot = t.TempDir()
	config.C.CacheDir = t.TempDir()
	config.C.ThumbSizes = []int{320, 1024}
}

func solidFrame(pixel byte) []byte {
	data := make([]byte, frameBytes)
	for i := range data {
		data[i] = pixel
	}
	return data
}

func TestIsBlackFrameThreshold(t *testing.T) {
	if !isBlackFrame(solidFrame(32)) {
		t.Fatal("全暗帧应判定为黑帧")
	}
	data := solidFrame(0)
	for i := 0; i < frameBytes/100; i++ {
		data[i] = 255
	}
	if !isBlackFrame(data) {
		t.Fatal("1% 亮像素不应阻止 98% 黑帧判定")
	}
	for i := 0; i < frameBytes/20; i++ {
		data[i] = 255
	}
	if isBlackFrame(data) {
		t.Fatal("5% 亮像素应判定为非黑帧")
	}
}

func TestFindNonBlackStopsAtFirstNonBlackInIntro(t *testing.T) {
	calls := 0
	frame, err := findNonBlack(10, 20, 10, func(n int) ([]byte, error) {
		calls++
		if n == 3 {
			return solidFrame(255), nil
		}
		return solidFrame(0), nil
	})
	if err != nil || frame != 3 || calls != 4 {
		t.Fatalf("frame=%d calls=%d err=%v，期望首秒第 3 帧立即返回", frame, calls, err)
	}
}

func TestFindNonBlackBinarySearchPrefersSecondHalf(t *testing.T) {
	var sampled []int
	frame, err := findNonBlack(10, 10, 10, func(n int) ([]byte, error) {
		sampled = append(sampled, n)
		if n == 60 {
			return solidFrame(255), nil
		}
		return solidFrame(0), nil
	})
	if err != nil || frame != 60 {
		t.Fatalf("frame=%d err=%v", frame, err)
	}
	if len(sampled) != 11 || sampled[10] != 60 {
		t.Fatalf("首个中点应为 60，实际采样: %v", sampled)
	}
}

func TestFindNonBlackAllBlackReturnsFirstFrame(t *testing.T) {
	frame, err := findNonBlack(10, 10, 10, func(int) ([]byte, error) {
		return solidFrame(0), nil
	})
	if err != nil || frame != 0 {
		t.Fatalf("frame=%d err=%v", frame, err)
	}
}

func TestFingerprintCacheInvalidatesAndCleansOldVersions(t *testing.T) {
	setupCache(t)
	writeSource := func(width int) {
		t.Helper()
		img := image.NewRGBA(image.Rect(0, 0, width, 1))
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(config.C.PhotosRoot, "a.jpg"), buf.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeSource(1)
	a := &db.Asset{Path: "a.jpg", MediaType: "image"}
	oldPath, err := Generate(a)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := hashPath(a.Path)
	legacy := filepath.Join(filepath.Dir(cacheDir(hash)), hash+"_320.jpg")
	if err := os.WriteFile(legacy, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}

	writeSource(2)
	newTime := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(filepath.Join(config.C.PhotosRoot, "a.jpg"), newTime, newTime); err != nil {
		t.Fatal(err)
	}
	newPath, err := Generate(a)
	if err != nil {
		t.Fatal(err)
	}
	if oldPath == newPath {
		t.Fatal("文件大小/mtime 改变后缓存键必须变化")
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("旧版本缓存未清理: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("旧结构缓存未清理: %v", err)
	}
	if info, err := os.Stat(newPath); err != nil || info.Size() == 0 {
		t.Fatalf("新缓存不可用: %v", err)
	}
}

// 回归：连续快速编辑同一张图，文件 size 回到相同值（如 180° 连转两次回到原图），
// 且 mtime 落在同一秒内。秒级 mtime + size 的指纹会碰撞，导致缩略图缓存不失效，
// 表现为"保存后缩略图仍是旧方向、放大加载原图才看到新方向"。
// 指纹必须纳入纳秒级修改时间。
func TestFingerprintDistinguishesSubSecondMtime(t *testing.T) {
	setupCache(t)
	sec := time.Date(2026, 12, 17, 0, 33, 58, 0, time.UTC).Unix()
	// 同一秒、同一 size，仅纳秒不同
	a0 := &db.Asset{Path: "a.jpg", MediaType: "image", SizeBytes: 9337, Mtime: sec, MtimeNS: 410539143}
	a1 := &db.Asset{Path: "a.jpg", MediaType: "image", SizeBytes: 9337, Mtime: sec, MtimeNS: 825537608}

	if a0.Mtime != a1.Mtime {
		t.Fatalf("测试前提：秒级 Mtime 应相同，实际 %d vs %d", a0.Mtime, a1.Mtime)
	}
	if fingerprint(a0) == fingerprint(a1) {
		t.Fatalf("同一秒内不同纳秒 mtime 必须产生不同指纹，实际相同: %s", fingerprint(a0))
	}
}

func TestFailedGenerationKeepsOldCache(t *testing.T) {
	setupCache(t)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.C.PhotosRoot, "a.jpg"), buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	a := &db.Asset{Path: "a.jpg", MediaType: "image"}
	oldPath, err := Generate(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.C.PhotosRoot, "a.jpg"), []byte("broken"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(a); err == nil {
		t.Fatal("损坏图片应生成失败")
	}
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("失败后旧缓存被删除: %v", err)
	}
}

func TestIsHEICPath(t *testing.T) {
	cases := map[string]bool{
		"a.heic": true, "a.HEIC": true, "dir/a.HeIf": true,
		"a.jpg": false, "a.cr2": false, "a.heic.jpg": false, "heic": false,
	}
	for p, want := range cases {
		if got := isHEICPath(p); got != want {
			t.Errorf("isHEICPath(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestGenerateFullSizeJPEGKeepsOriginalDimensions(t *testing.T) {
	setupCache(t)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1600, 900)), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(config.C.PhotosRoot, "source.jpg")
	if err := os.WriteFile(src, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	a := &db.Asset{Path: "source.jpg", MediaType: "image"}
	out, err := GenerateFullSizeJPEG(a)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Size(); got.X != 1600 || got.Y != 900 {
		t.Fatalf("全尺寸派生图被缩放：got %dx%d, want 1600x900", got.X, got.Y)
	}
	if want := FullSizeCacheAbsPath(a); out != want {
		t.Fatalf("缓存路径不一致：got %s, want %s", out, want)
	}
}

func TestGenerateFullSizeJPEGCacheHitSurvivesSourceRemoval(t *testing.T) {
	setupCache(t)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 800, 600)), nil); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(config.C.PhotosRoot, "source.jpg")
	if err := os.WriteFile(src, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	a := &db.Asset{Path: "source.jpg", MediaType: "image"}
	if _, err := GenerateFullSizeJPEG(a); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateFullSizeJPEG(a); err != nil {
		t.Fatalf("缓存命中时不应再读源文件：%v", err)
	}
}

func TestDecodeHEICMissingToolReturnsClearError(t *testing.T) {
	t.Setenv("PATH", "")
	_, err := decodeHEIC(filepath.Join(t.TempDir(), "x.heic"))
	if err == nil || !strings.Contains(err.Error(), "heif-convert") {
		t.Fatalf("缺少 heif-convert 时应返回明确错误，got %v", err)
	}
}
