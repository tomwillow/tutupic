package db

import (
	"testing"
)

func TestDupTaskInsertListAndCheckpoint(t *testing.T) {
	openTestDB(t)

	t1 := &DupTask{
		ID:          "100",
		Sources:     []string{"sel"},
		SourceFiles: []string{"sel/a.jpg", "sel/b.jpg"},
		Ordered:     []string{"sel/a.jpg", "sel/b.jpg", "other/c.jpg"},
		Total:       2,
		Status:      "queued",
		CreatedAt:   1000,
		Groups:      []DupTaskGroup{},
	}
	t2 := &DupTask{
		ID:        "200",
		Sources:   []string{"other"},
		Ordered:   []string{"other/d.jpg"},
		Total:     1,
		Status:    "queued",
		CreatedAt: 2000,
		Groups:    []DupTaskGroup{},
	}
	if err := InsertDupTask(t1); err != nil {
		t.Fatalf("InsertDupTask t1: %v", err)
	}
	if err := InsertDupTask(t2); err != nil {
		t.Fatalf("InsertDupTask t2: %v", err)
	}

	// 列表按创建时间倒序（最新在前），待执行按正序（FIFO）
	list, err := ListDupTasks()
	if err != nil || len(list) != 2 || list[0].ID != "200" || list[1].ID != "100" {
		t.Fatalf("ListDupTasks = %+v err=%v, want 200,100", list, err)
	}
	pending, err := PendingDupTasks()
	if err != nil || len(pending) != 2 || pending[0].ID != "100" {
		t.Fatalf("PendingDupTasks = %+v err=%v, want FIFO 100", pending, err)
	}

	got, err := GetDupTask("100")
	if err != nil || got.Total != 2 || len(got.Ordered) != 3 || len(got.SourceFiles) != 2 || got.Sources[0] != "sel" {
		t.Fatalf("GetDupTask = %+v err=%v", got, err)
	}

	got.Cursor = 2
	got.Processed = 2
	got.Skipped = 1
	got.ElapsedMS = 3456
	got.Status = "running"
	got.Groups = []DupTaskGroup{{
		Hash: "h1",
		Items: []DupTaskItem{
			{Path: "sel/a.jpg", Size: 10, ThumbURL: "/api/thumb?path=sel/a.jpg", Selected: true, Mtime: 123},
			{Path: "other/c.jpg", Size: 10, ThumbURL: "/api/thumb?path=other/c.jpg", Selected: false, Mtime: 456},
		},
	}}
	if err := SaveDupTaskCheckpoint(got); err != nil {
		t.Fatalf("SaveDupTaskCheckpoint: %v", err)
	}
	got2, err := GetDupTask("100")
	if err != nil || got2.Cursor != 2 || got2.Processed != 2 || got2.Skipped != 1 ||
		got2.ElapsedMS != 3456 || got2.Status != "running" ||
		len(got2.Groups) != 1 || len(got2.Groups[0].Items) != 2 ||
		got2.Groups[0].Items[1].Path != "other/c.jpg" || got2.Groups[0].Items[0].Mtime != 123 {
		t.Fatalf("检查点往返失败: %+v err=%v", got2, err)
	}

	if err := SetDupTaskStatus("100", "done", 9999, ""); err != nil {
		t.Fatalf("SetDupTaskStatus: %v", err)
	}
	pending, _ = PendingDupTasks()
	if len(pending) != 1 || pending[0].ID != "200" {
		t.Fatalf("已完成的任务不应留在 pending: %+v", pending)
	}

	if err := DeleteDupTask("100"); err != nil {
		t.Fatalf("DeleteDupTask: %v", err)
	}
	if _, err := GetDupTask("100"); err == nil {
		t.Fatal("删除后不应再查到任务")
	}
	list, _ = ListDupTasks()
	if len(list) != 1 || list[0].ID != "200" {
		t.Fatalf("删除后列表异常: %+v", list)
	}
}
