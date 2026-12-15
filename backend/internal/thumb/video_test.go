package thumb

import (
	"image"
	"image/color"
	"os/exec"
	"path/filepath"
	"testing"
)

func assertColorAndSize(t *testing.T, img image.Image, width, height int) {
	t.Helper()
	if got := img.Bounds().Size(); got.X != width || got.Y != height {
		t.Fatalf("缩略图源帧应保留 %dx%d 分辨率，实际 %dx%d", width, height, got.X, got.Y)
	}
	r, g, b, _ := img.At(width/2, height/2).RGBA()
	if r>>8 < 200 || g>>8 >= 40 || b>>8 >= 40 {
		t.Fatalf("应保留红色彩色画面，实际 RGBA=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestDecodeVideoBinaryFrameAndAllBlack(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg 不可用，跳过真实视频集成测试")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe 不可用，跳过真实视频集成测试")
	}
	dir := t.TempDir()
	makeVideo := func(name, filter string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		cmd := exec.Command("ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
			"-f", "lavfi", "-i", filter, "-t", "6", "-c:v", "mpeg4", path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("生成测试视频失败: %v %s", err, out)
		}
		return path
	}
	transition := filepath.Join(dir, "transition.mp4")
	cmd := exec.Command("ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=black:s=640x360:r=10:d=3",
		"-f", "lavfi", "-i", "color=c=red:s=640x360:r=10:d=3",
		"-filter_complex", "concat=n=2:v=1:a=0", "-t", "6", "-c:v", "mpeg4", transition)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成转场测试视频失败: %v %s", err, out)
	}
	makeVideo("black.mp4", "color=c=black:s=64x36:r=10:d=6")

	img, err := decodeVideo(filepath.Join(dir, "transition.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.GrayModel.Convert(img.At(32, 18)).(color.Gray).Y; got <= blackThreshold {
		t.Fatalf("二分中点应取到非黑帧，实际亮度 %d", got)
	}
	assertColorAndSize(t, img, 640, 360)

	// 首秒直接命中非黑帧时，也必须重新提取彩色原分辨率帧，而不是返回检测用灰度图。
	intro := makeVideo("intro.mp4", "color=c=red:s=640x360:r=10:d=1")
	img, err = decodeVideo(intro)
	if err != nil {
		t.Fatal(err)
	}
	assertColorAndSize(t, img, 640, 360)

	img, err = decodeVideo(filepath.Join(dir, "black.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.GrayModel.Convert(img.At(32, 18)).(color.Gray).Y; got > blackThreshold {
		t.Fatalf("全黑视频应接受黑帧，实际亮度 %d", got)
	}
}
