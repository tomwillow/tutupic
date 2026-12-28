package api

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
	"tutupic/internal/db"
	"tutupic/internal/scanner"
)

// ---- 重复文件扫描与清理 ----

type dupItem struct {
	Path     string
	Size     int64
	ThumbURL string
	Selected bool // 是否属于本次扫描的「原选中文件」集合
	Mtime    int64
}

type dupGroup struct {
	Hash  string
	Items []dupItem
}

type dupItemResp struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	ThumbURL string `json:"thumb_url"`
	Selected bool   `json:"selected"`
	Mtime    int64  `json:"mtime"`
}

type dupGroupResp struct {
	Hash     string        `json:"hash"`
	HasOther bool          `json:"has_other"`
	Items    []dupItemResp `json:"items"`
}

type dupProgressResp struct {
	ScanID    string         `json:"scan_id"`
	Status    string         `json:"status"` // running / done / cancelled
	Total     int            `json:"total"`
	Processed int            `json:"processed"`
	Percent   float64        `json:"percent"`
	Speed     float64        `json:"speed"`  // 文件/秒
	Elapsed   float64        `json:"elapsed"` // 秒
	ETA       float64        `json:"eta"`     // 秒（剩余预估）
	Skipped   int            `json:"skipped"`
	Groups    []dupGroupResp `json:"groups"`
}

type dupJob struct {
	mu      sync.Mutex
	ID      string
	Total   int
	Started time.Time

	Processed       int
	Skipped         int
	CancelRequested bool
	Done            bool
	Cancelled       bool

	groups []dupGroup
	byHash map[string]int
	seen   map[string]bool
}

func (j *dupJob) isDone() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Done
}

func (j *dupJob) cancelled() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.CancelRequested
}

func (j *dupJob) requestCancel() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.CancelRequested = true
}

func (j *dupJob) tick() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Processed++
}

func (j *dupJob) skip() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Skipped++
}

func (j *dupJob) addItem(hash string, item dupItem) {
	j.mu.Lock()
	defer j.mu.Unlock()
	idx, ok := j.byHash[hash]
	if !ok {
		idx = len(j.groups)
		j.byHash[hash] = idx
		j.groups = append(j.groups, dupGroup{Hash: hash})
	}
	j.groups[idx].Items = append(j.groups[idx].Items, item)
}

func (j *dupJob) finish() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Done = true
	j.Cancelled = j.CancelRequested
}

func (j *dupJob) snapshot() dupProgressResp {
	j.mu.Lock()
	defer j.mu.Unlock()
	status := "running"
	if j.Done {
		status = "done"
		if j.Cancelled {
			status = "cancelled"
		}
	}
	elapsed := time.Since(j.Started).Seconds()
	if elapsed < 0.001 {
		elapsed = 0.001
	}
	percent := 0.0
	if j.Total > 0 {
		percent = float64(j.Processed) / float64(j.Total) * 100
	}
	speed := float64(j.Processed) / elapsed
	eta := 0.0
	if !j.Done && speed > 0 && j.Total > j.Processed {
		eta = float64(j.Total-j.Processed) / speed
	}
	groups := make([]dupGroupResp, 0, len(j.groups))
	for _, g := range j.groups {
		if len(g.Items) < 2 {
			continue
		}
		items := make([]dupItemResp, 0, len(g.Items))
		hasOther := false
		for _, it := range g.Items {
			items = append(items, dupItemResp{
				Path: it.Path, Size: it.Size, ThumbURL: it.ThumbURL,
				Selected: it.Selected, Mtime: it.Mtime,
			})
			if !it.Selected {
				hasOther = true
			}
		}
		groups = append(groups, dupGroupResp{Hash: g.Hash, HasOther: hasOther, Items: items})
	}
	return dupProgressResp{
		ScanID: j.ID, Status: status, Total: j.Total, Processed: j.Processed,
		Percent: percent, Speed: speed, Elapsed: elapsed, ETA: eta, Skipped: j.Skipped,
		Groups: groups,
	}
}

// DuplicateManager 维护单任务扫描状态；同一时刻只允许一个扫描任务。
type DuplicateManager struct {
	mu     sync.Mutex
	active *dupJob
	OnFile func(rel string) // 仅供测试注入中止/并发时机
}

func NewDuplicateManager() *DuplicateManager { return &DuplicateManager{} }

func (m *DuplicateManager) CurrentID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil {
		return ""
	}
	return m.active.ID
}

func (m *DuplicateManager) find(id string) *dupJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil || m.active.ID != id {
		return nil
	}
	return m.active
}

var defaultDupManager = NewDuplicateManager()
var defaultDupOnce sync.Once

func (s *Server) dups() *DuplicateManager {
	if s.Duplicates != nil {
		return s.Duplicates
	}
	defaultDupOnce.Do(func() {})
	return defaultDupManager
}

