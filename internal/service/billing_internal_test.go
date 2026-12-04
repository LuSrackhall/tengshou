package service

// 计价区间辅助函数的包内测试：自然到期止于 lease_end（含当天），提前
// 终止止于 terminated_on；终止日晚于到期日时按全额（requirements 4.5）。

import (
	"testing"
)

func TestFullTermEndInclusive(t *testing.T) {
	got, err := fullTermEndInclusive("2026-12-31")
	if err != nil || got != "2026-12-31" {
		t.Fatalf("end = %q, err = %v", got, err)
	}
	if _, err := fullTermEndInclusive(""); err == nil {
		t.Fatal("empty lease end must be an error (自动计价需要完整租期)")
	}
	if _, err := fullTermEndInclusive("2026/12/31"); err == nil {
		t.Fatal("malformed lease end must be an error")
	}
}

func TestSettlementEndInclusive(t *testing.T) {
	cases := []struct {
		name             string
		leaseEnd, termOn string
		want             string
		wantErr          bool
	}{
		{"终止早于到期", "2026-12-31", "2026-06-30", "2026-06-30", false},
		{"终止等于到期", "2026-12-31", "2026-12-31", "2026-12-31", false},
		{"终止晚于到期按全额", "2026-12-31", "2027-01-05", "2026-12-31", false},
		{"终止日为空", "2026-12-31", "", "", true},
		{"到期日为空", "", "2026-06-30", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := settlementEndInclusive(tc.leaseEnd, tc.termOn)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("end = %q, want %q", got, tc.want)
			}
		})
	}
}
