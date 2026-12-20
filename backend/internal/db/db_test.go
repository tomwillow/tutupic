package db

import (
	"fmt"
	"path/filepath"
	"testing"
)

// openTestDB 每个测试用独立临时库，避免互相污染。
func openTestDB(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.db")
	if err := Open(p); err != nil {
		t.Fatalf("Open: %v", err)
	}
}

func TestEnqueueDedup(t *testing.T) {
	openTestDB(t)
	_ = Enqueue("thumb", "a.jpg", 1)
	_ = Enqueue("thumb", "a.jpg", 1) // 重复
	var n int
	_ = DB.QueryRow(`SELECT COUNT(*) FROM tasks WHERE target='a.jpg' AND status='pending'`).Scan(&n)
	if n != 1 {
		t.Fatalf("重复入队未去重: got %d, want 1", n)
	}
}

func TestNextTaskPriority(t *testing.T) {
	openTestDB(t)
	_ = Enqueue("thumb", "low.jpg", 1)
	_ = Enqueue("thumb", "high.jpg", 10)
	task, err := ClaimTask()
	if err != nil {
		t.Fatalf("ClaimTask: %v", err)
	}
	if task.Target != "high.jpg" {
		t.Fatalf("高优先级应先出队: got %s, want high.jpg", task.Target)
	}
}

func TestPromoteTasksMakesVisibleFirst(t *testing.T) {
	openTestDB(t)
	// 模拟队列：一批旧任务 priority=1，当前可见的 3 张也是 1
	for _, p := range []string{"old1.jpg", "old2.jpg", "old3.jpg", "vis1.jpg", "vis2.jpg", "vis3.jpg"} {
		_ = Enqueue("thumb", p, 1)
	}
	visible := []string{"vis1.jpg", "vis2.jpg", "vis3.jpg"}
	n, err := PromoteTasks(visible, 100)
	if err != nil {
		t.Fatalf("PromoteTasks: %v", err)
	}
	if n != 3 {
		t.Fatalf("提升数量: got %d, want 3", n)
	}
	// 接下来 3 次出队应正好是可见批次（顺序按 id ASC）
	for _, want := range visible {
		task, err := ClaimTask()
		if err != nil {
			t.Fatalf("ClaimTask: %v", err)
		}
		if task.Target != want {
			t.Fatalf("可见批次应优先出队: got %s, want %s", task.Target, want)
		}
		_ = FinishRunningTask(task.ID, false, "")
	}
}

func TestPromoteTasksIdempotent(t *testing.T) {
	openTestDB(t)
	_ = Enqueue("thumb", "x.jpg", 1)
	n1, _ := PromoteTasks([]string{"x.jpg"}, 100)
	n2, _ := PromoteTasks([]string{"x.jpg"}, 100) // 再提一次（已是 100，priority< 条件不满足）
	if n1 != 1 {
		t.Fatalf("首次提升: got %d, want 1", n1)
	}
	if n2 != 0 {
		t.Fatalf("重复提升应幂等返回0: got %d, want 0", n2)
	}
	var p int
	_ = DB.QueryRow(`SELECT priority FROM tasks WHERE target='x.jpg'`).Scan(&p)
	if p != 100 {
		t.Fatalf("优先级应为100: got %d", p)
	}
}

func TestPromoteTasksSkipsRunning(t *testing.T) {
	openTestDB(t)
	_ = Enqueue("thumb", "busy.jpg", 1)
	task, _ := ClaimTask() // 置为 running
	if task == nil {
		t.Fatal("ClaimTask 失败")
	}
	n, _ := PromoteTasks([]string{"busy.jpg"}, 100)
	if n != 0 {
		t.Fatalf("running 任务不应被提升: got %d, want 0", n)
	}
	var p int
	_ = DB.QueryRow(`SELECT priority FROM tasks WHERE target='busy.jpg'`).Scan(&p)
	if p != 1 {
		t.Fatalf("running 任务优先级不应变: got %d, want 1", p)
	}
}

func TestPromoteTasksBatching(t *testing.T) {
	openTestDB(t)
	// 造 450 个任务（跨 400 分批边界），验证分批 UPDATE 不丢
	paths := make([]string, 450)
	for i := range paths {
		paths[i] = fmt.Sprintf("batch%03d.jpg", i)
		_ = Enqueue("thumb", paths[i], 1)
	}
	n, err := PromoteTasks(paths, 100)
	if err != nil {
		t.Fatalf("PromoteTasks batching: %v", err)
	}
	if n != 450 {
		t.Fatalf("分批提升数量: got %d, want 450", n)
	}
}

func TestSettingGetSet(t *testing.T) {
	openTestDB(t)
	// 不存在时返回默认值
	if got := GetSetting("auto_exit_select_mode", "1"); got != "1" {
		t.Fatalf("缺省应返回默认值: got %s", got)
	}
	// 写入后读回
	if err := SetSetting("auto_exit_select_mode", "0"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if got := GetSetting("auto_exit_select_mode", "1"); got != "0" {
		t.Fatalf("写入后读回: got %s, want 0", got)
	}
	// 再写一次走 upsert，不新增行
	if err := SetSetting("auto_exit_select_mode", "1"); err != nil {
		t.Fatalf("SetSetting upsert: %v", err)
	}
	if got := GetSetting("auto_exit_select_mode", "0"); got != "1" {
		t.Fatalf("upsert 后读回: got %s, want 1", got)
	}
	var n int
	_ = DB.QueryRow(`SELECT COUNT(*) FROM settings WHERE key='auto_exit_select_mode'`).Scan(&n)
	if n != 1 {
		t.Fatalf("upsert 不应新增行: got %d", n)
	}
}
