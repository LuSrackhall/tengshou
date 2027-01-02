package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeSignedMonthParam(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "合法月份", raw: "2026-11", want: "2026-11"},
		{name: "合法一月", raw: "2025-01", want: "2025-01"},
		{name: "合法十二月", raw: "2026-12", want: "2026-12"},
		{name: "合法年初", raw: "2026-01", want: "2026-01"},
		{name: "历史年份十二月", raw: "1999-12", want: "1999-12"},
		{name: "前后空格", raw: " 2026-11 ", want: "2026-11"},
		{name: "制表符与换行", raw: "\t2026-11\n", want: "2026-11"},
		{name: "空串", raw: "", want: ""},
		{name: "全空格", raw: "   ", want: ""},
		{name: "字母", raw: "abc", want: ""},
		{name: "月份不补零", raw: "2026-1", want: ""},
		{name: "月份越界", raw: "2026-13", want: ""},
		{name: "月份为零", raw: "2026-00", want: ""},
		{name: "带日期", raw: "2026-11-22", want: ""},
		{name: "斜杠分隔", raw: "2026/11", want: ""},
		{name: "尾部字母", raw: "2026-11x", want: ""},
		{name: "年份缺位", raw: "026-11", want: ""},
		{name: "年份五位", raw: "12026-11", want: ""},
		{name: "下划线分隔", raw: "2026_11", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeSignedMonthParam(tc.raw); got != tc.want {
				t.Fatalf("normalizeSignedMonthParam(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestFilterParsesSignedMonth(t *testing.T) {
	t.Run("与 year/status/q/limit/offset 并存", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet,
			"/app/api/v1/contracts?signed_month=2026-11&year=2026&status=active&q=foo&limit=20&offset=40", nil)
		f := filter(req)
		if f.SignedMonth != "2026-11" || f.Year != 2026 || f.Status != "active" || f.Query != "foo" || f.Limit != 20 || f.Offset != 40 {
			t.Fatalf("filter = %+v", f)
		}
	})

	for _, tc := range []struct {
		name   string
		target string
	}{
		{name: "空值", target: "/app/api/v1/contracts?signed_month="},
		{name: "缺省", target: "/app/api/v1/contracts"},
		{name: "非法", target: "/app/api/v1/contracts?signed_month=bad"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if f := filter(httptest.NewRequest(http.MethodGet, tc.target, nil)); f.SignedMonth != "" {
				t.Fatalf("filter(%s).SignedMonth = %q, want empty", tc.target, f.SignedMonth)
			}
		})
	}

	t.Run("URL 编码前后空格", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/api/v1/contracts?signed_month=%202026-11%20", nil)
		if f := filter(req); f.SignedMonth != "2026-11" {
			t.Fatalf("SignedMonth = %q, want 2026-11", f.SignedMonth)
		}
	})
}
