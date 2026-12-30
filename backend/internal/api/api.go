package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
	"tutupic/internal/db"
	"tutupic/internal/scanner"
	"tutupic/internal/thumb"
)

type Server struct {
	Scanner    *scanner.Scanner
	PromoteCh  chan struct{}    // 插队信号：worker 收到后立即切到高优先级任务
	Duplicates *DuplicateManager // 重复文件扫描任务（nil 时用包级单例）
}

func (s *Server) Router() *gin.Engine {
	r := gin.Default()
	r.Use(cors())

	// 浏览
	r.GET("/api/categories", s.categories)
	r.GET("/api/timeline", s.timeline)
	r.GET("/api/files", s.files)
	r.GET("/api/thumb", s.thumbnail)
	r.GET("/api/original", s.original)
	r.GET("/api/video", s.video)
	r.GET("/api/detail", s.detail)
	r.GET("/api/stats", s.stats)
	r.GET("/api/settings", s.getSettings)
	r.POST("/api/settings", s.setSettings)
	r.POST("/api/tasks/promote", s.promoteTasks)

	// 上传
	r.POST("/api/upload/check", s.uploadCheck)
	r.POST("/api/upload/chunk", s.uploadChunk)
	r.POST("/api/upload/finish", s.uploadFinish)
	r.POST("/api/dirs", s.createDir)
	r.GET("/api/dirs", s.listDirs)

	// 整理
	r.POST("/api/move/scan", s.moveScan)
	r.POST("/api/move/execute", s.moveExecute)
	r.POST("/api/rename", s.renameAsset)
	r.POST("/api/edit", s.rotateImage)
	r.POST("/api/affect-count", s.affectCount)
	r.POST("/api/delete", s.deleteAssets)
	r.POST("/api/trash/restore", s.restoreAssets)
	r.POST("/api/trash/purge", s.purgeTrash)
	r.GET("/api/trash", s.listTrash)

	// 重复文件清理
	r.POST("/api/duplicates/scan", s.duplicateScan)
	r.GET("/api/duplicates/progress", s.duplicateProgress)
	r.POST("/api/duplicates/cancel", s.duplicateCancel)
	r.GET("/api/duplicates/tasks", s.duplicateList)
	r.POST("/api/duplicates/finish", s.duplicateFinish)

	return r
}

func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}

// ---- 浏览 ----

func (s *Server) categories(c *gin.Context) {
	cats, err := db.TopCategories()
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	// 根目录散文件归入「未分类」
	c.JSON(200, gin.H{"categories": append([]string{"全部"}, cats...)})
}

// parentDir 返回相对路径的父目录；无父级时返回空串（根）。
func parentDir(rel string) string {
	rel = strings.Trim(rel, "/")
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return ""
}

func (s *Server) timeline(c *gin.Context) {
	category := c.Query("category")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	assets, err := db.Timeline(category, limit, offset)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	total, _ := db.CountAssets(category)

	// 索引自愈：某分类首屏查空、但磁盘上可能有图（目录被改名/外部改动导致 DB 过时），
	// 按磁盘真相重扫父目录（覆盖改名前后的兄弟路径）后重查。只在空结果时触发，
	// 正常有数据的分类零额外开销。重扫失败不影响原结果返回。
	if offset == 0 && total == 0 && category != "" && category != "全部" {
		target := parentDir(category)
		if target == "" {
			target = category
		}
		if _, _, e := scanner.ReconcileCategory(target); e == nil {
			assets, _ = db.Timeline(category, limit, offset)
			total, _ = db.CountAssets(category)
		}
	}

	out := make([]gin.H, 0, len(assets))
	for _, a := range assets {
		out = append(out, assetJSON(a))
	}
	c.JSON(200, gin.H{"items": out, "total": total, "category": category})
}

func assetJSON(a db.Asset) gin.H {
	return gin.H{
		"id": a.ID, "path": a.Path, "media_type": a.MediaType,
		"taken_at": a.TakenAt, "width": a.Width, "height": a.Height,
		"size":        a.SizeBytes,
		"thumb_url":   "/api/thumb?path=" + urlQuery(a.Path) + "&size=320",
		"preview_url": "/api/thumb?path=" + urlQuery(a.Path) + "&size=1024",
	}
}

