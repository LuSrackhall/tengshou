package service_test

import (
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/service"
)

func rulesWithRate(rate int64) service.BillingRules {
	r := service.DefaultBillingRules()
	r.RateCents = rate
	return r
}

func TestBillingRulesDefaultsAndValidation(t *testing.T) {
	r := service.DefaultBillingRules()
	if r.Unit != "month" || r.MonthBasis != "calendar" || r.ProrateDenominator != "actual" ||
		r.Boundary != "head_only" || r.DayToMonth.MonthDays != 30 || r.DayToMonth.Enabled ||
		!r.TerminationProrate || r.RateCents != 0 {
		t.Fatalf("unexpected defaults: %+v", r)
	}
	if err := r.Validate(); err == nil || !strings.Contains(err.Error(), "rate_cents") {
		t.Fatalf("zero rate should fail: %v", err)
	}
	r.RateCents = 100
	cases := []func(*service.BillingRules){
		func(x *service.BillingRules) { x.Unit = "week" },
		func(x *service.BillingRules) { x.MonthBasis = "fiscal" },
		func(x *service.BillingRules) { x.ProrateDenominator = "365" },
		func(x *service.BillingRules) { x.Boundary = "tail_only" },
		func(x *service.BillingRules) { x.DayToMonth.MonthDays = 0 },
		func(x *service.BillingRules) { x.DayToMonth.MonthDays = 32 },
		func(x *service.BillingRules) { x.RateCents = -1 },
	}
	for i, mutate := range cases {
		bad := r
		mutate(&bad)
		if err := bad.Validate(); err == nil {
			t.Fatalf("case %d should fail validation", i)
		}
	}
	merged, err := service.MergeBillingRules(r, map[string]any{
		"unit": "day", "day_to_month": map[string]any{"enabled": true, "month_days": 1},
	})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if merged.Unit != "day" || merged.MonthBasis != "calendar" || !merged.DayToMonth.Enabled ||
		merged.DayToMonth.MonthDays != 1 || merged.RateCents != 100 {
		t.Fatalf("unexpected merged rules: %+v", merged)
	}
}
