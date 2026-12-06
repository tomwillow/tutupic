package api

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

// ---- 上传 ----

// uploadCheck 秒传/续传检查：按 sha256 前缀 + 文件名判断已存在块。
func (s *Server) uploadCheck(c *gin.Context) {
	name := c.PostForm("name")
	sha := c.PostForm("sha256")
	dir := strings.Trim(c.PostForm("dir"), "/")
	abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(dir), filepath.Base(name))
	_, err := os.Stat(abs)
	exists := err == nil
	// 已上传的分片数
	uploaded := 0
	tmpDir := uploadTmpDir(sha)
	if entries, err := os.ReadDir(tmpDir); err == nil {
		uploaded = len(entries)
	}
	c.JSON(200, gin.H{"exists": exists, "uploaded_chunks": uploaded})
}

// uploadChunk 接收一个分片，落临时目录。
func (s *Server) uploadChunk(c *gin.Context) {
	sha := c.PostForm("sha256")
	idx := c.PostForm("index")
	file, err := c.FormFile("chunk")
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	tmpDir := uploadTmpDir(sha)
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	src, err := file.Open()
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	defer src.Close()
	dst, err := os.Create(filepath.Join(tmpDir, idx))
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	defer dst.Close()
	if _, err := io.Copy(dst, src); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// uploadFinish 合并分片到目标目录，hash 查重提示，入库。
func (s *Server) uploadFinish(c *gin.Context) {
	name := filepath.Base(c.PostForm("name"))
	sha := c.PostForm("sha256")
	total, _ := strconv.Atoi(c.PostForm("total"))
	dir := strings.Trim(c.PostForm("dir"), "/")
	targetDir := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(dir))
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	// 查重：DB 里是否已有同 sha256
	var dup int
	db.DB.QueryRow(`SELECT COUNT(*) FROM assets WHERE sha256=?`, sha).Scan(&dup)
	target := filepath.Join(targetDir, name)
	if _, err := os.Stat(target); err == nil {
		// 同名文件：加后缀，不覆盖
		base := strings.TrimSuffix(name, filepath.Ext(name))
		ext := filepath.Ext(name)
		for i := 1; ; i++ {
			target = filepath.Join(targetDir, fmt.Sprintf("%s_%d%s", base, i, ext))
			if _, err := os.Stat(target); os.IsNotExist(err) {
				break
			}
		}
	}
	out, err := os.Create(target)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	for i := 0; i < total; i++ {
		part, err := os.Open(filepath.Join(uploadTmpDir(sha), strconv.Itoa(i)))
		if err != nil {
			out.Close()
			c.JSON(500, gin.H{"error": "分片缺失: " + strconv.Itoa(i)})
			return
		}
		io.Copy(out, part)
		part.Close()
	}
	out.Close()
	os.RemoveAll(uploadTmpDir(sha))
	// 入库
	rel, _ := filepath.Rel(config.C.PhotosRoot, target)
	s.Scanner.ScanFull(nil) // 简化：上传后触发一次增量扫描（生产可优化为单文件）
	c.JSON(200, gin.H{"ok": true, "path": filepath.ToSlash(rel), "duplicate": dup > 0})
}

func uploadTmpDir(sha string) string {
	return filepath.Join(config.C.CacheDir, "_uploads", sha)
}

// ---- 目录 ----

