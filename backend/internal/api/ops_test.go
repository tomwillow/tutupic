package api

import (
	"os"
	"path/filepath"
	"testing"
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
