package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
	"tutupic/internal/db"
	"tutupic/internal/scanner"
)

func setupDupTest(t *testing.T) (*Server, *gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	cache := filepath.Join(t.TempDir(), "cache")
	trash := filepath.Join(t.TempDir(), "trash")
	for _, d := range []string{cache, trash} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Open(filepath.Join(t.TempDir(), "test.db")); err != nil {
		t.Fatal(err)
	}
	old := config.C
	config.C.PhotosRoot = root
	config.C.CacheDir = cache
	config.C.TrashDir = trash
	config.C.MediaExts = []string{".jpg", ".jpeg", ".png", ".heic", ".heif", ".cr2", ".mp4", ".mov", ".avi", ".mts"}
	t.Cleanup(func() { config.C = old })

	s := &Server{Duplicates: NewDuplicateManager()}
	s.Duplicates.Start()
	t.Cleanup(s.Duplicates.Stop)
	return s, s.Router(), root
}

func addDupFile(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		t.Fatal(err)
	}
	a, err := scanner.BuildAsset(rel, abs, info, strings.ToLower(filepath.Ext(rel)))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertAsset(a); err != nil {
		t.Fatal(err)
	}
}

func postJSON(r *gin.Engine, path string, body interface{}) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func waitDupDone(t *testing.T, r *gin.Engine, scanID string) dupProgress {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/api/duplicates/progress?scan_id="+scanID, nil))
		if w.Code != 200 {
			t.Fatalf("progress HTTP %d: %s", w.Code, w.Body.String())
		}
		var p dupProgress
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatalf("decode progress: %v", err)
		}
		if p.Status == "done" || p.Status == "cancelled" {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("扫描超时未完成")
	return dupProgress{}
}

type dupProgress struct {
	ScanID    string          `json:"scan_id"`
	Status    string          `json:"status"`
	Total     int             `json:"total"`
	Processed int             `json:"processed"`
	Percent   float64         `json:"percent"`
	Speed     float64         `json:"speed"`
	Elapsed   float64         `json:"elapsed"`
	ETA       float64         `json:"eta"`
	Skipped   int             `json:"skipped"`
	Groups    []dupGroupJSON  `json:"groups"`
}

type dupGroupJSON struct {
	Hash     string `json:"hash"`
	HasOther bool   `json:"has_other"`
	Items    []struct {
		Path     string `json:"path"`
		Size     int64  `json:"size"`
		ThumbURL string `json:"thumb_url"`
		Selected bool   `json:"selected"`
	} `json:"items"`
}

