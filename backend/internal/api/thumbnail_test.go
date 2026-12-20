package api

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

func TestThumbnailReturnsRequestedSize(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldC := config.C
	defer func() { config.C = oldC }()
	config.C.PhotosRoot = t.TempDir()
	config.C.CacheDir = t.TempDir()
	config.C.ThumbSizes = []int{320, 1024}

	var source bytes.Buffer
	if err := jpeg.Encode(&source, image.NewRGBA(image.Rect(0, 0, 800, 600)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.C.PhotosRoot, "large.jpg"), source.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if err := db.Open(filepath.Join(t.TempDir(), "test.db")); err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()

	s := &Server{}
	r := gin.New()
	r.GET("/api/thumb", s.thumbnail)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/thumb?path=large.jpg&size=320", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	// 编辑保存后缩略图缓存文件指纹变化；必须让浏览器重新校验，否则格子与查看器
	// 会一直显示未旋转的旧位图（原图放大时才正确）。
	if got := w.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("Cache-Control=%q, want no-cache", got)
	}
	img, err := jpeg.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Size(); got.X != 320 || got.Y != 240 {
		t.Fatalf("请求 320 档却返回 %dx%d", got.X, got.Y)
	}
}
