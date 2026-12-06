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

	"golang.org/x/image/draw"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

// Generate 为一张资产生成多级缩略图，写入独立缓存目录（hash 分目录）。
// 返回主缩略图（最大档）的相对缓存路径。
func Generate(a *db.Asset) (string, error) {
	abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(a.Path))
	hash, err := hashPath(a.Path)
	if err != nil {
		return "", err
	}
	// 读取原始图像：普通格式直接解码，CR2 用 dcraw 转出的 PPM
	img, err := decode(abs, a.MediaType)
	if err != nil {
		return "", err
	}
	var outPath string
	for _, size := range config.C.ThumbSizes {
		outPath = cachePath(hash, size)
		if _, err := os.Stat(outPath); err == nil {
			continue // 已生成
		}
		resized := resize(img, size)
		if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
			return "", err
		}
		f, err := os.Create(outPath)
		if err != nil {
			return "", err
		}
		err = jpeg.Encode(f, resized, &jpeg.Options{Quality: 82})
		f.Close()
		if err != nil {
			return "", err
		}
	}
	return cachePath(hash, config.C.ThumbSizes[len(config.C.ThumbSizes)-1]), nil
}

// CacheAbsPath 由（相对路径, 尺寸）定位缓存文件，供 API 直接服务。
func CacheAbsPath(rel string, size int) string {
	h, err := hashPath(rel)
	if err != nil {
		return ""
	}
	return cachePath(h, size)
}

func hashPath(rel string) (string, error) {
	h := sha256.Sum256([]byte(rel))
	return hex.EncodeToString(h[:]), nil
}

func cachePath(hash string, size int) string {
	return filepath.Join(config.C.CacheDir, hash[:2], hash[2:4], hash+"_"+strconv.Itoa(size)+".jpg")
}

// decode 把源图解码为 image.Image。
func decode(abs, mediaType string) (image.Image, error) {
	if mediaType == "video" {
		return nil, fmt.Errorf("video 不生成静态缩略图（由前端视频首帧处理）")
	}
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

// decodeCR2 用 dcraw 把 CR2 转 PPM 再解码。dcraw 需系统安装（libraw-tools）。
func decodeCR2(abs string) (image.Image, error) {
	tool := "dcraw"
	if config.C.CR2Tool != "" && config.C.CR2Tool != "auto" {
		tool = config.C.CR2Tool
	}
	if _, err := exec.LookPath(tool); err != nil {
		return nil, fmt.Errorf("CR2 需要 %s，请先安装 libraw-tools: %w", tool, err)
	}
	cmd := exec.Command(tool, "-c", "-q", "3", abs) // -c 输出到 stdout，-q3 快速插值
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

// IsCR2ToolAvailable 检查 CR2 转码工具是否就绪（用于启动自检）。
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

// EnsurePPMDecoder 通过注册 ensure 包确保 PPM 解码器可用。
// gox/image 不带 PPM 解码，这里用简易 PPM 解码兜底（dcraw -c 输出 P6）。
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
			img.SetRGBA(x, y, color.RGBA{data[i], data[i+1], data[i+2], 255})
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
	//  consuma 剩余header（maxval 行之后已经读完4个token）
	return ppmHeader{w, h}, nil
}
