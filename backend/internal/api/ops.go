package api

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

// ---- 路径安全辅助 ----

// safeRel 校验相对路径：拒绝空、绝对路径、.. 越界段。返回规范化后的相对路径。
// 所有接收客户端 paths 的接口都必须先过这一关，防止 ../ 穿越到 PhotosRoot 之外。
func safeRel(p string) (string, bool) {
	p = strings.Trim(p, "/")
	if p == "" {
		return "", false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." || seg == "" {
			return "", false
		}
	}
	return filepath.FromSlash(p), true
}

// isSelfOrDescendant 判断 child 是否等于 parent 或位于其下（均为相对路径，/ 分隔）。
func isSelfOrDescendant(child, parent string) bool {
	c := strings.Trim(child, "/")
	p := strings.Trim(parent, "/")
	if p == "" {
		return true // 根覆盖一切
	}
	return c == p || strings.HasPrefix(c, p+"/")
}

// coveredByEarlier 判断 rel 是否已被 seen 中某祖先覆盖（含自身）。
func coveredByEarlier(rel string, seen map[string]bool) bool {
	for s := range seen {
		if isSelfOrDescendant(rel, s) {
			return true
		}
	}
	return false
}

// absOf 把相对路径（/ 或系统分隔符均可）拼到 PhotosRoot 下的绝对路径。
func absOf(rel string) string {
	return filepath.Join(config.C.PhotosRoot, filepath.FromSlash(rel))
}

// moveAcrossFS 把 src 移到 dst，兼容跨文件系统。
// 回收站现在位于照片根下的 .tutupic_trash，与照片同属 /data/photos 挂载点，
// os.Rename 直接成功（瞬时元数据操作）；复制回退仅作为异常挂载下的兼容兜底。
func moveAcrossFS(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		in, e := os.Open(src)
		if e != nil {
			return e
		}
		defer in.Close()
		out, e := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode())
		if e != nil {
			return e
		}
		_, e = io.Copy(out, in)
		out.Close()
		if e != nil {
			return e
		}
		return os.Remove(src)
	}
	// 目录：先建目标树并复制每个文件，再删源树。
	if e := os.MkdirAll(dst, info.Mode()); e != nil {
		return e
	}
	walkErr := filepath.Walk(src, func(p string, fi os.FileInfo, e error) error {
		if e != nil || p == src {
			return e
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(target, fi.Mode())
		}
		in, e := os.Open(p)
		if e != nil {
			return e
		}
		defer in.Close()
		out, e := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, fi.Mode())
		if e != nil {
			return e
		}
		_, e = io.Copy(out, in)
		out.Close()
		return e
	})
	if walkErr != nil {
		return walkErr
	}
	return os.RemoveAll(src)
}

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
	dirs := make([]string, 0) // 避免空结果序列化为 null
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

// listFilesUnder 枚举路径下（含自身若为文件）所有文件的相对路径（/ 分隔）。
// 用于「目录展开成一批文件」逐条维护 DB 索引与回收站 manifest。
func listFilesUnder(rel string) []string {
	out := make([]string, 0)
	abs := absOf(rel)
	info, err := os.Stat(abs)
	if err != nil {
		return out
	}
	if !info.IsDir() {
		out = append(out, filepath.ToSlash(rel))
		return out
	}
	filepath.Walk(abs, func(path string, fi os.FileInfo, err error) error {
		if err != nil || fi == nil {
			return nil
		}
		if fi.IsDir() {
			if path != abs && strings.HasPrefix(fi.Name(), ".") {
				return filepath.SkipDir // 隐藏目录（回收站等）不展开
			}
			return nil
		}
		r, e := filepath.Rel(config.C.PhotosRoot, path)
		if e == nil {
			rel := filepath.ToSlash(r)
			if !db.IsExcludedPath(rel) {
				out = append(out, rel)
			}
		}
		return nil
	})
	return out
}

// pathIsDir 判断相对路径当前是否是目录。
func pathIsDir(rel string) bool {
	info, err := os.Stat(absOf(rel))
	return err == nil && info.IsDir()
}

