package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tutupic/internal/config"
)

func TestMoveAcrossFSFileAndDir(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.jpg"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "b.jpg"), []byte("world"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := moveAcrossFS(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("源目录应已移走")
	}
	for rel, want := range map[string]string{"a.jpg": "hello", "sub/b.jpg": "world"} {
		b, err := os.ReadFile(filepath.Join(dst, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("目标缺失 %s: %v", rel, err)
		}
		if string(b) != want {
			t.Fatalf("%s 内容不符: %q", rel, b)
		}
	}
}

func TestListFilesUnderSkipsHiddenDirs(t *testing.T) {
	root := t.TempDir()
	old := config.C.PhotosRoot
	config.C.PhotosRoot = root
	t.Cleanup(func() { config.C.PhotosRoot = old })

	for _, dir := range []string{
		"a",
		"a/.hidden",
		".tutupic_trash/2026.12.30",
	} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{
		"a/x.jpg",
		"a/.hidden/y.jpg",
		".tutupic_trash/2026.12.30/z.jpg",
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if got := listFilesUnder("a"); len(got) != 1 || got[0] != "a/x.jpg" {
		t.Fatalf("listFilesUnder(a) = %v, want [a/x.jpg]", got)
	}
	for _, p := range listFilesUnder("") {
		for _, seg := range strings.Split(p, "/") {
			if strings.HasPrefix(seg, ".") {
				t.Errorf("根目录枚举不应包含隐藏路径: %s", p)
				break
			}
		}
	}
}
