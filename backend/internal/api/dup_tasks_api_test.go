package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tutupic/internal/db"
)

func httptestGet(r *gin.Engine, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func getDupProgress(t *testing.T, r *gin.Engine, scanID string) dupProgress {
	t.Helper()
	w := httptestGet(r, "/api/duplicates/progress?scan_id="+scanID)
	if w.Code != 200 {
		t.Fatalf("progress HTTP %d: %s", w.Code, w.Body.String())
	}
	var p dupProgress
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

type dupTaskListResp struct {
	Tasks []struct {
		ScanID     string   `json:"scan_id"`
		Status     string   `json:"status"`
		Total      int      `json:"total"`
		Processed  int      `json:"processed"`
		Percent    float64  `json:"percent"`
		GroupCount int      `json:"group_count"`
		Sources    []string `json:"sources"`
		Error      string   `json:"error"`
	} `json:"tasks"`
}

func getDupTasks(t *testing.T, r *gin.Engine) dupTaskListResp {
	t.Helper()
	w := httptestGet(r, "/api/duplicates/tasks")
	if w.Code != 200 {
		t.Fatalf("tasks HTTP %d: %s", w.Code, w.Body.String())
	}
	var out dupTaskListResp
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func startDupScan(t *testing.T, r *gin.Engine, paths []string) string {
	t.Helper()
	w := postJSON(r, "/api/duplicates/scan", map[string]interface{}{"paths": paths})
	if w.Code != 200 {
		t.Fatalf("scan HTTP %d: %s", w.Code, w.Body.String())
	}
	var started struct{ ScanID string `json:"scan_id"` }
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	if started.ScanID == "" {
		t.Fatal("scan_id 为空")
	}
	return started.ScanID
}

func waitDupStatus(t *testing.T, r *gin.Engine, scanID string) dupProgress {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var p dupProgress
		p = getDupProgress(t, r, scanID)
		if p.Status == "done" || p.Status == "cancelled" {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("扫描 %s 超时未完成", scanID)
	return dupProgress{}
}

func TestDuplicateScanSerialQueue(t *testing.T) {
	s, r, root := setupDupTest(t)
	addDupFile(t, root, "a/1.jpg", "AAA")
	addDupFile(t, root, "a/2.jpg", "AAA")
	addDupFile(t, root, "b/3.jpg", "BBBB")

	entered := make(chan struct{})
	release := make(chan struct{})
	var bVisits int32
	s.Duplicates.OnFile = func(rel string) {
		if rel == "a/1.jpg" {
			select {
			case <-entered:
			default:
				close(entered)
			}
			<-release
		}
		if rel == "b/3.jpg" {
			atomic.AddInt32(&bVisits, 1)
		}
	}
	id1 := startDupScan(t, r, []string{"a"})
	<-entered

	// 第一个扫描运行中，第二个扫描应入队（200 queued）而不是被拒绝
	id2 := startDupScan(t, r, []string{"b"})
	p2 := getDupProgress(t, r, id2)
	if p2.Status != "queued" {
		t.Fatalf("第二个任务状态 = %s, want queued", p2.Status)
	}
	if atomic.LoadInt32(&bVisits) != 0 {
		t.Fatal("后台扫描不应并行执行")
	}
	close(release)

	p1 := waitDupStatus(t, r, id1)
	p2 = waitDupStatus(t, r, id2)
	if p1.Status != "done" || p2.Status != "done" {
		t.Fatalf("串行结果异常: p1=%s p2=%s", p1.Status, p2.Status)
	}
	if atomic.LoadInt32(&bVisits) != 1 {
		t.Fatalf("第二个任务应实际执行: visits=%d", bVisits)
	}
	tasks := getDupTasks(t, r).Tasks
	if len(tasks) != 2 || tasks[0].ScanID != id2 || tasks[1].ScanID != id1 {
		t.Fatalf("任务列表应含两条（最新在前）: %+v", tasks)
	}
}

func TestDuplicateCancelQueuedTask(t *testing.T) {
	s, r, root := setupDupTest(t)
	addDupFile(t, root, "a/1.jpg", "AAA")
	addDupFile(t, root, "b/2.jpg", "BBBB")

	entered := make(chan struct{})
	release := make(chan struct{})
	var bVisits int32
	s.Duplicates.OnFile = func(rel string) {
		if rel == "a/1.jpg" {
			select {
			case <-entered:
			default:
				close(entered)
			}
			<-release
		}
		if rel == "b/2.jpg" {
			atomic.AddInt32(&bVisits, 1)
		}
	}
	id1 := startDupScan(t, r, []string{"a"})
	<-entered
	id2 := startDupScan(t, r, []string{"b"})

	w := postJSON(r, "/api/duplicates/cancel", map[string]string{"scan_id": id2})
	if w.Code != 200 {
		t.Fatalf("cancel queued HTTP %d: %s", w.Code, w.Body.String())
	}
	close(release)
	_ = waitDupStatus(t, r, id1)
	p2 := waitDupStatus(t, r, id2)
	if p2.Status != "cancelled" {
		t.Fatalf("排队任务中止状态 = %s, want cancelled", p2.Status)
	}
	if atomic.LoadInt32(&bVisits) != 0 {
		t.Fatal("已取消的排队任务不应执行")
	}
}

func TestDuplicateTaskListAndFinish(t *testing.T) {
	_, r, root := setupDupTest(t)
	addDupFile(t, root, "sel/a.jpg", "DUP")
	addDupFile(t, root, "other/b.jpg", "DUP")

	id := startDupScan(t, r, []string{"sel"})
	p := waitDupStatus(t, r, id)
	if p.Status != "done" || len(p.Groups) != 1 {
		t.Fatalf("扫描结果异常: %+v", p)
	}
	tasks := getDupTasks(t, r).Tasks
	if len(tasks) != 1 {
		t.Fatalf("任务数 = %d, want 1", len(tasks))
	}
	task := tasks[0]
	if task.ScanID != id || task.Status != "done" || task.GroupCount != 1 || len(task.Sources) != 1 || task.Sources[0] != "sel" {
		t.Fatalf("任务记录异常: %+v", task)
	}
	// 用户完成后续处理流程 → 移除任务记录
	w := postJSON(r, "/api/duplicates/finish", map[string]string{"scan_id": id})
	if w.Code != 200 {
		t.Fatalf("finish HTTP %d: %s", w.Code, w.Body.String())
	}
	if left := getDupTasks(t, r).Tasks; len(left) != 0 {
		t.Fatalf("完成处理后任务应移除: %+v", left)
	}
}

func TestDuplicateResumeAfterRestart(t *testing.T) {
	s1, r1, root := setupDupTest(t)
	addDupFile(t, root, "sel/a.jpg", "DUP")
	addDupFile(t, root, "sel/b.jpg", "DUP")
	addDupFile(t, root, "other/c.jpg", "DUP")
	addDupFile(t, root, "other/d.jpg", "UNIQUE")

	// 跑一遍完整扫描作参照
	ref := waitDupStatus(t, r1, startDupScan(t, r1, []string{"sel"}))
	if len(ref.Groups) != 1 || len(ref.Groups[0].Items) != 3 {
		t.Fatalf("参照结果异常: %+v", ref.Groups)
	}
	// 清掉参照任务，模拟重启前一条 running 任务停在检查点
	for _, tk := range getDupTasks(t, r1).Tasks {
		if err := db.DeleteDupTask(tk.ScanID); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := db.PendingDupTasks()
	if err != nil || len(pending) != 0 {
		t.Fatalf("清理 pending 失败: %+v err=%v", pending, err)
	}

	stopped := make(chan struct{})
	release := make(chan struct{})
	s1.Duplicates.OnFile = func(rel string) {
		if rel == "other/c.jpg" {
			s1.Duplicates.StopAsync()
			close(stopped)
			<-release // 让 worker 停在此处，确保不会继续处理 other/c.jpg
		}
	}
	interruptedID := startDupScan(t, r1, []string{"sel"})
	<-stopped
	// 触发 worker 落检查点并退出
	close(release)
	s1.Duplicates.Stop()
	mid, err := db.GetDupTask(interruptedID)
	if err != nil || mid.Cursor <= 0 || mid.Cursor >= len(mid.Ordered) || mid.Status != "running" {
		t.Fatalf("中断检查点异常: %+v err=%v", mid, err)
	}
	// 进程重启：同一 DB 上新建 Manager 并 Start，应自动续跑
	s2 := &Server{Duplicates: NewDuplicateManager()}
	s2.Duplicates.Start()
	defer s2.Duplicates.Stop()
	r2 := s2.Router()

	got := waitDupStatus(t, r2, interruptedID)
	if got.Status != "done" {
		t.Fatalf("重启续跑状态 = %s, want done", got.Status)
	}
	if len(got.Groups) != 1 || len(got.Groups[0].Items) != len(ref.Groups[0].Items) {
		t.Fatalf("续跑结果与完整扫描不一致: got=%+v ref=%+v", got.Groups, ref.Groups)
	}
	gotPaths := map[string]bool{}
	for _, it := range got.Groups[0].Items {
		gotPaths[it.Path] = true
	}
	for _, it := range ref.Groups[0].Items {
		if !gotPaths[it.Path] {
			t.Errorf("续跑漏掉路径 %s", it.Path)
		}
	}
	final, err := db.GetDupTask(interruptedID)
	if err != nil || final.Cursor != len(final.Ordered) {
		t.Fatalf("续跑后游标未到末尾: %+v err=%v", final, err)
	}
	// 已结束的参照任务不应被重新运行
	if _, err := os.Stat(filepath.Join(root, "sel", "a.jpg")); err != nil {
		t.Fatal(err)
	}
}
