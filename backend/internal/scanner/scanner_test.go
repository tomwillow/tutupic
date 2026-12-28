package scanner

import (
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tutupic/internal/db"
)

// 生成一张指定尺寸的测试图片。
func makeImage(t *testing.T, path string, w, h int, jpg bool) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x % 255), uint8(y % 255), 128, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if jpg {
		if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 80}); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
}

// BuildAsset 必须把图片尺寸落到 Width/Height（此前一直是 0，
// 导致 timeline/files 接口全部返回 width=0）。
func TestBuildAssetExtractsDimensions(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name  string
		file  string
		ext   string
		w, h  int
		jpg   bool
		wantW int
		wantH int
	}{
		{"jpeg无EXIF", "DSC_0001.jpg", ".jpg", 640, 480, true, 640, 480},
		{"jpeg竖图", "竖 图+片.jpg", ".jpg", 480, 640, true, 480, 640},
		{"png", "pic.png", ".png", 1280, 720, false, 1280, 720},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(dir, c.file)
			makeImage(t, p, c.w, c.h, c.jpg)
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			rel := filepath.ToSlash(c.file)
			a, err := BuildAsset(rel, p, info, c.ext)
			if err != nil {
				t.Fatal(err)
			}
			if a.Width != c.wantW || a.Height != c.wantH {
				t.Errorf("%s: width/height = %d/%d, want %d/%d", c.file, a.Width, a.Height, c.wantW, c.wantH)
			}
			// 基本字段仍要正确
			if a.MediaType != "image" {
				t.Errorf("media_type = %s, want image", a.MediaType)
			}
			if a.Width != 0 && a.Height != 0 && a.TakenAt <= 0 {
				t.Errorf("taken_at 应有 mtime 兜底: %d", a.TakenAt)
			}
		})
	}
}

// 视频不解析静态尺寸（无 Go 解码器，交由后续播放器自适应），
// BuildAsset 不能因尝试解析而报错。
func TestBuildAssetVideoDimensionsAreZero(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "vid.mp4")
	if err := os.WriteFile(p, []byte("not a real mp4"), 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	a, err := BuildAsset("vid.mp4", p, info, ".mp4")
	if err != nil {
		t.Fatal(err)
	}
	if a.MediaType != "video" || a.Width != 0 || a.Height != 0 {
		t.Errorf("video: media=%s w=%d h=%d, want video/0/0", a.MediaType, a.Width, a.Height)
	}
}

// HEIC/HEIF（ISOBMFF 容器）宽高解析：goexif 和 image 包都解不了 HEIC，
// 必须自己遍历 meta→iprp→ipco→ispe 属性盒。
func TestParseHeicDims(t *testing.T) {
	ispe := makeBox("ispe", []byte{
		0, 0, 0, 0, // version + flags（full box）
		0, 0, 15, 192, // width  = 4032
		0, 0, 11, 208, // height = 3024
	})
	ipco := makeBox("ipco", ispe)
	iprp := makeBox("iprp", ipco)
	metaBody := append([]byte{0, 0, 0, 0}, iprp...) // meta 是 full box
	meta := makeBox("meta", metaBody)
	ftyp := makeBox("ftyp", []byte("heicmif3"))
	mdat := makeBox("mdat", []byte("fake-image-data"))
	data := append(append(append(ftyp, meta...), mdat...))

	w, h := parseHeicDims(data)
	if w != 4032 || h != 3024 {
		t.Errorf("parseHeicDims = %d/%d, want 4032/3024", w, h)
	}
	if w2, h2 := parseHeicDims([]byte("not a heic file at all")); w2 != 0 || h2 != 0 {
		t.Errorf("非 HEIC 数据应返回 0/0, got %d/%d", w2, h2)
	}
}

func makeBox(typ string, payload []byte) []byte {
	size := uint32(8 + len(payload))
	out := []byte{
		byte(size >> 24), byte(size >> 16), byte(size >> 8), byte(size),
		typ[0], typ[1], typ[2], typ[3],
	}
	return append(out, payload...)
}