func TestDuplicateScanGroupsAndProgress(t *testing.T) {
	s, r, root := setupDupTest(t)
	addDupFile(t, root, "sel/a.jpg", "DUPLICATE-1")
	addDupFile(t, root, "sel/b.jpg", "DUPLICATE-1")
	addDupFile(t, root, "other/c.jpg", "DUPLICATE-1")
	addDupFile(t, root, "sel/unique.jpg", "UNIQUE-content")
	addDupFile(t, root, "other/d.jpg", "OTHER-content")
	// 非媒体文件即使内容与重复文件相同，也应忽略
	addDupFile(t, root, "sel/note.txt", "DUPLICATE-1")

	w := postJSON(r, "/api/duplicates/scan", map[string]interface{}{"paths": []string{"sel"}})
	if w.Code != 200 {
		t.Fatalf("scan HTTP %d: %s", w.Code, w.Body.String())
	}
	var started struct {
		ScanID string `json:"scan_id"`
		Total  int    `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	if started.Total != 3 {
		t.Fatalf("total = %d, want 3 (仅3个媒体文件)", started.Total)
	}
	p := waitDupDone(t, r, started.ScanID)
	if p.Status != "done" || p.Processed != 3 || p.Percent != 100 {
		t.Fatalf("进度异常: %+v", p)
	}
	if p.Speed <= 0 || p.Elapsed < 0 || p.ETA != 0 {
		t.Fatalf("速度/时间指标异常: speed=%f elapsed=%f eta=%f", p.Speed, p.Elapsed, p.ETA)
	}
	if len(p.Groups) != 1 {
		t.Fatalf("重复组数 = %d, want 1", len(p.Groups))
	}
	g := p.Groups[0]
	if !g.HasOther || len(g.Items) != 3 {
		t.Fatalf("组内容异常: has_other=%v items=%d", g.HasOther, len(g.Items))
	}
	wantPaths := []string{"sel/a.jpg", "sel/b.jpg", "other/c.jpg"}
	wantSel := []bool{true, true, false}
	for i, want := range wantPaths {
		if g.Items[i].Path != want || g.Items[i].Selected != wantSel[i] {
			t.Errorf("item[%d] = %s selected=%v, want %s/%v", i, g.Items[i].Path, g.Items[i].Selected, want, wantSel[i])
		}
		if g.Items[i].Size != int64(len("DUPLICATE-1")) || !strings.Contains(g.Items[i].ThumbURL, "size=320") {
			t.Errorf("item[%d] 缺少 size/thumb_url: %+v", i, g.Items[i])
		}
	}
	// hash 应已按需回填 DB，后续扫描命中缓存
	for _, rel := range wantPaths {
		a, err := db.GetByPath(rel)
		if err != nil || a.SHA256 == "" {
			t.Errorf("hash 未回填 %s: %+v err=%v", rel, a, err)
		}
	}
	if a, _ := db.GetByPath("sel/unique.jpg"); a.SHA256 == "" {
		t.Error("唯一文件的 hash 也应回填")
	}
	_ = s
}

func TestDuplicateScanCancelKeepsPartialResults(t *testing.T) {
	s, r, root := setupDupTest(t)
	addDupFile(t, root, "sel/a.jpg", "DUP")
	addDupFile(t, root, "sel/b.jpg", "DUP")
	addDupFile(t, root, "sel/unique.jpg", "UNIQUE")
	addDupFile(t, root, "other/c.jpg", "DUP")

	// 处理到 other/c.jpg 时触发中止：此时已扫完 a/b 两个源文件，unique 尚未处理，
	// 验证提前中止、保留已扫到的重复组，以及已算出的 hash 仍写回 DB。
	s.Duplicates.OnFile = func(rel string) {
		if rel == "other/c.jpg" {
			postJSON(r, "/api/duplicates/cancel", map[string]string{"scan_id": s.Duplicates.CurrentID()})
		}
	}
	w := postJSON(r, "/api/duplicates/scan", map[string]interface{}{"paths": []string{"sel"}})
	if w.Code != 200 {
		t.Fatalf("scan HTTP %d: %s", w.Code, w.Body.String())
	}
	var started struct{ ScanID string `json:"scan_id"` }
	_ = json.Unmarshal(w.Body.Bytes(), &started)
	p := waitDupDone(t, r, started.ScanID)
	if p.Status != "cancelled" {
		t.Fatalf("中止状态 = %s, want cancelled", p.Status)
	}
	if p.Processed >= p.Total {
		t.Fatalf("应提前中止: processed=%d total=%d", p.Processed, p.Total)
	}
	if len(p.Groups) != 1 || len(p.Groups[0].Items) < 2 {
		t.Fatalf("中止应保留已扫到的重复结果: %+v", p.Groups)
	}
	if a, _ := db.GetByPath("sel/a.jpg"); a.SHA256 == "" {
		t.Error("已算出的 hash 必须写回 DB")
	}
}

func deleteRunResult(t *testing.T, w *httptest.ResponseRecorder) struct {
	MovedToTrash int      `json:"moved_to_trash"`
	Succeeded    int      `json:"succeeded"`
	Failed       int      `json:"failed"`
	FailedPaths  []string `json:"failed_paths"`
} {
	t.Helper()
	var res struct {
		MovedToTrash int      `json:"moved_to_trash"`
		Succeeded    int      `json:"succeeded"`
		Failed       int      `json:"failed"`
		FailedPaths  []string `json:"failed_paths"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	return res
}

// 统一删除接口：/api/delete 是唯一批量删除入口，返回完整统计与失败路径。
func TestDeleteAssetsUnifiedResult(t *testing.T) {
	_, r, root := setupDupTest(t)
	addDupFile(t, root, "sel/a.jpg", "DUPLICATE-1")
	addDupFile(t, root, "sel/b.jpg", "DUPLICATE-1")
	addDupFile(t, root, "other/c.jpg", "DUPLICATE-1")

	w := postJSON(r, "/api/delete", map[string]interface{}{"paths": []string{"sel/b.jpg", "other/c.jpg"}})
	if w.Code != 200 {
		t.Fatalf("delete HTTP %d: %s", w.Code, w.Body.String())
	}
	res := deleteRunResult(t, w)
	if res.MovedToTrash != 2 || res.Succeeded != 2 || res.Failed != 0 || res.FailedPaths == nil || len(res.FailedPaths) != 0 {
		t.Fatalf("删除统计异常: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "sel", "a.jpg")); err != nil {
		t.Error("未选中的文件应仍在原位")
	}
	for _, rel := range []string{"sel/b.jpg", "other/c.jpg"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s 应已移入回收站", rel)
		}
		if _, err := db.GetByPath(rel); err == nil {
			t.Errorf("%s 应从 DB 移除", rel)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(config.C.TrashDir, time.Now().Format("2006.01.02")+".manifest"))
	if err != nil || !strings.Contains(string(manifest), "sel/b.jpg") || !strings.Contains(string(manifest), "other/c.jpg") {
		t.Fatalf("回收站 manifest 未记录两条删除: %v %s", err, string(manifest))
	}
	// 已被删的路径再次删除：静默计为失败并返回路径
	w = postJSON(r, "/api/delete", map[string]interface{}{"paths": []string{"sel/b.jpg"}})
	res2 := deleteRunResult(t, w)
	if res2.MovedToTrash != 0 || res2.Succeeded != 0 || res2.Failed != 1 || len(res2.FailedPaths) != 1 || res2.FailedPaths[0] != "sel/b.jpg" {
		t.Fatalf("失败路径统计异常: %+v", res2)
	}
	// 旧清理解除路由，避免两套删除实现并存
	w = postJSON(r, "/api/duplicates/clean", map[string]interface{}{"keep": []string{"sel/a.jpg"}})
	if w.Code != 404 {
		t.Fatalf("旧 /api/duplicates/clean 应已移除, got %d", w.Code)
	}
}

func TestDeleteAssetsDirectoryAndMissingFile(t *testing.T) {
	_, r, root := setupDupTest(t)
	addDupFile(t, root, "dir/a.jpg", "A")
	addDupFile(t, root, "dir/b.jpg", "B")
	addDupFile(t, root, "keep/c.jpg", "C")

	w := postJSON(r, "/api/delete", map[string]interface{}{"paths": []string{"dir", "ghost.jpg"}})
	if w.Code != 200 {
		t.Fatalf("delete HTTP %d: %s", w.Code, w.Body.String())
	}
	res := deleteRunResult(t, w)
	if res.MovedToTrash != 2 || res.Succeeded != 1 || res.Failed != 1 || len(res.FailedPaths) != 1 || res.FailedPaths[0] != "ghost.jpg" {
		t.Fatalf("目录+失败路径统计异常: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "keep", "c.jpg")); err != nil {
		t.Error("未选中的文件应仍在原位")
	}
	for _, rel := range []string{"dir/a.jpg", "dir/b.jpg"} {
		if _, err := db.GetByPath(rel); err == nil {
			t.Errorf("%s 应从 DB 移除", rel)
		}
	}
}

func TestDuplicateDefaultKeepSetting(t *testing.T) {
	_, r, _ := setupDupTest(t)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/settings", nil))
	var s struct {
		DuplicateDefaultKeep string `json:"duplicate_default_keep"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &s)
	if s.DuplicateDefaultKeep != "original" {
		t.Fatalf("默认策略 = %s, want original", s.DuplicateDefaultKeep)
	}
	w = postJSON(r, "/api/settings", map[string]interface{}{"duplicate_default_keep": "other"})
	if w.Code != 200 {
		t.Fatalf("设置 HTTP %d: %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &s)
	if s.DuplicateDefaultKeep != "other" {
		t.Fatalf("写入后 = %s, want other", s.DuplicateDefaultKeep)
	}
	w = postJSON(r, "/api/settings", map[string]interface{}{"duplicate_default_keep": "bogus"})
	if w.Code != 400 {
		t.Fatalf("非法值应返回 400, got %d", w.Code)
	}
}

// 扫描结果只应包含与「原选中项」有关的重复组：
// 同大小候选里两个都未被选中的文件彼此重复，与本次任务无关，不能出现在处理页。
func TestDuplicateScanExcludesUnrelatedGroups(t *testing.T) {
	_, r, root := setupDupTest(t)
	pad := func(s string) string { return s + strings.Repeat("x", 40-len(s)) }
	addDupFile(t, root, "sel/unique.jpg", pad("UNIQUE-AAA"))
	addDupFile(t, root, "elsewhere/p1.jpg", pad("UNRELATED-BBB"))
	addDupFile(t, root, "elsewhere/p2.jpg", pad("UNRELATED-BBB"))
	addDupFile(t, root, "sel/hit.jpg", pad("MATCH-CCC"))
	addDupFile(t, root, "elsewhere/hit.jpg", pad("MATCH-CCC"))

	progress := waitDupStatus(t, r, startDupScan(t, r, []string{"sel"}))
	if progress.Status != "done" {
		t.Fatalf("status = %s, want done", progress.Status)
	}
	if len(progress.Groups) != 1 {
		t.Fatalf("重复组数 = %d, want 1; groups=%+v", len(progress.Groups), progress.Groups)
	}
	for _, it := range progress.Groups[0].Items {
		if !strings.Contains(it.Path, "hit.jpg") {
			t.Errorf("出现了无关路径 %s", it.Path)
		}
	}
	// tasks 列表的 group_count 与进度结果保持一致
	tw := httptest.NewRecorder()
	r.ServeHTTP(tw, httptest.NewRequest("GET", "/api/duplicates/tasks", nil))
	var list struct {
		Tasks []struct {
			GroupCount int `json:"group_count"`
		} `json:"tasks"`
	}
	_ = json.Unmarshal(tw.Body.Bytes(), &list)
	if len(list.Tasks) != 1 || list.Tasks[0].GroupCount != 1 {
		t.Fatalf("任务列表组数异常: %+v", list.Tasks)
	}
}

func TestVisibleGroupsKeepsSelectedOnlyAndMixedGroups(t *testing.T) {
	got := visibleGroups([]dupGroup{
		{Hash: "other", Items: []dupItem{
			{Path: "a/x.jpg"}, {Path: "b/y.jpg"},
		}},
		{Hash: "mixed", Items: []dupItem{
			{Path: "sel/m.jpg", Selected: true}, {Path: "b/m.jpg"},
		}},
		{Hash: "selected-only", Items: []dupItem{
			{Path: "sel/s1.jpg", Selected: true}, {Path: "sel/s2.jpg", Selected: true},
		}},
		{Hash: "single", Items: []dupItem{{Path: "sel/z.jpg", Selected: true}}},
	})
	if len(got) != 2 || got[0].Hash != "mixed" || got[1].Hash != "selected-only" {
		t.Fatalf("可见组异常: %+v", got)
	}
	if !got[0].HasOther || got[1].HasOther {
		t.Fatalf("has_other 判定异常: %+v", got)
	}
}