// affectCount 预扫：选中路径展开后会影响多少文件（媒体多少、含几个目录），
// 供前端删除前的二次确认展示，避免盲删整棵子树。
func (s *Server) affectCount(c *gin.Context) {
	var req struct {
		Paths []string `json:"paths" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	total, media, dirs := 0, 0, 0
	dirNames := []string{}
	seen := map[string]bool{}
	for _, p := range req.Paths {
		rel, ok := safeRel(p)
		if !ok {
			continue
		}
		if pathIsDir(rel) {
			dirs++
			dirNames = append(dirNames, filepath.Base(rel))
		}
		for _, f := range listFilesUnder(filepath.ToSlash(rel)) {
			if seen[f] {
				continue
			}
			seen[f] = true
			total++
			if config.IsMedia(strings.ToLower(filepath.Ext(f))) {
				media++
			}
		}
	}
	c.JSON(200, gin.H{"count": total, "media": media, "dirs": dirs, "dir_names": dirNames})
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
	targetRel := strings.Trim(req.Target, "/")
	targetDir := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(targetRel))
	conflicts := make([]gin.H, 0) // 避免空结果序列化为 null
	ok := make([]string, 0)
	for _, p := range req.Paths {
		rel, okPath := safeRel(p)
		if !okPath {
			continue
		}
		if _, err := os.Stat(absOf(rel)); err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(targetDir, filepath.Base(rel))); err == nil {
			conflicts = append(conflicts, gin.H{"path": filepath.ToSlash(rel), "name": filepath.Base(rel)})
		} else {
			ok = append(ok, filepath.ToSlash(rel))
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
	targetRel := strings.Trim(req.Target, "/")
	targetDir := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(targetRel))
	// 前置校验：禁止把目录移进自身/后代。必须放在 MkdirAll 之前——
	// 否则目标若是不存在的后代目录，会先在源目录里建出空目录垃圾；且要避免"部分成功"。
	badDirs := make([]string, 0)
	for _, p := range req.Paths {
		relFS, okPath := safeRel(p)
		if !okPath || !pathIsDir(relFS) {
			continue
		}
		rel := filepath.ToSlash(relFS)
		if isSelfOrDescendant(targetRel, rel) {
			badDirs = append(badDirs, filepath.Base(rel))
		}
	}
	if len(badDirs) > 0 {
		c.JSON(400, gin.H{"error": "不能把文件夹移动到它自己或它的子目录里：" + strings.Join(badDirs, "、")})
		return
	}
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	moved, skipped, backedUp := 0, 0, 0
	for _, p := range req.Paths {
		relFS, okPath := safeRel(p)
		if !okPath {
			skipped++
			continue
		}
		rel := filepath.ToSlash(relFS)
		// 兜底：禁止把目录移进自己或自己的后代
		if pathIsDir(relFS) && isSelfOrDescendant(targetRel, rel) {
			skipped++
			continue
		}
		// no-op 保护：文件已在目标目录内时直接跳过。
		// 否则 rename 策略会生成 xxx_1 副本，overwrite 策略会先把源文件移进回收站再 rename 失败。
		if !pathIsDir(relFS) {
			parent := path.Dir(rel)
			if parent == "." {
				parent = ""
			}
			if parent == targetRel {
				skipped++
				continue
			}
		}
		src := absOf(relFS)
		if _, err := os.Stat(src); err != nil {
			skipped++
			continue
		}
		name := filepath.Base(relFS)
		dst := filepath.Join(targetDir, name)
		isDir := pathIsDir(relFS)

		// 覆盖策略：目录与文件一致。覆盖目录前先把「目标子树」逐条移入回收站写 manifest。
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
				// 目标已存在：备份到回收站（含整棵子树），不物理删除
				dstRel, _ := filepath.Rel(config.C.PhotosRoot, dst)
				n := moveToTrash(filepath.ToSlash(dstRel))
				backedUp += n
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

		// DB 路径维护：目录展开成一批文件，逐条 UPDATE（方案 A）。
		dstRelFS, _ := filepath.Rel(config.C.PhotosRoot, dst)
		dstRelSlash := filepath.ToSlash(dstRelFS)
		if isDir {
			// 子树里每个文件的新路径 = dstRelSlash + 相对子树内的尾段；旧路径 = rel + 同尾段
			for _, f := range listFilesUnder(dstRelSlash) {
				tail := strings.TrimPrefix(f, dstRelSlash)
				old := rel + tail
				db.DB.Exec(`UPDATE assets SET path=? WHERE path=?`, f, old)
			}
		} else {
			db.DB.Exec(`UPDATE assets SET path=? WHERE path=?`, dstRelSlash, rel)
		}
	}
	c.JSON(200, gin.H{"moved": moved, "skipped": skipped, "backed_up": backedUp})
}

func sidecars(abs string) []string {
	out := make([]string, 0)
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

// moveToTrash 把一个已校验的相对路径（文件或目录）移进当日回收站。
// 磁盘整棵 os.Rename 一次；manifest 逐条记录其中每个文件的「文件名 + 原始相对路径」，
// DB 逐条删索引（目录 = 展开成一批文件，方案 A）。返回移入回收站的文件数。
func moveToTrash(relSlash string) int {
	rel := strings.Trim(relSlash, "/")
	abs := absOf(filepath.FromSlash(rel))
	info, err := os.Stat(abs)
	if err != nil {
		return 0
	}
	trashDate := filepath.Join(config.C.TrashDir, time.Now().Format("2006.01.02"))
	os.MkdirAll(trashDate, 0755)

	// 先枚举叶子文件（rename 后原路径即失效）
	var leaves []string
	if info.IsDir() {
		leaves = listFilesUnder(rel)
	} else {
		leaves = []string{rel}
	}

	// 整棵/单个 mv 一次；当天同名目标加后缀避免覆盖先前已删项
	dst := filepath.Join(trashDate, filepath.Base(rel))
	if _, e := os.Stat(dst); e == nil {
		dst = filepath.Join(trashDate, fmt.Sprintf("%s_%d", filepath.Base(rel), time.Now().UnixNano()))
	}
	if err := moveAcrossFS(abs, dst); err != nil {
		return 0
	}

	manifest := trashDate + ".manifest"
	if f, e := os.OpenFile(manifest, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); e == nil {
		for _, leaf := range leaves {
			fmt.Fprintf(f, "%s\t%s\n", filepath.Base(leaf), leaf)
		}
		f.Close()
	}
	for _, leaf := range leaves {
		db.DeleteByPath(leaf)
	}
	// 文件的 sidecar 同行；目录的 sidecar 已随整棵 mv 带走
	if !info.IsDir() {
		for _, side := range sidecars(abs) {
			moveAcrossFS(side, filepath.Join(trashDate, filepath.Base(side)))
		}
	}
	return len(leaves)
}

func (s *Server) deleteAssets(c *gin.Context) {
	var req struct {
		Paths []string `json:"paths" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	moved, succeeded, failed := 0, 0, 0
	failedPaths := []string{}
	seen := map[string]bool{}
	for _, p := range req.Paths {
		relFS, ok := safeRel(p)
		if !ok {
			continue
		}
		rel := filepath.ToSlash(relFS)
		// 去重：父目录与子项同时出现时，父目录会带走子项，跳过子项避免 manifest 重复
		if coveredByEarlier(rel, seen) {
			continue
		}
		seen[rel] = true
		n := moveToTrash(rel)
		if n > 0 {
			moved += n
			succeeded++
		} else {
			failed++
			failedPaths = append(failedPaths, rel)
		}
	}
	c.JSON(200, gin.H{
		"moved_to_trash": moved, "succeeded": succeeded,
		"failed": failed, "failed_paths": failedPaths,
	})
}

func (s *Server) listTrash(c *gin.Context) {
	out := make([]gin.H, 0) // 避免空结果序列化为 null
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
	type renameEntry struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	renamed := []renameEntry{}
	for _, name := range req.Names {
		// 从 manifest 找原始路径（按文件名匹配，与删除时写入格式一致）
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
		relFS, ok := safeRel(orig)
		if !ok {
			continue
		}
		// 找回收站里实际文件
		filepath.Walk(config.C.TrashDir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || info.Name() != name {
				return nil
			}
			dst := absOf(relFS)
			os.MkdirAll(filepath.Dir(dst), 0755)
			// 恢复统一「重命名加后缀」，绝不覆盖现有文件（Q18=②）
			if _, e := os.Stat(dst); e == nil {
				base := strings.TrimSuffix(name, filepath.Ext(name))
				ext := filepath.Ext(name)
				for i := 1; ; i++ {
					candidate := filepath.Join(filepath.Dir(dst), fmt.Sprintf("%s_恢复%d%s", base, i, ext))
					if _, e := os.Stat(candidate); os.IsNotExist(e) {
						dst = candidate
						break
					}
				}
				renamed = append(renamed, renameEntry{From: name, To: filepath.Base(dst)})
			}
			if err := moveAcrossFS(path, dst); err == nil {
				restored++
			}
			return nil
		})
	}
	s.Scanner.ScanFull(nil)
	c.JSON(200, gin.H{"restored": restored, "renamed": renamed})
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

// ---- 整理：重命名 ----

// validateRenameName 校验并规范化重命名目标名（basename）。
// 规则取 ext4 ∩ NTFS 的严格交集：首尾空格/点自动 trim（Q15），禁用 NTFS 非法字符
// 与控制字符，禁用保留名（含带扩展名变体），长度 ≤ 255 字节。
// 返回 (规范化名称, 错误说明)；错误说明为空表示通过。
func validateRenameName(raw string) (string, string) {
	name := strings.Trim(raw, " .")
	if name == "" {
		return "", "名称不能为空"
	}
	if len([]byte(name)) > 255 {
		return "", "名称过长（最多 255 字节）"
	}
	for _, r := range name {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return "", "名称含有非法字符：< > : \" / \\ | ? *"
		}
	}
	// 保留名（去掉扩展名后判断，CON.txt / com1.jpg 也命中）
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	u := strings.ToUpper(stem)
	reserved := u == "CON" || u == "PRN" || u == "AUX" || u == "NUL" ||
		(len(u) == 4 && ((strings.HasPrefix(u, "COM") && u[3] >= '1' && u[3] <= '9') ||
			(strings.HasPrefix(u, "LPT") && u[3] >= '1' && u[3] <= '9')))
	if reserved {
		return "", "名称是系统保留名，请换一个"
	}
	return name, ""
}

