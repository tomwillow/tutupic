package scanner

import (
	"os"
	"path/filepath"
	"testing"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

// setupReconcileEnv 把全局 PhotosRoot / MediaExts / DB 指向临时目录，
// 返回 PhotosRoot 绝对路径。每个测试独立，互不污染。
func setupReconcileEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	oldRoot, oldExts := config.C.PhotosRoot, config.C.MediaExts
	config.C.PhotosRoot = root
	config.C.MediaExts = []string{".jpg", ".jpeg", ".png"}
	t.Cleanup(func() {
		config.C.PhotosRoot, config.C.MediaExts = oldRoot, oldExts
	})
	if err := db.Open(filepath.Join(t.TempDir(), "test.db")); err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	return root
}

// 复现用户 bug：目录被重命名后，磁盘上是新路径，DB 里只有旧路径记录，
// 导致照片视图按新路径 LIKE 查不到（显示"这个分类下还没有照片"）。
// ReconcileCategory 必须：① 把磁盘新路径补进 DB；② 清理该前缀下磁盘已不存在的旧记录。
func TestReconcileCategoryRecoversRenamedDir(t *testing.T) {
	root := setupReconcileEnv(t)

	// 磁盘真相：新目录 "2025 猫手机"（2 张图）
	newDir := filepath.Join(root, "未整理", "2025 猫手机")
	if err := os.MkdirAll(newDir, 0755); err != nil {
		t.Fatal(err)
	}
	makeImage(t, filepath.Join(newDir, "a.jpg"), 64, 48, true)
	makeImage(t, filepath.Join(newDir, "b.jpg"), 64, 48, true)

	// DB 现状：只有旧路径 "2025-2026 猫手机"（改名前的残留），新路径完全没有
	stubAsset := &db.Asset{Path: "未整理/2025-2026 猫手机/a.jpg", MediaType: "image", IndexedAt: 1}
	if err := db.UpsertAsset(stubAsset); err != nil {
		t.Fatal(err)
	}

	// 前置条件：修复前按新路径查 = 0（这正是 bug 的现象）
	before, _ := db.Timeline("未整理/2025 猫手机", 100, 0)
	if len(before) != 0 {
		t.Fatalf("前置条件失败：修复前新路径不应有记录, got %d", len(before))
	}

	// 执行按需重扫。注意：改名后新路径与旧路径是「兄弟目录」，必须重扫父目录
	// "未整理" 才能既补上新路径、又清掉旧路径孤儿（只扫子目录碰不到兄弟）。
	added, removed, err := ReconcileCategory("未整理")
	if err != nil {
		t.Fatalf("ReconcileCategory: %v", err)
	}
	if added != 2 {
		t.Errorf("added = %d, want 2 (磁盘上 2 张新图)", added)
	}
	if removed != 1 {
		t.Errorf("removed = %d, want 1 (旧路径孤儿记录)", removed)
	}

	// 修复后：按新路径能查到 2 张，旧路径 0 张
	after, _ := db.Timeline("未整理/2025 猫手机", 100, 0)
	if len(after) != 2 {
		t.Errorf("修复后新路径应有 2 张, got %d", len(after))
	}
	stale, _ := db.Timeline("未整理/2025-2026 猫手机", 100, 0)
	if len(stale) != 0 {
		t.Errorf("旧路径孤儿应被清理, got %d", len(stale))
	}
}

// 重扫必须是幂等的：连续执行两次，第二次不应重复新增或误删有效记录。
func TestReconcileCategoryIdempotent(t *testing.T) {
	root := setupReconcileEnv(t)
	dir := filepath.Join(root, "旅行")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	makeImage(t, filepath.Join(dir, "x.jpg"), 32, 32, true)

	a1, r1, err := ReconcileCategory("旅行")
	if err != nil {
		t.Fatal(err)
	}
	if a1 != 1 || r1 != 0 {
		t.Errorf("首次: added=%d removed=%d, want 1/0", a1, r1)
	}
	a2, r2, err := ReconcileCategory("旅行")
	if err != nil {
		t.Fatal(err)
	}
	// 幂等 = 第二次无需任何变更（记录已在库中，不重复新增也不误删）
	if a2 != 0 || r2 != 0 {
		t.Errorf("重复: added=%d removed=%d, want 0/0 (幂等)", a2, r2)
	}
	items, _ := db.Timeline("旅行", 100, 0)
	if len(items) != 1 {
		t.Errorf("幂等后应恰好 1 张, got %d", len(items))
	}
}

// 空目录重扫：不新增、只清理该前缀下全部孤儿。
func TestReconcileCategoryEmptyDirCleansOrphans(t *testing.T) {
	setupReconcileEnv(t)
	// DB 有 2 条记录指向不存在的目录
	for _, p := range []string{"空目录/one.jpg", "空目录/sub/two.jpg"} {
		if err := db.UpsertAsset(&db.Asset{Path: p, MediaType: "image", IndexedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	added, removed, err := ReconcileCategory("空目录")
	if err != nil {
		t.Fatal(err)
	}
	if added != 0 || removed != 2 {
		t.Errorf("added=%d removed=%d, want 0/2", added, removed)
	}
}

// 回收站位于照片根下的隐藏目录 (.tutupic_trash)，重扫时必须跳过，
// 否则 13G 已删除文件会被重新索引回媒体库。
func TestReconcileCategorySkipsHiddenTrash(t *testing.T) {
	root := setupReconcileEnv(t)
	for _, dir := range []string{"照片", ".tutupic_trash/2026.12.30"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	makeImage(t, filepath.Join(root, "照片", "a.jpg"), 32, 32, true)
	makeImage(t, filepath.Join(root, ".tutupic_trash", "2026.12.30", "deleted.jpg"), 32, 32, true)

	added, _, err := ReconcileCategory("")
	if err != nil {
		t.Fatalf("ReconcileCategory: %v", err)
	}
	if added != 1 {
		t.Fatalf("added=%d, want 1（只索引正常照片）", added)
	}
	all, err := db.Timeline("", 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range all {
		if db.IsExcludedPath(a.Path) {
			t.Errorf("回收站文件不应入库: %s", a.Path)
		}
	}
}

// planReconcile 是纯逻辑：给定磁盘相对路径集合与 DB 该前缀下路径集合，
// 算出需要新增与需要删除的路径。重点验证前缀边界（不能误伤兄弟目录）。
func TestPlanReconcilePrefixBoundary(t *testing.T) {
	disk := []string{
		"2025 猫手机/a.jpg",
		"2025 猫手机/sub/b.jpg",
	}
	inDB := []string{
		"2025 猫手机/sub/b.jpg", // 仍存在 → 保留
		"2025 猫手机/old.jpg",   // 已不存在 → 删除
		"2025-2026 猫手机/x.jpg", // 兄弟目录 → 不能碰
		"其他/目录/y.jpg",        // 无关 → 不能碰
	}
	toAdd, toRemove := planReconcile("2025 猫手机", disk, inDB)
	if len(toAdd) != 1 || toAdd[0] != "2025 猫手机/a.jpg" {
		t.Errorf("toAdd = %v, want [2025 猫手机/a.jpg]", toAdd)
	}
	if len(toRemove) != 1 || toRemove[0] != "2025 猫手机/old.jpg" {
		t.Errorf("toRemove = %v, want [2025 猫手机/old.jpg]", toRemove)
	}
}