// dcraw -i -v 输出解析：从 "Image size:" 行提取宽高。
func TestParseDcrawDims(t *testing.T) {
	out := `Filename: /data/photos/未整理/IMG_8679.CR2
Timestamp: Wed Jul  8 15:23:10 2020
Camera: Canon EOS 6D
ISO speed: 200
Shutter: 1/41.5 sec
Aperture: f/1.4
Focal length: 50.0 mm
Embedded ICC profile: no
Number of raw images: 1
Thumb size:  5472 x 3648
Full size:   5568 x 3708
Image size:  5496 x 3670
Output size: 5496 x 3670
Raw colors: 3
`
	w, h := parseDcrawDims(out)
	if w != 5496 || h != 3670 {
		t.Errorf("parseDcrawDims = %d/%d, want 5496/3670", w, h)
	}
	if w2, h2 := parseDcrawDims("no useful line here"); w2 != 0 || h2 != 0 {
		t.Errorf("无 Image size 行应返回 0/0, got %d/%d", w2, h2)
	}
}

// EXIF 兜底路径：非 jpeg/png 格式（如 HEIC）解析不了文件头时，
// 应从 EXIF PixelXDimension/PixelYDimension 取尺寸；无 EXIF 时不报错。
func TestBuildAssetUnsupportedFormatNoError(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "photo.heic")
	if err := os.WriteFile(p, []byte("fake heic bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	a, err := BuildAsset("photo.heic", p, info, ".heic")
	if err != nil {
		t.Fatalf("无法解析格式的图片不应报错: %v", err)
	}
	var _ *db.Asset = a
}

func TestParseExiftoolJSONKeepsGroupPrefixAndDropsSourceFile(t *testing.T) {
	data := []byte(`[{"SourceFile":"/data/photos/a.heic","ExifIFD:DateTimeOriginal":"2024:09:13 10:15:04","ExifIFD:CreateDate":"2024:09:13 10:15:04","IFD0:Make":"Xiaomi","IFD0:Model":"2211133C"}]`)
	fields, err := parseExiftoolJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["SourceFile"]; ok {
		t.Fatal("SourceFile 不应写入 exif_json")
	}
	if got := fields["ExifIFD:DateTimeOriginal"]; got != "2024:09:13 10:15:04" {
		t.Fatalf("group 前缀必须保留，got %v", got)
	}
	if got := fields["IFD0:Make"]; got != "Xiaomi" {
		t.Fatalf("IFD0:Make = %v", got)
	}
}

func TestPickTakenAtFallbackChain(t *testing.T) {
	mtime := int64(1700000000)
	want := time.Date(2024, 9, 13, 10, 15, 4, 0, time.UTC).Unix()
	cases := []struct {
		name   string
		fields map[string]interface{}
		want   int64
	}{
		{"DateTimeOriginal 优先", map[string]interface{}{"ExifIFD:DateTimeOriginal": "2024:09:13 10:15:04", "ExifIFD:CreateDate": "2020:01:01 00:00:00"}, want},
		{"缺失时 CreateDate 兜底", map[string]interface{}{"ExifIFD:CreateDate": "2024:09:13 10:15:04"}, want},
		{"DTO 非法时 CreateDate 兜底", map[string]interface{}{"ExifIFD:DateTimeOriginal": "bad", "ExifIFD:CreateDate": "2024:09:13 10:15:04"}, want},
		{"都缺失回退 mtime", map[string]interface{}{}, mtime},
		{"都非法回退 mtime", map[string]interface{}{"ExifIFD:DateTimeOriginal": "bad", "ExifIFD:CreateDate": "bad"}, mtime},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := pickTakenAt(c.fields, mtime); got != c.want {
				t.Fatalf("pickTakenAt = %d, want %d", got, c.want)
			}
		})
	}
}

func TestApplyHEICExifDimsPrefersMainImageSize(t *testing.T) {
	a := &db.Asset{Width: 512, Height: 512}
	applyHEICExifDims(a, map[string]interface{}{
		"IFD0:ImageWidth":  float64(3072),
		"File:ImageWidth":  float64(3072),
		"IFD0:ImageHeight": float64(4096),
		"File:ImageHeight": float64(4096),
	})
	if a.Width != 3072 || a.Height != 4096 {
		t.Fatalf("exiftool 主图尺寸应覆盖 ispe 缩略图尺寸：got %d/%d", a.Width, a.Height)
	}
}

func TestApplyHEICExifDimsKeepsFallbackWhenMissing(t *testing.T) {
	a := &db.Asset{Width: 512, Height: 512}
	applyHEICExifDims(a, map[string]interface{}{})
	if a.Width != 512 || a.Height != 512 {
		t.Fatalf("字段缺失时应保留 ispe 兜底尺寸：got %d/%d", a.Width, a.Height)
	}
}

