package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
)

// 空子目录的 files 接口必须返回 [] 而非 null。
// nil slice 序列化为 null，前端 FileView 的 total computed 读 dirs.length 会崩，
// 导致点击面包屑后整个响应式更新中止、看起来「点了没反应」。
func TestFilesEmptyDirsReturnsEmptyArray(t *testing.T) {
	gin.SetMode(gin.TestMode)

	root := t.TempDir()
	// 造一个「没有子目录、只有一个文件」的目录（复现 2025 猫手机 的结构）
	sub := filepath.Join(root, "photos")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.jpg"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	old := config.C.PhotosRoot
	config.C.PhotosRoot = root
	defer func() { config.C.PhotosRoot = old }()

	s := &Server{}
	r := gin.New()
	r.GET("/api/files", s.files)

	// 请求根（含 photos 一个子目录）——dirs 非空
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest("GET", "/api/files?path=", nil))
	var d1 struct {
		Dirs  []json.RawMessage `json:"dirs"`
		Files []json.RawMessage `json:"files"`
	}
	if err := json.Unmarshal(w1.Body.Bytes(), &d1); err != nil {
		t.Fatalf("根返回解码失败: %v, body=%s", err, w1.Body.String())
	}
	if d1.Dirs == nil {
		t.Error("根 dirs=undefined/null，期望空数组")
	}

	// 请求 photos（只有文件、无子目录）——dirs 必须是 [] 而非 null
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest("GET", "/api/files?path=photos", nil))
	body := w2.Body.String()
	var d2 struct {
		Dirs  []json.RawMessage `json:"dirs"`
		Files []json.RawMessage `json:"files"`
	}
	if err := json.Unmarshal([]byte(body), &d2); err != nil {
		t.Fatalf("photos 返回解码失败: %v, body=%s", err, body)
	}
	if d2.Dirs == nil {
		t.Errorf("无子目录时 dirs=null，期望 []。body=%s", body)
	}
	if len(d2.Dirs) != 0 {
		t.Errorf("dirs 应为空，实际 %d 项", len(d2.Dirs))
	}
	if d2.Files == nil || len(d2.Files) != 1 {
		t.Errorf("files 应有 1 项，实际 body=%s", body)
	}
}