// renameAsset 重命名单个文件或目录（仅同目录内改 basename，不夹带移动）。
// 流程：校验 → 抑制 inotify → os.Rename → 事务更新 DB path（目录展开子树）→ 失败回滚磁盘。
func (s *Server) renameAsset(c *gin.Context) {
	var req struct {
		Path string `json:"path" binding:"required"` // 源相对路径（/ 分隔）
		Name string `json:"name" binding:"required"` // 目标 basename
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	oldFS, ok := safeRel(req.Path)
	if !ok {
		c.JSON(400, gin.H{"error": "非法路径"})
		return
	}
	oldRel := filepath.ToSlash(oldFS)

	newName, errMsg := validateRenameName(req.Name)
	if errMsg != "" {
		c.JSON(400, gin.H{"error": errMsg})
		return
	}

	src := absOf(oldFS)
	fi, err := os.Stat(src)
	if err != nil {
		c.JSON(404, gin.H{"error": "源文件或目录不存在"})
		return
	}

	// 重名 / 大小写冲突：同目录排除自身后，大小写不敏感比较（挂载盘 NTFS 大小写不敏感）。
	parentAbs := filepath.Dir(src)
	if entries, e := os.ReadDir(parentAbs); e == nil {
		selfBase := filepath.Base(oldFS)
		for _, entry := range entries {
			if entry.Name() == selfBase {
				continue
			}
			if strings.EqualFold(entry.Name(), newName) {
				c.JSON(409, gin.H{"error": "目标名称已存在（或大小写冲突）：" + newName})
				return
			}
		}
	}

	newFS := filepath.Join(filepath.Dir(oldFS), newName)
	newRel := filepath.ToSlash(newFS)
	if oldRel == newRel {
		c.JSON(200, gin.H{"path": newRel, "name": newName, "unchanged": true})
		return
	}
	dst := absOf(newFS)
	isDir := fi.IsDir()

	// 抑制窗口：磁盘改名与 DB 更新期间的 RENAME 事件必须忽略，
	// 否则 scanner 会把手动 path UPDATE 覆盖成「删旧 + 建新」。
	if s.Scanner != nil {
		mutes := []string{oldRel, newRel}
		if isDir {
			mutes = append(mutes, listFilesUnder(oldRel)...)
			mutes = append(mutes, listFilesUnder(newRel)...)
		}
		s.Scanner.MutePaths(mutes, 2*time.Second)
	}

	// 1) 磁盘改名
	if err := os.Rename(src, dst); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}

	// 2) 事务更新 DB path；目录展开子树逐条 UPDATE（方案 A）。
	tx, err := db.DB.Begin()
	if err != nil {
		os.Rename(dst, src) // 回滚磁盘
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	rollback := func(e error) {
		tx.Rollback()
		os.Rename(dst, src) // DB 失败 → 磁盘反向回滚
		c.JSON(500, gin.H{"error": e.Error()})
	}
	if isDir {
		for _, f := range listFilesUnder(newRel) {
			oldPath := oldRel + strings.TrimPrefix(f, newRel)
			if _, e := tx.Exec(`UPDATE assets SET path=? WHERE path=?`, f, oldPath); e != nil {
				rollback(e)
				return
			}
		}
	} else {
		if _, e := tx.Exec(`UPDATE assets SET path=? WHERE path=?`, newRel, oldRel); e != nil {
			rollback(e)
			return
		}
	}
	if e := tx.Commit(); e != nil {
		os.Rename(dst, src)
		c.JSON(500, gin.H{"error": e.Error()})
		return
	}

	c.JSON(200, gin.H{"path": newRel, "name": newName, "unchanged": false})
}

// 确保 sha256 包被使用（秒传校验的占位，未来扩展用）
var _ = sha256.Size
var _ = hex.EncodeToString
