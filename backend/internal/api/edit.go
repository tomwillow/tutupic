package api

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rwcarlsen/goexif/exif"

	"tutupic/internal/config"
	"tutupic/internal/db"
	"tutupic/internal/scanner"
)

// ===== 图片无损旋转：D4 变换群 + jpegtran（DCT 域，无重编码损失）=====

// 用户可选操作 + 中间合成结果，共 8 个 D4 群元素。
// 用 2x2 矩阵 [a,b,c,d] 表示 [[a,b],[c,d]]，元素取自 {0,±1}。
type d4mat [4]int

var d4Elements = map[string]d4mat{
	"none":       {1, 0, 0, 1},
	"rot90":      {0, -1, 1, 0},
	"rot180":     {-1, 0, 0, -1},
	"rot270":     {0, 1, -1, 0},
	"flipH":      {-1, 0, 0, 1},
	"flipV":      {1, 0, 0, -1},
	"transpose":  {0, 1, 1, 0},
	"transverse": {0, -1, -1, 0},
}

// matMul 返回"先施加 x，再施加 y"的合成矩阵 = y * x。
func matMul(x, y d4mat) d4mat {
	return d4mat{
		y[0]*x[0] + y[1]*x[2], y[0]*x[1] + y[1]*x[3],
		y[2]*x[0] + y[3]*x[2], y[2]*x[1] + y[3]*x[3],
	}
}

func matName(m d4mat) string {
	for name, e := range d4Elements {
		if m == e {
			return name
		}
	}
	return "none"
}

// EXIF Orientation(1-8) 对应的"把存储像素转正"所需变换。
var orientationNorm = map[int]string{
	1: "none", 2: "flipH", 3: "rot180", 4: "flipV",
	5: "transpose", 6: "rot90", 7: "transverse", 8: "rot270",
}

// opMul 组合两个变换名：先 base，再 apply。
func opMul(base, apply string) string {
	b, okB := d4Elements[base]
	a, okA := d4Elements[apply]
	if !okB || !okA {
		return "none"
	}
	return matName(matMul(b, a))
}

// composeOp 把 EXIF Orientation 归一变换与用户操作合成单个 jpegtran 变换。
// 参数 orientation 为 EXIF 值 1-8，userOp 为用户操作名。
func composeOp(orientation int, userOp string) string {
	norm, ok := orientationNorm[orientation]
	if !ok {
		norm = "none"
	}
	return opMul(norm, userOp)
}

// composeOpVert 组合两个用户操作（供测试与多处连续编辑复用）。
func composeOpVert(a, b string) string { return opMul(a, b) }

// normalizeOp 校验操作白名单：8 种 D4 变换全部合法。
// 前端连续旋转+翻转会合成出 transpose/transverse，必须能被后端接受并施加。
func normalizeOp(op string) (string, bool) {
	if _, ok := d4Elements[op]; ok {
		return op, true
	}
	return "", false
}

// isEditableJPEG 判定是否为可无损编辑的 JPEG（仅 jpg/jpeg 后缀，大小写不敏感）。
// CR2/PNG/WebP/GIF/HEIC/video 一律不可编辑。
func isEditableJPEG(rel string) bool {
	ext := strings.ToLower(filepath.Ext(rel))
	return ext == ".jpg" || ext == ".jpeg"
}

// jpegtranArgs 返回 jpegtran 对该变换需要的旋转/翻转参数；none 返回 nil。
func jpegtranArgs(op string) []string {
	switch op {
	case "rot90":
		return []string{"-rotate", "90"}
	case "rot180":
		return []string{"-rotate", "180"}
	case "rot270":
		return []string{"-rotate", "270"}
	case "flipH":
		return []string{"-flip", "horizontal"}
	case "flipV":
		return []string{"-flip", "vertical"}
	case "transpose":
		return []string{"-transpose"}
	case "transverse":
		return []string{"-transverse"}
	}
	return nil
}

