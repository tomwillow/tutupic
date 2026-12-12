package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

// setupRenameEnv 造临时照片根 + 临时 DB，返回已注册 rename 路由的 *gin.Engine。
func setupRenameEnv(t *testing.T) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	oldRoot, oldDB := config.C.PhotosRoot, db.DB
	config.C.PhotosRoot = root
	if err := db.Open(filepath.Join(t.TempDir(), "test.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		config.C.PhotosRoot = oldRoot
		db.DB = oldDB
	})

	s := &Server{} // Scanner 为 nil：测试环境无 inotify，抑制逻辑应跳过
	r := gin.New()
	r.POST("/api/rename", s.renameAsset)
	return r, root
}

func doRename(t *testing.T, r *gin.Engine, path, name string) (int, map[string]interface{}) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"path": path, "name": name})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/api/rename", bytes.NewReader(body)))
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestValidateRenameName(t *testing.T) {
	cases := []struct {
		raw, wantName, wantErr string
	}{
		{"photo.jpg", "photo.jpg", ""},
		{"  spaced .jpg  ", "spaced .jpg", ""}, // 首尾空格/点 trim（Q15）
		{"..hidden", "hidden", ""},
		{"", "", "名称不能为空"},
		{"  ..  ", "", "名称不能为空"},
		{"a/b.jpg", "", "名称含有非法字符：< > : \" / \\ | ? *"},
		{"a\\b.jpg", "", "名称含有非法字符：< > : \" / \\ | ? *"},
		{"x?.jpg", "", "名称含有非法字符：< > : \" / \\ | ? *"},
		{"CON.txt", "", "名称是系统保留名，请换一个"},
		{"com1.jpg", "", "名称是系统保留名，请换一个"},
		{"LPT9", "", "名称是系统保留名，请换一个"},
		{"CONFERENCE.txt", "CONFERENCE.txt", ""}, // 非保留名不误伤
	}
	for _, c := range cases {
		got, err := validateRenameName(c.raw)
		if got != c.wantName || err != c.wantErr {
			t.Errorf("validateRenameName(%q) = (%q, %q)，期望 (%q, %q)", c.raw, got, err, c.wantName, c.wantErr)
		}
	}
}

func TestRenameFileUpdatesDiskAndDB(t *testing.T) {
	r, root := setupRenameEnv(t)
	if err := os.WriteFile(filepath.Join(root, "old.jpg"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertAsset(&db.Asset{Path: "old.jpg", MediaType: "image"}); err != nil {
		t.Fatal(err)
	}

	code, out := doRename(t, r, "old.jpg", "new.jpg")
	if code != 200 {
		t.Fatalf("重命名失败: code=%d out=%v", code, out)
	}
	if _, err := os.Stat(filepath.Join(root, "new.jpg")); err != nil {
		t.Error("新文件未落盘")
	}
	if _, err := os.Stat(filepath.Join(root, "old.jpg")); !os.IsNotExist(err) {
		t.Error("旧文件仍存在")
	}
	if a, err := db.GetByPath("new.jpg"); err != nil || a.Path != "new.jpg" {
		t.Errorf("DB 新路径未更新: a=%v err=%v", a, err)
	}
	if _, err := db.GetByPath("old.jpg"); err == nil {
		t.Error("DB 旧路径未移除")
	}
}

func TestRenameNoChange(t *testing.T) {
	r, root := setupRenameEnv(t)
	if err := os.WriteFile(filepath.Join(root, "a.jpg"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	code, out := doRename(t, r, "a.jpg", "a.jpg")
	if code != 200 || out["unchanged"] != true {
		t.Errorf("同名未变化应返回 unchanged=true: code=%d out=%v", code, out)
	}
}

func TestRenameConflict(t *testing.T) {
	r, root := setupRenameEnv(t)
	for _, n := range []string{"a.jpg", "b.jpg", "C.JPG"} {
		if err := os.WriteFile(filepath.Join(root, n), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	// 精确重名
	if code, out := doRename(t, r, "a.jpg", "b.jpg"); code != 409 {
		t.Errorf("精确重名应 409: code=%d out=%v", code, out)
	}
	// 大小写冲突（NTFS 大小写不敏感）
	if code, out := doRename(t, r, "a.jpg", "c.jpg"); code != 409 {
		t.Errorf("大小写冲突应 409: code=%d out=%v", code, out)
	}
	// 源文件仍应存在
	if _, err := os.Stat(filepath.Join(root, "a.jpg")); err != nil {
		t.Error("冲突失败后源被误改")
	}
}

func TestRenameDirUpdatesSubtreeDB(t *testing.T) {
	r, root := setupRenameEnv(t)
	sub := filepath.Join(root, "album")
	if err := os.MkdirAll(filepath.Join(sub, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "one.jpg"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "nested", "two.jpg"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"album/one.jpg", "album/nested/two.jpg"} {
		if err := db.UpsertAsset(&db.Asset{Path: p, MediaType: "image"}); err != nil {
			t.Fatal(err)
		}
	}

	code, out := doRename(t, r, "album", "newalbum")
	if code != 200 {
		t.Fatalf("目录重命名失败: code=%d out=%v", code, out)
	}
	if _, err := db.GetByPath("newalbum/nested/two.jpg"); err != nil {
		t.Errorf("子树深层路径未更新: err=%v", err)
	}
	if _, err := db.GetByPath("newalbum/one.jpg"); err != nil {
		t.Errorf("子树浅层路径未更新: err=%v", err)
	}
	for _, old := range []string{"album/one.jpg", "album/nested/two.jpg"} {
		if _, err := db.GetByPath(old); err == nil {
			t.Errorf("旧路径仍在 DB: %s", old)
		}
	}
}
