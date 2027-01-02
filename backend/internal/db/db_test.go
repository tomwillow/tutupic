package db

import (
	"database/sql"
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

// hash 缓存必须随 UpsertAsset 落库并在冲突更新时同步，否则扫描器每次都会把缓存冲掉。
func TestUpsertAssetPersistsHashAndMtimeNS(t *testing.T) {
	openTestDB(t)
	a := &Asset{Path: "a.jpg", SHA256: "h1", MtimeNS: 1000, SizeBytes: 100}
	if err := UpsertAsset(a); err != nil {
		t.Fatalf("UpsertAsset: %v", err)
	}
	got, err := GetByPath("a.jpg")
	if err != nil || got.SHA256 != "h1" || got.MtimeNS != 1000 {
		t.Fatalf("首次入库: got sha=%s mtime_ns=%d err=%v, want h1/1000", got.SHA256, got.MtimeNS, err)
	}
	// 冲突更新时必须同步 sha256 与 mtime_ns
	a = &Asset{Path: "a.jpg", SHA256: "h2", MtimeNS: 2000, SizeBytes: 100}
	if err := UpsertAsset(a); err != nil {
		t.Fatalf("UpsertAsset update: %v", err)
	}
	got, err = GetByPath("a.jpg")
	if err != nil || got.SHA256 != "h2" || got.MtimeNS != 2000 {
		t.Fatalf("冲突更新: got sha=%s mtime_ns=%d err=%v, want h2/2000", got.SHA256, got.MtimeNS, err)
	}
}

// 旧库 assets 表没有 mtime_ns 列，Open 迁移必须补列且不破坏既有数据。
func TestMigrateAddsMtimeNSToLegacyDB(t *testing.T) {
	p := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite3", p)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE assets (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		path TEXT NOT NULL UNIQUE,
		sha256 TEXT NOT NULL DEFAULT '',
		taken_at INTEGER NOT NULL DEFAULT 0,
		mtime INTEGER NOT NULL DEFAULT 0,
		width INTEGER NOT NULL DEFAULT 0,
		height INTEGER NOT NULL DEFAULT 0,
		media_type TEXT NOT NULL DEFAULT '',
		size_bytes INTEGER NOT NULL DEFAULT 0,
		exif_json TEXT NOT NULL DEFAULT '{}',
		thumb_status INTEGER NOT NULL DEFAULT 0,
		indexed_at INTEGER NOT NULL DEFAULT 0
	)`)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = raw.Exec(`INSERT INTO assets(path) VALUES('old.jpg')`)
	raw.Close()

	if err := Open(p); err != nil {
		t.Fatalf("Open 旧库迁移失败: %v", err)
	}
	got, err := GetByPath("old.jpg")
	if err != nil || got.MtimeNS != 0 {
		t.Fatalf("旧行应可读且 mtime_ns=0: got %+v err=%v", got, err)
	}
	if err := UpsertAsset(&Asset{Path: "old.jpg", SHA256: "h", MtimeNS: 987654321, SizeBytes: 10}); err != nil {
		t.Fatalf("迁移后 UpsertAsset: %v", err)
	}
	got, _ = GetByPath("old.jpg")
	if got.SHA256 != "h" || got.MtimeNS != 987654321 {
		t.Fatalf("迁移后 hash/mtime_ns 写入失败: got %+v", got)
	}
}

func TestSetAssetHash(t *testing.T) {
	openTestDB(t)
	if err := UpsertAsset(&Asset{Path: "a.jpg", SizeBytes: 10}); err != nil {
		t.Fatalf("UpsertAsset: %v", err)
	}
	if err := SetAssetHash("a.jpg", "abc123", 424242); err != nil {
		t.Fatalf("SetAssetHash: %v", err)
	}
	got, err := GetByPath("a.jpg")
	if err != nil || got.SHA256 != "abc123" || got.MtimeNS != 424242 {
		t.Fatalf("SetAssetHash 结果: got %+v err=%v", got, err)
	}
}

// buildOrdered 对每个选中文件按 size_bytes 查候选，缺少索引会退化成 O(N×全表) 扫描，
// 大目录下导致 /api/duplicates/scan 阻塞数十秒。
func TestAssetsSizeIndex(t *testing.T) {
	openTestDB(t)
	rows, err := DB.Query(`PRAGMA index_list(assets)`)
	if err != nil {
		t.Fatalf("index_list: %v", err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var seq int
		var name string
		var unique, partial int
		var origin string
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("scan index_list: %v", err)
		}
		if name == "idx_assets_size" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("assets 缺少 idx_assets_size 索引：按 size_bytes 查询会全表扫描")
	}
	var col string
	if err := DB.QueryRow(`PRAGMA index_info(idx_assets_size)`).Scan(new(int), new(int), &col); err != nil {
		t.Fatalf("index_info: %v", err)
	}
	if col != "size_bytes" {
		t.Fatalf("idx_assets_size 应建在 size_bytes 上，实际为 %q", col)
	}
}

func TestIsExcludedPathCoversHiddenTrash(t *testing.T) {
	for _, p := range []string{
		".tutupic_trash",
		".tutupic_trash/2026.12.30/a.jpg",
		"sub/.gallery-trash/a.jpg",
		".gallery-cache/thumb.jpg",
	} {
		if !IsExcludedPath(p) {
			t.Errorf("%q 应被排除", p)
		}
	}
	for _, p := range []string{"2025/a.jpg", "兔子.Camera/b.jpg"} {
		if IsExcludedPath(p) {
			t.Errorf("%q 不应被排除", p)
		}
	}
}
