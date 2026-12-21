package store

import (
	"testing"
	"time"
)

// 从 e2e/tests/contract-countdown.spec.ts 的「剩余天数 = 到期日 − 今天（到期当天
// 为 0，已过期为负数；草稿/无到期日显示 —）」纯数据断言下沉（downshift-to-go）：
// 固定 now 直接测 leaseDaysRemaining 的日期边界，不启动浏览器。
func TestLeaseDaysRemainingBoundary(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 30, 0, 0, time.UTC)
	cases := []struct {
		name   string
		status string
		lease  string
		want   int
		wantOK bool
	}{
		{"今天到期", "active", "2026-12-21", 0, true},
		{"明天到期", "active", "2026-12-22", 1, true},
		{"昨天已到期", "active", "2026-12-20", -1, true},
		{"跨月", "active", "2027-01-01", 11, true},
		{"草稿不显示", "draft", "2026-12-30", 0, false},
		{"已终止不显示", "terminated", "2026-12-30", 0, false},
		{"空到期日", "active", "", 0, false},
		{"非法日期", "active", "2026-13-99", 0, false},
		{"前后空白可解析", "active", " 2026-12-21 ", 0, true},
	}
	for _, tc := range cases {
		got, ok := leaseDaysRemaining(tc.status, tc.lease, now)
		if got != tc.want || ok != tc.wantOK {
			t.Fatalf("%s: leaseDaysRemaining = (%d,%v), want (%d,%v)", tc.name, got, ok, tc.want, tc.wantOK)
		}
		if tc.wantOK {
			if derived := deriveDaysRemaining(tc.status, tc.lease, now); derived == nil || *derived != tc.want {
				t.Fatalf("%s: deriveDaysRemaining = %v, want %d", tc.name, derived, tc.want)
			}
		} else if derived := deriveDaysRemaining(tc.status, tc.lease, now); derived != nil {
			t.Fatalf("%s: deriveDaysRemaining = %v, want nil", tc.name, *derived)
		}
	}
}
