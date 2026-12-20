package api

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"tutupic/internal/config"
	"tutupic/internal/db"
	"tutupic/internal/thumb"
)

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestOriginalReturnsFullSizeDerivedJPEGForHEICAndCR2(t *testing.T) {
	for _, tc := range []struct {
		ext       string
		mediaType string
	}{
		{".heic", "image"},
		{".cr2", "cr2"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			oldC := config.C
			defer func() { config.C = oldC }()
			config.C.PhotosRoot = t.TempDir()
			config.C.CacheDir = t.TempDir()
			config.C.ThumbSizes = []int{320, 1024}

			rel := "photo" + tc.ext
			src := filepath.Join(config.C.PhotosRoot, rel)
			if err := os.WriteFile(src, []byte("fake source bytes"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := db.Open(filepath.Join(t.TempDir(), "test.db")); err != nil {
				t.Fatal(err)
			}
			defer db.DB.Close()

			a := &db.Asset{Path: rel, MediaType: tc.mediaType}
			if err := thumb.Refresh(a); err != nil {
				t.Fatal(err)
			}
			if err := db.UpsertAsset(a); err != nil {
				t.Fatal(err)
			}
			cachePath := thumb.FullSizeCacheAbsPath(a)
			if cachePath == "" {
				t.Fatal("FullSizeCacheAbsPath 返回空")
			}
			if err := os.MkdirAll(filepath.Dir(cachePath), 0755); err != nil {
				t.Fatal(err)
			}
			want := jpegBytes(t, 1600, 900)
			if err := os.WriteFile(cachePath, want, 0644); err != nil {
				t.Fatal(err)
			}

			s := &Server{}
			r := gin.New()
			r.GET("/api/original", s.original)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/api/original?path="+rel, nil))
			if w.Code != 200 {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/jpeg") {
				t.Fatalf("Content-Type=%q, want image/jpeg", ct)
			}
			if !bytes.Equal(w.Body.Bytes(), want) {
				t.Fatal("应返回全尺寸派生 JPEG，而不是原始 HEIC/CR2 字节")
			}
		})
	}
}

func TestOriginalJPEGStillServesRawFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldC := config.C
	defer func() { config.C = oldC }()
	config.C.PhotosRoot = t.TempDir()
	config.C.CacheDir = t.TempDir()

	want := jpegBytes(t, 640, 480)
	if err := os.WriteFile(filepath.Join(config.C.PhotosRoot, "photo.jpg"), want, 0644); err != nil {
		t.Fatal(err)
	}
	if err := db.Open(filepath.Join(t.TempDir(), "test.db")); err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()
	if err := db.UpsertAsset(&db.Asset{Path: "photo.jpg", MediaType: "image"}); err != nil {
		t.Fatal(err)
	}

	s := &Server{}
	r := gin.New()
	r.GET("/api/original", s.original)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/original?path=photo.jpg", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !bytes.Equal(w.Body.Bytes(), want) {
		t.Fatal("JPG 原图仍应直出原始文件")
	}
}
