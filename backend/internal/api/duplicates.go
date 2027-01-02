package api

import (
	"os"
	"path/filepath"
	"strconv"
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
	Status    string         `json:"status"` // queued / running / done / cancelled
	Total     int            `json:"total"`
	Processed int            `json:"processed"`
	Percent   float64        `json:"percent"`
	Speed     float64        `json:"speed"`  // 文件/秒
	Elapsed   float64        `json:"elapsed"` // 秒
	ETA       float64        `json:"eta"`     // 秒（剩余预估）
	Skipped   int            `json:"skipped"`
	Groups    []dupGroupResp `json:"groups"`
}

type dupTaskResp struct {
	ScanID     string   `json:"scan_id"`
	Status     string   `json:"status"`
	Total      int      `json:"total"`
	Processed  int      `json:"processed"`
	Percent    float64  `json:"percent"`
	Speed      float64  `json:"speed"`
	Elapsed    float64  `json:"elapsed"`
	ETA        float64  `json:"eta"`
	Skipped    int      `json:"skipped"`
	GroupCount int      `json:"group_count"`
	Sources    []string `json:"sources"`
	CreatedAt  int64    `json:"created_at"`  // unix ms
	FinishedAt int64    `json:"finished_at"` // unix ms
	Error      string   `json:"error"`
}

const dupCheckpointEvery = 10

type dupJob struct {
	mu      sync.Mutex
	ID      string
	Total   int
	Status  string // queued / running / done / cancelled
	Started time.Time

	BaseElapsedMS   int64
	Cursor          int
	Ordered         []string
	Sources         []string
	SourceFiles     []string
	CreatedAt       int64
	Processed       int
	Skipped         int
	CancelRequested bool
	Done            bool

	groups    []dupGroup
	byHash    map[string]int
	sourceSet map[string]bool
	onFile    func(rel string)
}

func (j *dupJob) status() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Status
}

func (j *dupJob) setStatus(s string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Status = s
}

func (j *dupJob) cursor() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Cursor
}

func (j *dupJob) setCursor(n int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Cursor = n
}

func (j *dupJob) cancelled() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.CancelRequested || j.Status == "cancelled"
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

func (j *dupJob) finish(status string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Status = status
	j.Done = true
}

func (j *dupJob) elapsedMS() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.Status == "running" {
		return j.BaseElapsedMS + time.Since(j.Started).Milliseconds()
	}
	return j.BaseElapsedMS
}

func (j *dupJob) snapshot() dupProgressResp {
	j.mu.Lock()
	defer j.mu.Unlock()
	status := j.Status
	elapsed := float64(j.BaseElapsedMS) / 1000
	if status == "running" {
		elapsed += time.Since(j.Started).Seconds()
	}
	if elapsed < 0.001 {
		elapsed = 0.001
	}
	percent := 0.0
	if j.Total > 0 {
		percent = float64(j.Processed) / float64(j.Total) * 100
	}
	speed := 0.0
	if status == "running" || status == "done" || status == "cancelled" {
		speed = float64(j.Processed) / elapsed
	}
	eta := 0.0
	if status == "running" && speed > 0 && j.Total > j.Processed {
		eta = float64(j.Total-j.Processed) / speed
	}
	return dupProgressResp{
		ScanID: j.ID, Status: status, Total: j.Total, Processed: j.Processed,
		Percent: percent, Speed: speed, Elapsed: elapsed, ETA: eta, Skipped: j.Skipped,
		Groups: visibleGroups(j.groups),
	}
}

func (j *dupJob) toTask() *db.DupTask {
	j.mu.Lock()
	defer j.mu.Unlock()
	groups := make([]db.DupTaskGroup, 0, len(j.groups))
	for _, g := range j.groups {
		items := make([]db.DupTaskItem, 0, len(g.Items))
		for _, it := range g.Items {
			items = append(items, db.DupTaskItem{
				Path: it.Path, Size: it.Size, ThumbURL: it.ThumbURL,
				Selected: it.Selected, Mtime: it.Mtime,
			})
		}
		groups = append(groups, db.DupTaskGroup{Hash: g.Hash, Items: items})
	}
	elapsedMS := j.BaseElapsedMS
	if j.Status == "running" {
		elapsedMS += time.Since(j.Started).Milliseconds()
	}
	return &db.DupTask{
		ID: j.ID, Sources: append([]string{}, j.Sources...),
		SourceFiles: append([]string{}, j.SourceFiles...), Ordered: append([]string{}, j.Ordered...),
		Cursor: j.Cursor, Total: j.Total, Processed: j.Processed, Skipped: j.Skipped,
		Groups: groups, Status: j.Status, ElapsedMS: elapsedMS,
		CreatedAt: j.CreatedAt,
	}
}

