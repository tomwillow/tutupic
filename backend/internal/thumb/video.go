package thumb

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

const frameBytes = frameWidth * frameHeight

// decodeVideo 按产品约定抽帧：首秒逐帧找非黑帧，否则在 [2s, 结尾] 二分近似搜索。
func decodeVideo(abs string) (image.Image, error) {
	videoSlots <- struct{}{}
	defer func() { <-videoSlots }()
	ctx, cancel := context.WithTimeout(context.Background(), videoTimeout)
	defer cancel()
	duration, fps, err := probeVideo(ctx, abs)
	if err != nil {
		return nil, err
	}
	if fps <= 0 {
		fps = 25
	}

	frame, err := scanInitialFrames(ctx, abs)
	if err != nil {
		return nil, err
	}
	if frame < 0 {
		frame, err = searchAfterIntro(duration, fps, func(n int) ([]byte, error) {
			data, _, err := sampleFrame(ctx, abs, float64(n)/fps)
			return data, err
		})
		if err != nil {
			return nil, err
		}
	}
	// 检测只使用低分辨率灰度图；最终缩略图必须重新提取彩色原分辨率帧。
	return extractColorFrame(ctx, abs, float64(frame)/fps)
}

func probeVideo(ctx context.Context, abs string) (duration, fps float64, err error) {
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "format=duration:stream=avg_frame_rate,r_frame_rate", "-of", "default=noprint_wrappers=1", abs)
	out, err := cmd.Output()
	if err != nil {
		return 0, 0, fmt.Errorf("ffprobe 失败: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "duration":
			duration, _ = strconv.ParseFloat(value, 64)
		case "avg_frame_rate", "r_frame_rate":
			if parsed, ok := parseFrameRate(value); ok && fps == 0 {
				fps = parsed
			}
		}
	}
	return duration, fps, nil
}

func parseFrameRate(value string) (float64, bool) {
	num, den, ok := strings.Cut(value, "/")
	if !ok {
		return 0, false
	}
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if err1 != nil || err2 != nil || d <= 0 || n <= 0 {
		return 0, false
	}
	return n / d, true
}

// findNonBlack 返回选中的帧号。sample 的 bool 表示是否非黑；任意非黑帧立即返回。
func findNonBlack(initialCount int, duration, fps float64, sample func(int) ([]byte, error)) (int, error) {
	for n := 0; n < initialCount; n++ {
		data, err := sample(n)
		if err != nil {
			return 0, err
		}
		if !isBlackFrame(data) {
			return n, nil
		}
	}
	return searchAfterIntro(duration, fps, sample)
}

func searchAfterIntro(duration, fps float64, sample func(int) ([]byte, error)) (int, error) {
	if fps <= 0 || duration <= 2 {
		return 0, nil
	}
	low := int(math.Ceil(2 * fps))
	high := int(math.Floor(duration*fps)) - 1
	if low >= high {
		return 0, nil
	}
	for high-low > 1 {
		// 向上取中点，优先搜索后半区。
		mid := low + (high-low+1)/2
		data, err := sample(mid)
		if err != nil {
			return 0, err
		}
		if !isBlackFrame(data) {
			return mid, nil
		}
		low = mid
	}
	return 0, nil // 全黑接受黑帧，首帧即可
}

func sampleFrame(ctx context.Context, abs string, seconds float64) ([]byte, bool, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-ss", strconv.FormatFloat(seconds, 'f', 6, 64), "-i", abs,
		"-frames:v", "1", "-vf", fmt.Sprintf("scale=%d:%d,format=gray", frameWidth, frameHeight),
		"-vsync", "0", "-f", "rawvideo", "-")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, false, fmt.Errorf("ffmpeg 抽帧失败: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	data := stdout.Bytes()
	if len(data) != frameBytes {
		return nil, false, fmt.Errorf("ffmpeg 未返回完整视频帧（位置 %.3fs）", seconds)
	}
	return data, isBlackFrame(data), nil
}

func isBlackFrame(data []byte) bool {
	if len(data) != frameBytes {
		return true
	}
	dark := 0
	for _, pixel := range data {
		if pixel <= blackThreshold {
			dark++
		}
	}
	return float64(dark)/float64(len(data)) >= blackPixelRatio
}

// extractColorFrame 保留色彩和源分辨率（最长边上限 1920），不做灰度检测图放大。
func extractColorFrame(ctx context.Context, abs string, seconds float64) (image.Image, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-ss", strconv.FormatFloat(seconds, 'f', 6, 64), "-i", abs,
		"-frames:v", "1", "-vf", "scale=w='min(1920,iw)':h=-2",
		"-f", "image2pipe", "-vcodec", "png", "-")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg 彩色抽帧失败: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	img, _, err := image.Decode(bytes.NewReader(stdout.Bytes()))
	if err != nil {
		return nil, fmt.Errorf("ffmpeg 彩色帧解码失败: %w", err)
	}
	return img, nil
}

// scanInitialFrames 逐帧检查首秒画面，返回首个非黑帧号；全黑返回 -1。
func scanInitialFrames(ctx context.Context, abs string) (int, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-i", abs, "-t", "1", "-vf", fmt.Sprintf("scale=%d:%d,format=gray", frameWidth, frameHeight),
		"-vsync", "0", "-f", "rawvideo", "-")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return -1, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return -1, err
	}
	buf := make([]byte, frameBytes)
	frame := 0
	for {
		if _, err := io.ReadFull(stdout, buf); err != nil {
			if err == io.ErrUnexpectedEOF {
				_ = cmd.Wait()
				return -1, fmt.Errorf("ffmpeg 首秒帧数据不完整")
			}
			if err == io.EOF {
				break
			}
			_ = cmd.Wait()
			return -1, err
		}
		if !isBlackFrame(buf) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return frame, nil
		}
		frame++
	}
	if err := cmd.Wait(); err != nil {
		return -1, fmt.Errorf("ffmpeg 首秒扫描失败: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	return -1, nil
}