func (s *Server) listDirs(c *gin.Context) {
	var dirs []string
	filepath.Walk(config.C.PhotosRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || !info.IsDir() {
			return nil
		}
		if strings.HasPrefix(filepath.Base(path), ".") {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(config.C.PhotosRoot, path)
		dirs = append(dirs, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(dirs)
	c.JSON(200, gin.H{"dirs": dirs})
}

func (s *Server) createDir(c *gin.Context) {
	parent := strings.Trim(c.PostForm("parent"), "/")
	name := filepath.Base(c.PostForm("name"))
	if name == "" || name == "." || name == ".." {
		c.JSON(400, gin.H{"error": "非法目录名"})
		return
	}
	abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(parent), name)
	if err := os.MkdirAll(abs, 0755); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	rel, _ := filepath.Rel(config.C.PhotosRoot, abs)
	c.JSON(200, gin.H{"ok": true, "path": filepath.ToSlash(rel)})
}

// ---- 整理：移动 ----

type moveItem struct {
	Path string `json:"path" binding:"required"`
}

// moveScan 预扫重名：列出目标目录中会重名的文件。
func (s *Server) moveScan(c *gin.Context) {
	var req struct {
		Paths  []string `json:"paths" binding:"required"`
		Target string   `json:"target" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	targetDir := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(strings.Trim(req.Target, "/")))
	var conflicts []gin.H
	var ok []string
	for _, p := range req.Paths {
		if _, err := os.Stat(filepath.Join(targetDir, filepath.Base(p))); err == nil {
			conflicts = append(conflicts, gin.H{"path": p, "name": filepath.Base(p)})
		} else {
			ok = append(ok, p)
		}
	}
	c.JSON(200, gin.H{"conflicts": conflicts, "ok_count": len(ok)})
}

// moveExecute 执行移动：真 mv + sidecar 同行 + 重名策略。
func (s *Server) moveExecute(c *gin.Context) {
	var req struct {
		Paths    []string `json:"paths" binding:"required"`
		Target   string   `json:"target" binding:"required"`
		Conflict string   `json:"conflict"` // skip / rename / overwrite
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	if req.Conflict == "" {
		req.Conflict = "skip"
	}
	targetDir := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(strings.Trim(req.Target, "/")))
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	moved, skipped := 0, 0
	for _, p := range req.Paths {
		src := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(p))
		name := filepath.Base(p)
		dst := filepath.Join(targetDir, name)
		if _, err := os.Stat(dst); err == nil {
			switch req.Conflict {
			case "skip":
				skipped++
				continue
			case "rename":
				base := strings.TrimSuffix(name, filepath.Ext(name))
				ext := filepath.Ext(name)
				for i := 1; ; i++ {
					dst = filepath.Join(targetDir, fmt.Sprintf("%s_%d%s", base, i, ext))
					if _, err := os.Stat(dst); os.IsNotExist(err) {
						break
					}
				}
			case "overwrite":
				os.Remove(dst)
			}
		}
		if err := os.Rename(src, dst); err != nil {
			skipped++
			continue
		}
		// sidecar 同行：同名 .xmp / .picasa.ini / .BridgeSort
		for _, side := range sidecars(src) {
			sideDst := filepath.Join(filepath.Dir(dst), filepath.Base(side))
			os.Rename(side, sideDst)
		}
		moved++
		// 更新 DB 路径
		rel, _ := filepath.Rel(config.C.PhotosRoot, dst)
		db.DB.Exec(`UPDATE assets SET path=? WHERE path=?`, filepath.ToSlash(rel), p)
	}
	c.JSON(200, gin.H{"moved": moved, "skipped": skipped})
}

func sidecars(abs string) []string {
	var out []string
	dir := filepath.Dir(abs)
	base := strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
	for _, ext := range []string{".xmp", ".picasa.ini", ".BridgeSort"} {
		candidate := filepath.Join(dir, base+ext)
		if _, err := os.Stat(candidate); err == nil {
			out = append(out, candidate)
		}
	}
	// .picasa.ini 是目录级文件，也随目录一起搬（若存在）
	for _, n := range []string{".picasa.ini", ".BridgeSort"} {
		candidate := filepath.Join(dir, n)
		if _, err := os.Stat(candidate); err == nil && !contains(out, candidate) {
			out = append(out, candidate)
		}
	}
	return out
}

func contains(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}

// ---- 删除 / 回收站 ----

func (s *Server) deleteAssets(c *gin.Context) {
	var req struct {
		Paths []string `json:"paths" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	trashDate := filepath.Join(config.C.TrashDir, time.Now().Format("2006.01.02"))
	os.MkdirAll(trashDate, 0755)
	moved := 0
	for _, p := range req.Paths {
		src := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(p))
		dst := filepath.Join(trashDate, filepath.Base(p))
		if err := os.Rename(src, dst); err == nil {
			// 记录原始相对路径到一个 manifest，供恢复
			manifest := trashDate + ".manifest"
			f, _ := os.OpenFile(manifest, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
			fmt.Fprintf(f, "%s\t%s\n", filepath.Base(p), p)
			f.Close()
			db.DeleteByPath(p)
			for _, side := range sidecars(src) {
				os.Rename(side, filepath.Join(trashDate, filepath.Base(side)))
			}
			moved++
		}
	}
	c.JSON(200, gin.H{"moved_to_trash": moved})
}

func (s *Server) listTrash(c *gin.Context) {
	var out []gin.H
	filepath.Walk(config.C.TrashDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || strings.HasSuffix(path, ".manifest") {
			return nil
		}
		rel, _ := filepath.Rel(config.C.TrashDir, path)
		out = append(out, gin.H{"name": info.Name(), "path": filepath.ToSlash(rel), "size": info.Size()})
		return nil
	})
	c.JSON(200, gin.H{"items": out})
}

func (s *Server) restoreAssets(c *gin.Context) {
	var req struct {
		Names []string `json:"names" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	restored := 0
	for _, name := range req.Names {
		// 从 manifest 找原始路径
		orig := ""
		filepath.Walk(config.C.TrashDir, func(path string, info os.FileInfo, err error) error {
			if err != nil || !strings.HasSuffix(path, ".manifest") {
				return nil
			}
			f, _ := os.Open(path)
			defer f.Close()
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				parts := strings.SplitN(sc.Text(), "\t", 2)
				if len(parts) == 2 && parts[0] == name {
					orig = parts[1]
				}
			}
			return nil
		})
		if orig == "" {
			continue
		}
		// 找回收站里实际文件
		filepath.Walk(config.C.TrashDir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || info.Name() != name {
				return nil
			}
			dst := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(orig))
			os.MkdirAll(filepath.Dir(dst), 0755)
			if err := os.Rename(path, dst); err == nil {
				restored++
			}
			return nil
		})
	}
	s.Scanner.ScanFull(nil)
	c.JSON(200, gin.H{"restored": restored})
}

func (s *Server) purgeTrash(c *gin.Context) {
	count := 0
	filepath.Walk(config.C.TrashDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if os.Remove(path) == nil {
			count++
		}
		return nil
	})
	c.JSON(200, gin.H{"purged": count})
}

// 确保 sha256 包被使用（秒传校验的占位，未来扩展用）
var _ = sha256.Size
var _ = hex.EncodeToString
