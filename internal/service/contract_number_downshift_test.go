package service

import (
	"strings"
	"testing"
)

// 从 e2e/tests/contract-number.spec.ts 的「留空自动生成 HT-<年>-NNNN」纯数据
// 断言下沉（downshift-to-go）：编号形态的解析与手工编号校验的边界。
func TestAutoContractNoPatternAndValidation(t *testing.T) {
	cases := []struct {
		no        string
		wantMatch bool
		year      string
		suffix    string
	}{
		{"HT-2026-0001", true, "2026", "0001"},
		{"ht-2026-0007", true, "2026", "0007"},
		{"HT-2026-1", true, "2026", "1"},
		{"HT-26-1", false, "", ""},
		{"C-manual", false, "", ""},
		{"HT-2026-", false, "", ""},
	}
	for _, tc := range cases {
		m := autoContractNoPattern.FindStringSubmatch(tc.no)
		if (m != nil) != tc.wantMatch {
			t.Fatalf("pattern(%q) match=%v, want %v", tc.no, m != nil, tc.wantMatch)
		}
		if tc.wantMatch && (m[1] != tc.year || m[2] != tc.suffix) {
			t.Fatalf("pattern(%q) = %v, want year=%s suffix=%s", tc.no, m, tc.year, tc.suffix)
		}
	}

	if err := validateContractNo("HT-2026-0001"); err != nil {
		t.Fatalf("合法编号被拒: %v", err)
	}
	if err := validateContractNo(""); err == nil {
		t.Fatal("空编号应报错")
	}
	if err := validateContractNo(strings.Repeat("a", 65)); err == nil {
		t.Fatal("超过 64 字符应报错")
	}
	if err := validateContractNo("HT-2026-0001\n"); err == nil {
		t.Fatal("控制字符应报错")
	}
}