func TestBuildAssetHEICExiftoolUnavailableFallsBackToMtime(t *testing.T) {
	t.Setenv("PATH", "")
	dir := t.TempDir()
	p := filepath.Join(dir, "photo.heic")
	if err := os.WriteFile(p, []byte("fake heic bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	a, err := BuildAsset("photo.heic", p, info, ".heic")
	if err != nil {
		t.Fatalf("exiftool 不可用不应阻塞扫描：%v", err)
	}
	if a.TakenAt != info.ModTime().Unix() {
		t.Fatalf("taken_at 应回退 mtime：got %d, want %d", a.TakenAt, info.ModTime().Unix())
	}
}

func TestNeedsRehash(t *testing.T) {
	cases := []struct {
		name                    string
		cachedSHA               string
		cachedNS, cachedSize    int64
		curNS, curSize          int64
		want                    bool
	}{
		{"缓存为空", "", 1000, 10, 1000, 10, true},
		{"指纹一致", "h1", 1000, 10, 1000, 10, false},
		{"同秒但纳秒不同", "h1", 1000, 10, 1000 + 123456, 10, true},
		{"大小不同", "h1", 1000, 10, 1000, 11, true},
		{"纳秒为0的旧库行", "h1", 0, 10, 1700000000000000000, 10, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NeedsRehash(c.cachedSHA, c.cachedNS, c.cachedSize, c.curNS, c.curSize); got != c.want {
				t.Fatalf("NeedsRehash = %v, want %v", got, c.want)
			}
		})
	}
}

// BuildAsset 不在常规扫描里预回填全库 hash；但指纹未变时必须沿用已有 hash，
// 指纹变化时清空旧 hash，EnsureHash 按需计算并写回 DB。
func TestBuildAssetHashCacheAndEnsureHash(t *testing.T) {
	if err := db.Open(filepath.Join(t.TempDir(), "t.db")); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "a.jpg")
	content := []byte("content-A-1234567890")
	if err := os.WriteFile(p, content, 0644); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(p)
	rel := "a.jpg"

	a, err := BuildAsset(rel, p, info, ".jpg")
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 != "" {
		t.Fatalf("常规扫描不应预回填全库 hash: got %s", a.SHA256)
	}
	if a.MtimeNS != info.ModTime().UnixNano() {
		t.Fatalf("MtimeNS 应取纳秒: got %d, want %d", a.MtimeNS, info.ModTime().UnixNano())
	}
	if err := db.UpsertAsset(a); err != nil {
		t.Fatal(err)
	}

	h1, err := EnsureHash(rel, p)
	if err != nil {
		t.Fatalf("EnsureHash: %v", err)
	}
	want1 := sha256Hex(content)
	if h1 != want1 {
		t.Fatalf("首次 hash = %s, want %s", h1, want1)
	}
	got, _ := db.GetByPath(rel)
	if got.SHA256 != want1 || got.MtimeNS != info.ModTime().UnixNano() {
		t.Fatalf("EnsureHash 未写回 DB: got %+v", got)
	}

	// 指纹不变：BuildAsset 沿用缓存，EnsureHash 直接命中（不重算）
	info2, _ := os.Stat(p)
	a2, _ := BuildAsset(rel, p, info2, ".jpg")
	if a2.SHA256 != want1 {
		t.Fatalf("指纹未变应沿用 hash: got %s, want %s", a2.SHA256, want1)
	}
	_ = db.UpsertAsset(a2)
	h1b, _ := EnsureHash(rel, p)
	if h1b != want1 {
		t.Fatalf("缓存命中 hash 变化: got %s", h1b)
	}

	// 同大小不同内容且 mtime 仅纳秒变化：旧 hash 必须失效并重算
	content2 := []byte("content-B-1234567890")
	if err := os.WriteFile(p, content2, 0644); err != nil {
		t.Fatal(err)
	}
	newMtime := info.ModTime().Add(123456 * time.Nanosecond)
	if err := os.Chtimes(p, newMtime, newMtime); err != nil {
		t.Fatal(err)
	}
	info3, _ := os.Stat(p)
	a3, _ := BuildAsset(rel, p, info3, ".jpg")
	if a3.SHA256 != "" {
		t.Fatalf("指纹变化应清空旧 hash: got %s", a3.SHA256)
	}
	_ = db.UpsertAsset(a3)
	h2, _ := EnsureHash(rel, p)
	if h2 != sha256Hex(content2) || h2 == want1 {
		t.Fatalf("重算 hash 错误: got %s, want %s", h2, sha256Hex(content2))
	}
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