func visibleGroups(groups []dupGroup) []dupGroupResp {
	out := make([]dupGroupResp, 0, len(groups))
	for _, g := range groups {
		if len(g.Items) < 2 {
			continue
		}
		items := make([]dupItemResp, 0, len(g.Items))
		hasSelected := false
		hasOther := false
		for _, it := range g.Items {
			items = append(items, dupItemResp{
				Path: it.Path, Size: it.Size, ThumbURL: it.ThumbURL,
				Selected: it.Selected, Mtime: it.Mtime,
			})
			if it.Selected {
				hasSelected = true
			} else {
				hasOther = true
			}
		}
		// 扫描计划包含全库同大小候选，用来查找「别处」的副本；
		// 组内若没有任何原选中项，就是与本次任务无关的别人家的重复，不进入处理页。
		if !hasSelected {
			continue
		}
		out = append(out, dupGroupResp{Hash: g.Hash, HasOther: hasOther, Items: items})
	}
	return out
}

func jobFromTask(t *db.DupTask) *dupJob {
	groups := make([]dupGroup, 0, len(t.Groups))
	byHash := map[string]int{}
	for i, g := range t.Groups {
		byHash[g.Hash] = i
		items := make([]dupItem, 0, len(g.Items))
		for _, it := range g.Items {
			items = append(items, dupItem{
				Path: it.Path, Size: it.Size, ThumbURL: it.ThumbURL,
				Selected: it.Selected, Mtime: it.Mtime,
			})
		}
		groups = append(groups, dupGroup{Hash: g.Hash, Items: items})
	}
	sourceSet := map[string]bool{}
	for _, p := range t.SourceFiles {
		sourceSet[p] = true
	}
	total := t.Total
	if total == 0 {
		total = len(t.SourceFiles)
	}
	return &dupJob{
		ID: t.ID, Total: total, Status: t.Status, Started: time.Now(),
		BaseElapsedMS: t.ElapsedMS, Cursor: t.Cursor,
		Ordered: append([]string{}, t.Ordered...),
		Sources: append([]string{}, t.Sources...),
		SourceFiles: append([]string{}, t.SourceFiles...),
		CreatedAt: t.CreatedAt, Processed: t.Processed, Skipped: t.Skipped,
		groups: groups, byHash: byHash, sourceSet: sourceSet,
	}
}

func taskToProgress(t *db.DupTask) dupProgressResp {
	status := t.Status
	elapsed := float64(t.ElapsedMS) / 1000
	if elapsed < 0.001 {
		elapsed = 0.001
	}
	percent := 0.0
	if t.Total > 0 {
		percent = float64(t.Processed) / float64(t.Total) * 100
	}
	speed := 0.0
	if status == "done" || status == "cancelled" {
		speed = float64(t.Processed) / elapsed
	}
	groups := make([]dupGroup, 0, len(t.Groups))
	for _, g := range t.Groups {
		items := make([]dupItem, 0, len(g.Items))
		for _, it := range g.Items {
			items = append(items, dupItem{
				Path: it.Path, Size: it.Size, ThumbURL: it.ThumbURL,
				Selected: it.Selected, Mtime: it.Mtime,
			})
		}
		groups = append(groups, dupGroup{Hash: g.Hash, Items: items})
	}
	return dupProgressResp{
		ScanID: t.ID, Status: status, Total: t.Total, Processed: t.Processed,
		Percent: percent, Speed: speed, Elapsed: elapsed, ETA: 0, Skipped: t.Skipped,
		Groups: visibleGroups(groups),
	}
}

// DuplicateManager 维护持久化任务列表；后台按创建顺序 FIFO 串行执行，
// 服务重启后自动恢复 queued / running 任务并从检查点继续。
type DuplicateManager struct {
	mu     sync.Mutex
	once   sync.Once
	started bool
	stopCh chan struct{}
	doneCh chan struct{}
	wake   chan struct{}
	active *dupJob
	jobs   map[string]*dupJob
	OnFile func(rel string) // 仅供测试注入中止/并发时机
}

func NewDuplicateManager() *DuplicateManager {
	return &DuplicateManager{
		wake: make(chan struct{}, 1),
		jobs: map[string]*dupJob{},
	}
}