// expandDupSources 展开选中路径：文件夹递归取媒体文件，按 filepath.Walk 自然顺序。
func expandDupSources(paths []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(rel string) {
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	for _, raw := range paths {
		relFS, ok := safeRel(raw)
		if !ok {
			continue
		}
		rel := filepath.ToSlash(relFS)
		abs := filepath.Join(config.C.PhotosRoot, relFS)
		info, err := os.Stat(abs)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			if config.IsMedia(strings.ToLower(filepath.Ext(rel))) && !db.IsExcludedPath(rel) {
				add(rel)
			}
			continue
		}
		_ = filepath.Walk(abs, func(p string, fi os.FileInfo, err error) error {
			if err != nil || fi == nil {
				return nil
			}
			if fi.IsDir() {
				if p != abs && strings.HasPrefix(fi.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(fi.Name(), ".") {
				return nil
			}
			r, err := filepath.Rel(config.C.PhotosRoot, p)
			if err != nil {
				return nil
			}
			child := filepath.ToSlash(r)
			if db.IsExcludedPath(child) || !config.IsMedia(strings.ToLower(filepath.Ext(child))) {
				return nil
			}
			add(child)
			return nil
		})
	}
	return out, nil
}

func (s *Server) duplicateScan(c *gin.Context) {
	var req struct {
		Paths []string `json:"paths" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	sources, err := expandDupSources(req.Paths)
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	m := s.dups()
	m.mu.Lock()
	if m.active != nil && !m.active.isDone() {
		m.mu.Unlock()
		c.JSON(409, gin.H{"error": "扫描进行中"})
		return
	}
	job := &dupJob{
		ID:      fmt.Sprintf("%d", time.Now().UnixNano()),
		Total:   len(sources),
		Started: time.Now(),
		byHash:  map[string]int{},
		seen:    map[string]bool{},
	}
	m.active = job
	onFile := m.OnFile
	m.mu.Unlock()

	go m.run(job, sources, onFile)
	c.JSON(200, gin.H{"scan_id": job.ID, "total": job.Total})
}

func (m *DuplicateManager) run(job *dupJob, sources []string, onFile func(string)) {
	sourceSet := map[string]bool{}
	for _, p := range sources {
		sourceSet[p] = true
	}
	// 按「选中源文件 + 每个源文件的同大小候选」构造自然碰到顺序，路径只出现一次。
	ordered := []string{}
	seen := map[string]bool{}
	add := func(p string) {
		if seen[p] {
			return
		}
		seen[p] = true
		ordered = append(ordered, p)
	}
	for _, src := range sources {
		add(src)
		abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(src))
		fi, err := os.Stat(abs)
		if err != nil {
			continue
		}
		cands, err := db.AssetsBySize(fi.Size())
		if err != nil {
			continue
		}
		for _, a := range cands {
			if !config.IsMedia(strings.ToLower(filepath.Ext(a.Path))) || db.IsExcludedPath(a.Path) {
				continue
			}
			add(a.Path)
		}
	}
	for _, rel := range ordered {
		if job.cancelled() {
			break
		}
		if onFile != nil {
			onFile(rel)
		}
		if job.cancelled() {
			break
		}
		abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(rel))
		fi, err := os.Stat(abs)
		if err != nil {
			job.skip()
			if sourceSet[rel] {
				job.tick()
			}
			continue
		}
		h, err := scanner.EnsureHash(rel, abs)
		if err != nil || h == "" {
			job.skip()
			if sourceSet[rel] {
				job.tick()
			}
			continue
		}
		job.addItem(h, dupItem{
			Path:     rel,
			Size:     fi.Size(),
			ThumbURL: "/api/thumb?path=" + urlQuery(rel) + "&size=320",
			Selected: sourceSet[rel],
			Mtime:    fi.ModTime().Unix(),
		})
		if sourceSet[rel] {
			job.tick()
		}
	}
	job.finish()
}

func (s *Server) duplicateProgress(c *gin.Context) {
	job := s.dups().find(c.Query("scan_id"))
	if job == nil {
		c.JSON(404, gin.H{"error": "扫描任务不存在"})
		return
	}
	c.JSON(200, job.snapshot())
}

func (s *Server) duplicateCancel(c *gin.Context) {
	var req struct {
		ScanID string `json:"scan_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	job := s.dups().find(req.ScanID)
	if job == nil {
		c.JSON(404, gin.H{"error": "扫描任务不存在"})
		return
	}
	job.requestCancel()
	c.JSON(200, gin.H{"ok": true})
}

// duplicateClean 按各组保留项反查同 hash 全部副本，将未保留项移入回收站。
func (s *Server) duplicateClean(c *gin.Context) {
	var req struct {
		Keep []string `json:"keep" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	keepSet := map[string]bool{}
	hashes := map[string]bool{}
	for _, raw := range req.Keep {
		relFS, ok := safeRel(raw)
		if !ok {
			continue
		}
		rel := filepath.ToSlash(relFS)
		a, err := db.GetByPath(rel)
		if err != nil || a.SHA256 == "" {
			c.JSON(400, gin.H{"error": "保留项未索引或无 hash: " + rel})
			return
		}
		keepSet[rel] = true
		hashes[a.SHA256] = true
	}
	if len(keepSet) == 0 {
		c.JSON(400, gin.H{"error": "请为每个重复组指定保留项"})
		return
	}
	groupPaths := map[string]bool{}
	for h := range hashes {
		assets, err := db.AssetsByHash(h)
		if err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		hasKeep := false
		for _, a := range assets {
			groupPaths[a.Path] = true
			if keepSet[a.Path] {
				hasKeep = true
			}
		}
		if !hasKeep {
			c.JSON(400, gin.H{"error": "每组必须至少保留一个文件"})
			return
		}
	}
	var del []string
	for p := range groupPaths {
		if !keepSet[p] {
			del = append(del, p)
		}
	}
	sort.Strings(del)
	moved, succeeded, failed := 0, 0, 0
	failedPaths := []string{}
	for _, rel := range del {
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
