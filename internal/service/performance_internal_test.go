package service

// 本月实收（issue #148）包内测试：固定时钟驱动 DashboardContracts，覆盖
// 月首月末含首尾、跨月/作废/退款/科目/候选集与既有金额不受影响。

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func newMonthReceivedService(t *testing.T, now time.Time) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rd, err := st.Reader()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rd.Close() })
	svc := New(st, rd, "测试员")
	svc.now = func() time.Time { return now }
	return svc
}

func monthReceivedContract(t *testing.T, svc *Service, year int, title string) model.Contract {
	t.Helper()
	party, _, err := svc.SaveParty(context.Background(), PartyInput{
		Kind: model.PartyPerson, Name: title, Data: map[string]any{"phone": "13800000000"},
	})
	if err != nil {
		t.Fatalf("save party: %v", err)
	}
	contract, _, err := svc.SaveContract(context.Background(), ContractInput{
		Year: year, Title: title, PartyBID: party.ID, Status: model.ContractActive, Amount: 5000,
	})
	if err != nil {
		t.Fatalf("save contract: %v", err)
	}
	return contract
}

func monthReceivedPayment(t *testing.T, svc *Service, contractID, direction, category, date string, amount float64, relatedID string) model.Payment {
	t.Helper()
	payment, err := svc.SavePayment(context.Background(), PaymentInput{
		ContractID: contractID, Direction: direction, Category: category,
		PaidOn: date, Amount: amount, RelatedPaymentID: relatedID,
	})
	if err != nil {
		t.Fatalf("save payment %s %s %v: %v", date, direction, amount, err)
	}
	return payment
}

func TestDashboardMonthReceived(t *testing.T) {
	now := time.Date(2026, 3, 15, 10, 30, 0, 0, time.UTC)
	svc := newMonthReceivedService(t, now)
	ctx := context.Background()
	c1 := monthReceivedContract(t, svc, 2026, "本月实收甲")
	c2 := monthReceivedContract(t, svc, 2026, "本月实收乙")
	otherYear := monthReceivedContract(t, svc, 2025, "跨年合同")

	// 月首/月末含首尾：100 + 500 + 800 + 100 = 1500；2025 跨年合同另计 4000。
	monthReceivedPayment(t, svc, c1.ID, "in", "rent", "2026-03-01", 100, "")
	monthReceivedPayment(t, svc, c1.ID, "in", "rent", "2026-03-31", 500, "")
	monthReceivedPayment(t, svc, c2.ID, "in", "rent", "2026-03-15", 800, "")
	monthReceivedPayment(t, svc, c2.ID, "in", "rent", "2026-03-16", 100, "")
	// 月界外、作废、押金与其他科目、跨年合同不计入。
	monthReceivedPayment(t, svc, c1.ID, "in", "rent", "2026-02-28", 9000, "")
	monthReceivedPayment(t, svc, c1.ID, "in", "rent", "2026-04-01", 9000, "")
	voided := monthReceivedPayment(t, svc, c1.ID, "in", "rent", "2026-03-10", 7000, "")
	if _, err := svc.VoidPayment(ctx, voided.ID, "错误收据"); err != nil {
		t.Fatalf("void: %v", err)
	}
	monthReceivedPayment(t, svc, c1.ID, "in", "deposit", "2026-03-10", 3000, "")
	monthReceivedPayment(t, svc, c1.ID, "in", "other", "2026-03-10", 3000, "")
	monthReceivedPayment(t, svc, otherYear.ID, "in", "rent", "2026-03-10", 4000, "")

	// 退款按自身 paid_on 归月并按分舍入冲减：1.005 → 1.00（CentsToMoney 截断），本月净额 5549。
	original := monthReceivedPayment(t, svc, c1.ID, "in", "rent", "2026-03-02", 50, "")
	monthReceivedPayment(t, svc, c1.ID, "out", "rent", "2026-03-20", 1.005, original.ID)
	// 上月退款不影响本月。
	monthReceivedPayment(t, svc, c1.ID, "out", "rent", "2026-02-25", 10, original.ID)

	list, err := svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	if got := list.Summary.Amounts.MonthReceived; got != 5549 {
		t.Fatalf("month_received = %v, want 5549", got)
	}
	// 既有 received 口径是全期租金净额（跨月、跨年、退款均计入；作废不计）。
	if got := list.Summary.Amounts.Received; got != 23539 {
		t.Fatalf("received = %v, want 23539", got)
	}

	// year/q 候选集收窄：2025 只有跨年合同，其本月收款 4000 计入；
	// 轴过滤前后汇总不变。
	year2025, err := svc.DashboardContracts(ctx, model.PerformanceFilter{Year: 2025})
	if err != nil {
		t.Fatalf("year 2025 dashboard: %v", err)
	}
	if got := year2025.Summary.Amounts.MonthReceived; got != 4000 {
		t.Fatalf("year 2025 month_received = %v, want 4000", got)
	}
	filtered, err := svc.DashboardContracts(ctx, model.PerformanceFilter{
		LeaseStates: []string{model.LeaseStateExpired},
	})
	if err != nil {
		t.Fatalf("filtered dashboard: %v", err)
	}
	if filtered.Summary.Amounts.MonthReceived != list.Summary.Amounts.MonthReceived {
		t.Fatalf("axis filter moved month_received: %v vs %v",
			filtered.Summary.Amounts.MonthReceived, list.Summary.Amounts.MonthReceived)
	}
}

func TestDashboardMonthReceivedEmpty(t *testing.T) {
	svc := newMonthReceivedService(t, time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC))
	list, err := svc.DashboardContracts(context.Background(), model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	if list.Summary.Amounts.MonthReceived != 0 {
		t.Fatalf("empty month_received = %v, want 0", list.Summary.Amounts.MonthReceived)
	}
}

func TestDashboardMonthReceivedUsesUTCMonth(t *testing.T) {
	// 本地时区 +08 的 3 月 1 日 00:30 对应 UTC 2 月 28 日：月界按 UTC 计算。
	svc := newMonthReceivedService(t, time.Date(2026, 3, 1, 0, 30, 0, 0, time.FixedZone("CST", 8*3600)))
	c := monthReceivedContract(t, svc, 2026, "UTC 月界合同")
	monthReceivedPayment(t, svc, c.ID, "in", "rent", "2026-02-28", 100, "")
	monthReceivedPayment(t, svc, c.ID, "in", "rent", "2026-03-01", 900, "")

	list, err := svc.DashboardContracts(context.Background(), model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	if got := list.Summary.Amounts.MonthReceived; got != 100 {
		t.Fatalf("UTC month_received = %v, want 100", got)
	}
}