func (m *DuplicateManager) CurrentID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil {
		return ""
	}
	return m.active.ID
}

func (m *DuplicateManager) Start() {
	m.once.Do(func() {
		m.mu.Lock()
		m.stopCh = make(chan struct{})
		m.doneCh = make(chan struct{})
		m.started = true
		m.mu.Unlock()
		go m.loop()
	})
}

// StopAsync 发出停止信号，不等待 worker 退出（可在 OnFile 钩子内调用）。
func (m *DuplicateManager) StopAsync() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopCh != nil {
		select {
		case <-m.stopCh:
		default:
			close(m.stopCh)
		}
	}
}

// Stop 停止 worker 并等待其退出；不可在 OnFile 钩子内同步调用（会自锁）。
func (m *DuplicateManager) Stop() {
	m.StopAsync()
	m.mu.Lock()
	doneCh := m.doneCh
	m.mu.Unlock()
	if doneCh != nil {
		<-doneCh
	}
}

func (m *DuplicateManager) stopped() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopCh == nil {
		return false
	}
	select {
	case <-m.stopCh:
		return true
	default:
		return false
	}
}

func (m *DuplicateManager) notify() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *DuplicateManager) loop() {
	defer close(m.doneCh)
	for {
		if m.stopped() {
			return
		}
		job := m.claimNext()
		if job == nil {
			select {
			case <-m.stopCh:
				return
			case <-m.wake:
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		m.run(job)
	}
}

func (m *DuplicateManager) claimNext() *dupJob {
	m.mu.Lock()
	if m.active != nil && m.active.status() == "running" {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	tasks, err := db.PendingDupTasks()
	if err != nil {
		return nil
	}
	for i := range tasks {
		t := &tasks[i]
		m.mu.Lock()
		if m.active != nil && m.active.status() == "running" {
			m.mu.Unlock()
			return nil
		}
		if existing, ok := m.jobs[t.ID]; ok && existing.status() == "running" {
			m.mu.Unlock()
			continue
		}
		if err := db.SetDupTaskStatus(t.ID, "running", 0, ""); err != nil {
			m.mu.Unlock()
			continue
		}
		job := jobFromTask(t)
		job.setStatus("running")
		m.active = job
		m.jobs[job.ID] = job
		onFile := m.OnFile
		m.mu.Unlock()
		job.onFile = onFile
		return job
	}
	return nil
}

func (m *DuplicateManager) checkpoint(job *dupJob) {
	_ = db.SaveDupTaskCheckpoint(job.toTask())
}

func (m *DuplicateManager) run(job *dupJob) {
	defer func() {
		m.mu.Lock()
		if m.active == job {
			m.active = nil
		}
		m.mu.Unlock()
	}()

	ordered := append([]string{}, job.Ordered...)
	for i := job.cursor(); i < len(ordered); i++ {
		if m.stopped() {
			// 服务关闭/重启：保留 running 状态与当前检查点，下次启动从 Cursor 继续
			m.checkpoint(job)
			return
		}
		rel := ordered[i]
		if job.cancelled() {
			break
		}
		if job.onFile != nil {
			job.onFile(rel)
		}
		if m.stopped() {
			// OnFile 钩子里触发了服务停止：不处理当前文件，保留 running 供下次续跑
			m.checkpoint(job)
			return
		}
		if job.cancelled() {
			break
		}
		abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(rel))
		fi, err := os.Stat(abs)
		if err != nil {
			job.skip()
			if job.sourceSet[rel] {
				job.tick()
			}
			continue
		}
		h, err := scanner.EnsureHash(rel, abs)
		if err != nil || h == "" {
			job.skip()
			if job.sourceSet[rel] {
				job.tick()
			}
			continue
		}
		job.addItem(h, dupItem{
			Path:     rel,
			Size:     fi.Size(),
			ThumbURL: "/api/thumb?path=" + urlQuery(rel) + "&size=320",
			Selected: job.sourceSet[rel],
			Mtime:    fi.ModTime().Unix(),
		})
		if job.sourceSet[rel] {
			job.tick()
		}
		job.setCursor(i + 1)
		if (i+1)%dupCheckpointEvery == 0 {
			m.checkpoint(job)
		}
	}
	status := "done"
	if job.cancelled() {
		status = "cancelled"
	}
	job.finish(status)
	m.checkpoint(job)
	_ = db.SetDupTaskStatus(job.ID, status, time.Now().UnixNano(), "")
}

var defaultDupManager = NewDuplicateManager()

func (s *Server) dups() *DuplicateManager {
	if s.Duplicates != nil {
		return s.Duplicates
	}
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

// buildOrdered 按「选中源文件 + 每个源文件的同大小候选」构造自然碰到顺序，路径只出现一次。
func buildOrdered(sources []string) []string {
	ordered := []string{}
	seen := map[string]bool{}
	sizeCache := map[int64][]string{}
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
		cands, ok := sizeCache[fi.Size()]
		if !ok {
			rows, err := db.AssetsBySize(fi.Size())
			if err != nil {
				cands = nil
			} else {
				cands = make([]string, 0, len(rows))
				for _, a := range rows {
					if config.IsMedia(strings.ToLower(filepath.Ext(a.Path))) && !db.IsExcludedPath(a.Path) {
						cands = append(cands, a.Path)
					}
				}
			}
			sizeCache[fi.Size()] = cands
		}
		for _, p := range cands {
			add(p)
		}
	}
	return ordered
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
	createdAt := time.Now().UnixNano()
	task := &db.DupTask{
		ID:          strconv.FormatInt(createdAt, 10),
		Sources:     append([]string{}, req.Paths...),
		SourceFiles: sources,
		Ordered:     buildOrdered(sources),
		Total:       len(sources),
		Status:      "queued",
		CreatedAt:   createdAt,
	}
	if err := db.InsertDupTask(task); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	m := s.dups()
	m.mu.Lock()
	m.jobs[task.ID] = jobFromTask(task)
	m.mu.Unlock()
	m.notify()
	c.JSON(200, gin.H{"scan_id": task.ID, "total": task.Total, "status": "queued"})
}

func (s *Server) duplicateProgress(c *gin.Context) {
	id := c.Query("scan_id")
	m := s.dups()
	m.mu.Lock()
	job, ok := m.jobs[id]
	m.mu.Unlock()
	if ok {
		c.JSON(200, job.snapshot())
		return
	}
	t, err := db.GetDupTask(id)
	if err != nil {
		c.JSON(404, gin.H{"error": "扫描任务不存在"})
		return
	}
	c.JSON(200, taskToProgress(t))
}

func (s *Server) duplicateCancel(c *gin.Context) {
	var req struct {
		ScanID string `json:"scan_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	m := s.dups()
	m.mu.Lock()
	job, ok := m.jobs[req.ScanID]
	m.mu.Unlock()
	if ok {
		if job.status() == "queued" {
			job.finish("cancelled")
			_ = db.SetDupTaskStatus(job.ID, "cancelled", time.Now().UnixNano(), "")
		} else if job.status() == "running" {
			job.requestCancel()
		}
		c.JSON(200, gin.H{"ok": true})
		return
	}
	t, err := db.GetDupTask(req.ScanID)
	if err != nil {
		c.JSON(404, gin.H{"error": "扫描任务不存在"})
		return
	}
	if t.Status == "queued" || t.Status == "running" {
		_ = db.SetDupTaskStatus(t.ID, "cancelled", time.Now().UnixNano(), "")
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) duplicateList(c *gin.Context) {
	tasks, err := db.ListDupTasks()
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	m := s.dups()
	m.mu.Lock()
	jobs := make(map[string]*dupJob, len(m.jobs))
	for k, v := range m.jobs {
		jobs[k] = v
	}
	m.mu.Unlock()
	out := make([]dupTaskResp, 0, len(tasks))
	for i := range tasks {
		t := &tasks[i]
		p := taskToProgress(t)
		if job, ok := jobs[t.ID]; ok {
			p = job.snapshot()
		}
		out = append(out, dupTaskResp{
			ScanID: p.ScanID, Status: p.Status, Total: p.Total, Processed: p.Processed,
			Percent: p.Percent, Speed: p.Speed, Elapsed: p.Elapsed, ETA: p.ETA, Skipped: p.Skipped,
			GroupCount: len(p.Groups), Sources: t.Sources,
			CreatedAt: t.CreatedAt / 1e6, FinishedAt: t.FinishedAt / 1e6,
			Error: t.Error,
		})
	}
	c.JSON(200, gin.H{"tasks": out})
}

func (s *Server) duplicateFinish(c *gin.Context) {
	var req struct {
		ScanID string `json:"scan_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	if err := db.DeleteDupTask(req.ScanID); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	m := s.dups()
	m.mu.Lock()
	delete(m.jobs, req.ScanID)
	m.mu.Unlock()
	c.JSON(200, gin.H{"ok": true})
}