// files 返回某目录的直接子目录与文件（文件视图）。
func (s *Server) files(c *gin.Context) {
	rel := strings.Trim(c.Query("path"), "/")
	abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(rel))
	entries, err := os.ReadDir(abs)
	if err != nil {
		c.JSON(404, gin.H{"error": "目录不存在"})
		return
	}
	// 初始化为空切片：nil slice 会被 JSON 序列化成 null，前端读 .length/.map 会崩。
	dirs := make([]gin.H, 0)
	files := make([]gin.H, 0)
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		if e.IsDir() {
			dirs = append(dirs, gin.H{"name": name, "path": childRel, "type": "dir"})
		} else {
			ext := strings.ToLower(filepath.Ext(name))
			files = append(files, gin.H{
				"name": name, "path": childRel, "type": "file",
				"ext": ext, "is_media": config.IsMedia(ext),
				"size": func() int64 {
					fi, _ := e.Info()
					if fi != nil {
						return fi.Size()
					}
					return 0
				}(),
			})
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i]["name"].(string) < dirs[j]["name"].(string) })
	sort.Slice(files, func(i, j int) bool { return files[i]["name"].(string) < files[j]["name"].(string) })
	c.JSON(200, gin.H{"path": rel, "dirs": dirs, "files": files, "root": config.C.PhotosRoot})
}

// thumbnail 服务缩略图缓存；缺失时按需生成。
func (s *Server) thumbnail(c *gin.Context) {
	rel := c.Query("path")
	size, _ := strconv.Atoi(c.DefaultQuery("size", "320"))
	if rel == "" || strings.Contains(rel, "..") {
		c.Status(400)
		return
	}
	a, err := db.GetByPath(rel)
	if err != nil {
		// DB 还没索引到这张（首次扫描进行中）：按文件现场构造 Asset。
		srcAbs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(rel))
		fi, e := os.Stat(srcAbs)
		if e != nil {
			c.Status(404)
			return
		}
		ext := strings.ToLower(filepath.Ext(rel))
		mt := "image"
		if ext == ".cr2" {
			mt = "cr2"
		}
		if ext == ".mp4" || ext == ".mov" || ext == ".avi" || ext == ".mts" {
			mt = "video"
		}
		a = &db.Asset{Path: rel, MediaType: mt, Mtime: fi.ModTime().Unix(), TakenAt: fi.ModTime().Unix(), SizeBytes: fi.Size()}
	}
	if err := thumb.Refresh(a); err != nil {
		c.Status(404)
		return
	}
	abs := thumb.CacheAbsPath(a, size)
	if abs == "" {
		c.Status(400)
		return
	}
	if _, err := os.Stat(abs); os.IsNotExist(err) {
		if _, err := thumb.Generate(a); err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		// Generate 返回最后一档；这里必须重新按请求尺寸定位。
		abs = thumb.CacheAbsPath(a, size)
	}
	// 编辑保存后缓存文件指纹（size+mtime）变化，URL 却不变；
	// 强制浏览器每次重新校验，避免查看器/网格继续显示旋转前的旧缩略图。
	// c.File 内部用 http.ServeFile 处理 If-Modified-Since，未变化时仍返回 304。
	c.Header("Cache-Control", "no-cache")
	c.File(abs)
}

// original 服务原图/派生大图。CR2 返回派生 JPG（原件不喂浏览器）。
func (s *Server) original(c *gin.Context) {
	rel := c.Query("path")
	if rel == "" || strings.Contains(rel, "..") {
		c.Status(400)
		return
	}
	a, err := db.GetByPath(rel)
	if err != nil {
		c.Status(404)
		return
	}
	ext := strings.ToLower(filepath.Ext(rel))
	if a.MediaType == "cr2" || ext == ".heic" || ext == ".heif" {
		if err := thumb.Refresh(a); err != nil {
			c.Status(404)
			return
		}
		abs := thumb.FullSizeCacheAbsPath(a)
		if abs == "" {
			c.Status(404)
			return
		}
		if _, err := os.Stat(abs); os.IsNotExist(err) {
			if _, err := thumb.GenerateFullSizeJPEG(a); err != nil {
				c.Status(500)
				return
			}
			abs = thumb.FullSizeCacheAbsPath(a)
		}
		c.Header("Content-Type", "image/jpeg")
		c.File(abs)
		return
	}
	abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(rel))
	c.File(abs)
}

