package api

import (
	"net/url"
	"testing"
)

// urlQuery 生成的 query 值必须能被标准 query 解析（gin 的 c.Query 同规则）
// 还原出原始路径。照片目录名可能含空格、+、中文、&、= 等字符，
// 例如「2015.09 104寝室+读研生活」——其中的 + 若不编码为 %2B，
// 会被解析成空格，导致 DB 与文件系统双重找不到，缩略图 404。
func TestURLQueryRoundTrip(t *testing.T) {
	paths := []string{
		"2015/2015.09 104寝室+读研生活/microMsg.1465316505947.jpg",
		"a/b c.jpg",
		"a+b.jpg",
		"中文/目录/图&片=1.jpg",
		"100%/x=y&z.jpg",
		"plain/path.jpg",
	}
	for _, p := range paths {
		raw := "/api/thumb?path=" + urlQuery(p) + "&size=320"
		u, err := url.ParseRequestURI(raw)
		if err != nil {
			t.Fatalf("path %q: 无法解析 %q: %v", p, raw, err)
		}
		got := u.Query().Get("path")
		if got != p {
			t.Errorf("path %q: 往返解析后得到 %q（期望与原路径一致）", p, got)
		}
	}
}

// timeline 接口返回的 thumb_url/preview_url 必须可直接请求（+ 等字符正确编码）。
func TestAssetURLsUseProperQueryEncoding(t *testing.T) {
	p := "2015/2015.09 104寝室+读研生活/microMsg.1465316505947.jpg"
	for _, field := range []string{
		"/api/thumb?path=" + urlQuery(p) + "&size=320",
		"/api/thumb?path=" + urlQuery(p) + "&size=1024",
	} {
		u, err := url.ParseRequestURI(field)
		if err != nil {
			t.Fatalf("无法解析 %q: %v", field, err)
		}
		if got := u.Query().Get("path"); got != p {
			t.Errorf("%q: 解析出 path=%q，丢失了 + 字符语义", field, got)
		}
	}
}
