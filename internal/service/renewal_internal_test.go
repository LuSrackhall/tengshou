package service

import "testing"

// TestRenewalTitle pins the renewal title year rewrite (issue #189): only the
// 4-digit year token equal to the source year is replaced; other years,
// year-less custom titles and same-year renewals stay untouched.
func TestRenewalTitle(t *testing.T) {
	cases := []struct {
		name       string
		title      string
		sourceYear int
		newYear    int
		want       string
	}{
		{"bracketed year with suffix", "幸福村 2 组 8 号房屋租赁合同（2025 年）", 2025, 2026, "幸福村 2 组 8 号房屋租赁合同（2026 年）"},
		{"spaced year prefix", "2025 年房屋租赁合同", 2025, 2026, "2026 年房屋租赁合同"},
		{"compact year prefix", "2025年房屋租赁合同", 2025, 2026, "2026年房屋租赁合同"},
		{"half-width paren year", "房屋租赁合同(2025)", 2025, 2026, "房屋租赁合同(2026)"},
		{"full-width paren year", "房屋租赁合同（2025）", 2025, 2026, "房屋租赁合同（2026）"},
		{"year du suffix", "2025 年度合同", 2025, 2026, "2026 年度合同"},
		{"year without suffix unchanged", "2025 房屋租赁合同", 2025, 2026, "2025 房屋租赁合同"},
		{"no year unchanged", "房屋租赁合同", 2025, 2026, "房屋租赁合同"},
		{"same year unchanged", "房屋租赁合同（2025 年）", 2025, 2025, "房屋租赁合同（2025 年）"},
		{"other year untouched", "2024 年租约 2025 年续签", 2025, 2026, "2024 年租约 2026 年续签"},
		{"longer number boundary", "20250 年房屋租赁合同", 2025, 2026, "20250 年房屋租赁合同"},
		{"leading digit boundary", "12025 年房屋租赁合同", 2025, 2026, "12025 年房屋租赁合同"},
		{"empty title", "", 2025, 2026, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := renewalTitle(tc.title, tc.sourceYear, tc.newYear); got != tc.want {
				t.Fatalf("renewalTitle(%q, %d, %d) = %q, want %q",
					tc.title, tc.sourceYear, tc.newYear, got, tc.want)
			}
		})
	}
}