// video 用 HTTP Range 直出视频，不转码。
func (s *Server) video(c *gin.Context) {
	rel := c.Query("path")
	if rel == "" || strings.Contains(rel, "..") {
		c.Status(400)
		return
	}
	abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(rel))
	f, err := os.Open(abs)
	if err != nil {
		c.Status(404)
		return
	}
	defer f.Close()
	fi, _ := f.Stat()
	contentType := map[string]string{".mp4": "video/mp4", ".mov": "video/quicktime", ".avi": "video/x-msvideo", ".mts": "video/mp2t"}[strings.ToLower(filepath.Ext(abs))]
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	http.ServeContent(c.Writer, c.Request, filepath.Base(abs), fi.ModTime(), io.NewSectionReader(f, 0, fi.Size()))
}

func (s *Server) detail(c *gin.Context) {
	rel := c.Query("path")
	a, err := db.GetByPath(rel)
	if err != nil {
		c.Status(404)
		return
	}
	c.JSON(200, gin.H{
		"path": a.Path, "exif": jsonRaw(a.ExifJSON),
		"taken_at": a.TakenAt, "mtime": a.Mtime,
		"width": a.Width, "height": a.Height, "size": a.SizeBytes,
		"sha256": a.SHA256, "media_type": a.MediaType,
	})
}

func (s *Server) stats(c *gin.Context) {
	m, err := db.Stats()
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	m["cr2_tool"] = 0
	if thumb.IsCR2ToolAvailable() {
		m["cr2_tool"] = 1
	}
	c.JSON(200, m)
}

// 设置项 key。autoExitSelectMode 默认开启："0" 关闭 / "1" 开启，缺失按开启。
const (
	settingAutoExitSelect = "auto_exit_select_mode"
	settingDupDefaultKeep = "duplicate_default_keep"
)

func settingBool(key string) bool {
	return db.GetSetting(key, "1") != "0"
}

func settingDupKeep() string {
	v := db.GetSetting(settingDupDefaultKeep, "original")
	if v != "other" {
		return "original"
	}
	return v
}

// getSettings 返回前端需要的设置项。缺省值在这里统一定义，前端拉取失败时另有一份兜底。
func (s *Server) getSettings(c *gin.Context) {
	c.JSON(200, gin.H{
		"auto_exit_select_mode":  settingBool(settingAutoExitSelect),
		"duplicate_default_keep": settingDupKeep(),
	})
}

// setSettings 更新设置项。只认明确的字段，缺席字段不改动。
func (s *Server) setSettings(c *gin.Context) {
	var body struct {
		AutoExitSelectMode   *bool   `json:"auto_exit_select_mode"`
		DuplicateDefaultKeep *string `json:"duplicate_default_keep"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	if body.AutoExitSelectMode != nil {
		v := "0"
		if *body.AutoExitSelectMode {
			v = "1"
		}
		if err := db.SetSetting(settingAutoExitSelect, v); err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
	}
	if body.DuplicateDefaultKeep != nil {
		v := *body.DuplicateDefaultKeep
		if v != "original" && v != "other" {
			c.JSON(400, gin.H{"error": "duplicate_default_keep 只能是 original 或 other"})
			return
		}
		if err := db.SetSetting(settingDupDefaultKeep, v); err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(200, gin.H{
		"auto_exit_select_mode":  settingBool(settingAutoExitSelect),
		"duplicate_default_keep": settingDupKeep(),
	})
}

// promoteTasks 把当前可见的一批缩略图任务插队到最高优先级，并通知 worker 打断当前任务立即切换。
func (s *Server) promoteTasks(c *gin.Context) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	// 防御：限制单次插队数量，避免被恶意/误传刷爆队列
	if len(body.Paths) > 500 {
		body.Paths = body.Paths[:500]
	}
	const highPriority = 100
	n, err := db.PromoteTasks(body.Paths, highPriority)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	if n > 0 && s.PromoteCh != nil {
		// 非阻塞发送：已有待处理的信号就不重复发
		select {
		case s.PromoteCh <- struct{}{}:
		default:
		}
	}
	c.JSON(200, gin.H{"promoted": n})
}

// ---- 辅助 ----

// urlQuery 对 query 参数值做完整 URL 编码。
// 必须编码 +（否则被解析成空格）、&、= 等保留字符；空格编码为 + 后
// 由标准 query 解析还原，往返无损。
func urlQuery(s string) string {
	return url.QueryEscape(s)
}

func jsonRaw(s string) interface{} {
	var v interface{}
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return map[string]interface{}{}
	}
	return v
}
