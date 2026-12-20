package service

import "testing"

// 从 e2e/tests/money-words.spec.ts 的金额中文大写纯数据断言下沉
// （downshift-to-go）：角/分/零的边界值（原 E2E 仍保留，覆盖不丢）。
func TestMoneyWordsBoundaryCases(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0.01, "人民币壹分"},
		{0.1, "人民币壹角"},
		{1.01, "人民币壹元零壹分"},
		{10.1, "人民币壹拾元壹角"},
		{999.99, "人民币玖佰玖拾玖元玖角玖分"},
		{100000001.01, "人民币壹亿零壹元零壹分"},
	}
	for _, tc := range cases {
		if got := MoneyWords(tc.in); got != tc.want {
			t.Fatalf("MoneyWords(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