// readOrientation 读取 JPEG 的 EXIF Orientation（1-8），无 EXIF 或异常返回 1。
func readOrientation(abs string) int {
	f, err := os.Open(abs)
	if err != nil {
		return 1
	}
	defer f.Close()
	x, err := exif.Decode(f)
	if err != nil {
		return 1
	}
	tag, err := x.Get(exif.Orientation)
	if err != nil {
		return 1
	}
	v, err := tag.Int(0)
	if err != nil || v < 1 || v > 8 {
		return 1
	}
	return v
}

// safeAssetAbs 把相对路径解析到 PhotosRoot 内，阻止路径穿越。
func safeAssetAbs(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "..") {
		return "", fmt.Errorf("非法路径")
	}
	root := config.C.PhotosRoot
	abs := filepath.Join(root, filepath.FromSlash(rel))
	// 复核解析结果仍在 root 内
	relCheck, err := filepath.Rel(root, abs)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("路径越界")
	}
	return abs, nil
}

// rotateImage 无损旋转当前 JPEG（D4 变换）。
// body: { path: string, op: none|rot90|rot180|rot270|flipH|flipV|transpose|transverse }
func (s *Server) rotateImage(c *gin.Context) {
	var req struct {
		Path string `json:"path"`
		Op   string `json:"op"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误"})
		return
	}
	op, ok := normalizeOp(req.Op)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的操作"})
		return
	}
	if !isEditableJPEG(req.Path) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "仅支持 JPEG 图片旋转"})
		return
	}
	abs, err := safeAssetAbs(req.Path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := os.Stat(abs); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "文件不存在"})
		return
	}

	// 合成变换：先按 EXIF Orientation 归一，再施加用户操作。
	orientation := readOrientation(abs)
	finalOp := composeOp(orientation, op)

	// 写出到同目录临时文件（以 . 开头，避开 inotify 的媒体扩展名检测）。
	dir := filepath.Dir(abs)
	tmp, err := os.CreateTemp(dir, ".edit-*.jpg")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "无法创建临时文件"})
		return
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	args := []string{"-copy", "all"}
	args = append(args, jpegtranArgs(finalOp)...)
	args = append(args, "-outfile", tmpPath, abs)
	cmd := exec.Command("jpegtran", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "旋转失败: " + strings.TrimSpace(string(out))})
		return
	}

	// 删除 EXIF Orientation tag（jpg 物理已旋转，防浏览器按 tag 二次旋转导致双重旋转）。
	// 注意：必须用 -Orientation=（删除）而非 -Orientation=1。后者会被 exiftool 同步 maker notes
	// 里的独立旋转标记，某些机型（如尼康 DSC_）反而写出错误值（实测 1→3）。
	// 删除后浏览器按 normal 处理，其它 EXIF（Make/DateTimeOriginal 等）完整保留，供详情页展示。
	if _, err := exec.LookPath("exiftool"); err == nil {
		clr := exec.Command("exiftool", "-Orientation=", "-overwrite_original", "-q", tmpPath)
		_ = clr.Run()
	}

	// 原子替换：同目录 rename 触发 inotify IN_MOVED_TO；mute 期间由本 handler 主动重建，避免竞争。
	s.Scanner.MutePaths([]string{req.Path}, 2*time.Second)
	if err := os.Rename(tmpPath, abs); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "写入失败"})
		return
	}

	// 主动重建资产元数据（宽高/sha256/mtime/exif），不依赖 inotify 竞态。
	fi, err := os.Stat(abs)
	a, berr := scanner.BuildAsset(req.Path, abs, fi, strings.ToLower(filepath.Ext(abs)))
	if berr == nil {
		_ = db.UpsertAsset(a)
		_ = db.Enqueue("thumb", a.Path, 1) // 重新生成缩略图（缓存指纹随 mtime/size 变化）
	} else {
		_ = err
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":       true,
		"op":       op,
		"width":    aWidth(a),
		"height":   aHeight(a),
		"taken_at": aTaken(a),
	})
}

func aWidth(a *db.Asset) int {
	if a == nil {
		return 0
	}
	return a.Width
}

func aHeight(a *db.Asset) int {
	if a == nil {
		return 0
	}
	return a.Height
}

func aTaken(a *db.Asset) int64 {
	if a == nil {
		return 0
	}
	return a.TakenAt
}
