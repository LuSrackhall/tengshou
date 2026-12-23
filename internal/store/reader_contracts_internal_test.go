package store

import (
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// 从 e2e/tests/contract-countdown.spec.ts 的「剩余天数 = 到期日 − 今天（到期当天
// 为 0，已过期为负数；草稿/无到期日显示 —）」纯数据断言下沉（downshift-to-go）：
// 固定 today 直接测 leaseDaysRemaining 的日期边界，不启动浏览器。
func TestLeaseDaysRemainingBoundary(t *testing.T) {
	today := "2026-12-21"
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
		got, ok := leaseDaysRemaining(tc.status, tc.lease, today)
		if got != tc.want || ok != tc.wantOK {
			t.Fatalf("%s: leaseDaysRemaining = (%d,%v), want (%d,%v)", tc.name, got, ok, tc.want, tc.wantOK)
		}
		if tc.wantOK {
			if derived := deriveDaysRemaining(tc.status, tc.lease, today); derived == nil || *derived != tc.want {
				t.Fatalf("%s: deriveDaysRemaining = %v, want %d", tc.name, derived, tc.want)
			}
		} else if derived := deriveDaysRemaining(tc.status, tc.lease, today); derived != nil {
			t.Fatalf("%s: deriveDaysRemaining = %v, want nil", tc.name, *derived)
		}
	}
}

// TestLeaseDaysRemainingShanghaiEarlyMorning pins AC-001: at 00:30 in
// Asia/Shanghai the local calendar day is 2026-12-12 (UTC is still 12-11).
func TestLeaseDaysRemainingShanghaiEarlyMorning(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() { time.Local = orig }()

	today := model.BusinessDate(time.Date(2026, 12, 12, 0, 30, 0, 0, time.Local))
	if today != "2026-12-12" {
		t.Fatalf("today = %q, want 2026-12-12", today)
	}
	if got, ok := leaseDaysRemaining("active", "2026-12-12", today); !ok || got != 0 {
		t.Fatalf("leaseDaysRemaining(2026-12-12) = (%d,%v), want (0,true)", got, ok)
	}
	if got, ok := leaseDaysRemaining("active", "2026-12-11", today); !ok || got != -1 {
		t.Fatalf("leaseDaysRemaining(2026-12-11) = (%d,%v), want (-1,true)", got, ok)
	}
}

// TestDaysSinceShanghaiEarlyMorning covers the local-calendar day boundary for
// the asset vacancy derivation.
func TestDaysSinceShanghaiEarlyMorning(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() { time.Local = orig }()

	today := model.BusinessDate(time.Date(2026, 12, 12, 0, 30, 0, 0, time.Local))
	if got, ok := daysSince("2026-12-10", today); !ok || got != 2 {
		t.Fatalf("daysSince(2026-12-10) = (%d,%v), want (2,true)", got, ok)
	}
	if got, ok := daysSince("2026-12-13", today); !ok || got != 0 {
		t.Fatalf("daysSince(future) = (%d,%v), want (0,true)", got, ok)
	}
}
