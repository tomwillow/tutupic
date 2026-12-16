package api

import (
	"reflect"
	"testing"
)

// 可编辑白名单：仅 JPEG（jpg/jpeg），CR2/png/webp/gif/video 一律不可编辑。
func TestIsEditableJPEG(t *testing.T) {
	cases := []struct {
		rel  string
		want bool
	}{
		{"a/b/photo.jpg", true},
		{"a/b/photo.JPG", true},
		{"a/b/photo.jpeg", true},
		{"a/b/photo.JPEG", true},
		{"a/b/photo.png", false},
		{"a/b/photo.webp", false},
		{"a/b/photo.gif", false},
		{"a/b/photo.heic", false},
		{"a/b/photo.cr2", false},
		{"a/b/video.mp4", false},
		{"a/b/photo.jpg.txt", false},
		{"a/b/noext", false},
	}
	for _, c := range cases {
		if got := isEditableJPEG(c.rel); got != c.want {
			t.Errorf("isEditableJPEG(%q) = %v, want %v", c.rel, got, c.want)
		}
	}
}

// op 白名单：大小写敏感，8 种 D4 变换全部合法（前端累积旋转+翻转会产生 transpose/transverse）。
func TestNormalizeOp(t *testing.T) {
	valid := []string{"none", "rot90", "rot180", "rot270", "flipH", "flipV", "transpose", "transverse"}
	for _, op := range valid {
		got, ok := normalizeOp(op)
		if !ok || got != op {
			t.Errorf("normalizeOp(%q) = (%q,%v), want (%q,true)", op, got, ok, op)
		}
	}
	for _, op := range []string{"", "ROT90", "rot45", "rotate90", "flip", " rot90"} {
		if _, ok := normalizeOp(op); ok {
			t.Errorf("normalizeOp(%q) unexpectedly accepted", op)
		}
	}
}

// D4 群组合：把 EXIF Orientation 归一化旋转与用户操作合成为单个 jpegtran 操作。
// orientation 1..8 代表像素应被如何旋转到"正立"（值为 Exif 标准方向）。
// 用户 op 作用在已正立的图上。组合后应等价于对原始像素一次变换。
func TestComposeOp(t *testing.T) {
	// orientation=1（已正立）：组合结果就是用户 op 本身
	for _, op := range []string{"rot90", "rot180", "rot270", "flipH", "flipV"} {
		if got := composeOp(1, op); got != op {
			t.Errorf("composeOp(1,%s) = %s, want %s", op, got, op)
		}
	}
	// orientation=6 = 需顺时针90°转正；用户再顺时针90° → 合计180°
	if got := composeOp(6, "rot90"); got != "rot180" {
		t.Errorf("composeOp(6,rot90) = %s, want rot180", got)
	}
	// orientation=8 = 需逆时针90°(即顺时针270°)转正；用户顺时针90° → 抵消 = 无操作
	if got := composeOp(8, "rot90"); got != "none" {
		t.Errorf("composeOp(8,rot90) = %s, want none", got)
	}
	// orientation=3 = 需180°转正；用户180° → 抵消 = 无操作
	if got := composeOp(3, "rot180"); got != "none" {
		t.Errorf("composeOp(3,rot180) = %s, want none", got)
	}
	// D4 群封闭：合成结果必须是 8 种变换之一（含 transpose/transverse）
	valid := map[string]bool{
		"none": true, "rot90": true, "rot180": true, "rot270": true,
		"flipH": true, "flipV": true, "transpose": true, "transverse": true,
	}
	for o := 1; o <= 8; o++ {
		for _, op := range []string{"rot90", "rot180", "rot270", "flipH", "flipV"} {
			got := composeOp(o, op)
			if !valid[got] {
				t.Errorf("composeOp(%d,%s) = %q not in D4 group", o, op, got)
			}
		}
	}
	// 群封闭性：任意 orientation + flipH + flipV 不应产生非法值
	for o := 1; o <= 8; o++ {
		a := composeOp(o, "flipH")
		b := composeOpVert(a, "flipV")
		if !valid[b] {
			t.Errorf("composeOpVert(composeOp(%d,flipH),flipV) = %q invalid", o, b)
		}
	}
}

// jpegtran 参数：none 时不产出旋转参数（但仍 -copy all 保 EXIF）。
func TestJpegtranArgs(t *testing.T) {
	cases := []struct {
		op   string
		want []string
	}{
		{"none", nil},
		{"rot90", []string{"-rotate", "90"}},
		{"rot180", []string{"-rotate", "180"}},
		{"rot270", []string{"-rotate", "270"}},
		{"flipH", []string{"-flip", "horizontal"}},
		{"flipV", []string{"-flip", "vertical"}},
		{"transpose", []string{"-transpose"}},
		{"transverse", []string{"-transverse"}},
	}
	for _, c := range cases {
		got := jpegtranArgs(c.op)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("jpegtranArgs(%q) = %v, want %v", c.op, got, c.want)
		}
	}
}
