package service

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// newMonthReceivedService builds a Service pinned to now so the dashboard
// month window is deterministic (performance_test.go is package service_test
// and cannot reach the unexported svc.now).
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

func seedMonthReceivedParty(t *testing.T, svc *Service, name string) model.Party {
	t.Helper()
	party, _, err := svc.SaveParty(context.Background(), PartyInput{Kind: model.PartyPerson, Name: name})
	if err != nil {
		t.Fatalf("save party: %v", err)
	}
	return party
}

func seedMonthReceivedContract(t *testing.T, svc *Service, partyID, title string, year int) model.Contract {
	t.Helper()
	contract, _, err := svc.SaveContract(context.Background(), ContractInput{
		Year: year, Title: title, PartyBID: partyID, Status: "生效", Amount: 1000,
	})
	if err != nil {
		t.Fatalf("save contract %s: %v", title, err)
	}
	return contract
}

func seedMonthReceivedPayment(t *testing.T, svc *Service, in PaymentInput) model.Payment {
	t.Helper()
	payment, err := svc.SavePayment(context.Background(), in)
	if err != nil {
		t.Fatalf("save payment %+v: %v", in, err)
	}
	return payment
}

func assertMonthMoney(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
}

func TestDashboardMonthReceivedRules(t *testing.T) {
	svc := newMonthReceivedService(t, time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local))
	ctx := context.Background()
	party := seedMonthReceivedParty(t, svc, "本月实收租户")
	contract := seedMonthReceivedContract(t, svc, party.ID, "本月实收规则合同", 2026)

	pay := func(direction, category, paidOn string, amount float64) model.Payment {
		return seedMonthReceivedPayment(t, svc, PaymentInput{
			ContractID: contract.ID, Direction: direction, Category: category,
			PaidOn: paidOn, Amount: amount,
		})
	}
	// 月首与月末（含端点）计入。
	pay(model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-01", 500)
	pay(model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-31", 300)
	// 上月最后一日与下月 1 日不计入。
	pay(model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-11-30", 900)
	pay(model.PaymentDirectionIn, model.PaymentCategoryRent, "2027-01-01", 800)
	// 押金与其他科目不计入。
	pay(model.PaymentDirectionIn, model.PaymentCategoryDeposit, "2026-12-05", 200)
	pay(model.PaymentDirectionIn, model.PaymentCategoryOther, "2026-12-06", 50)
	// 作废收据不计入。
	voided := pay(model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-07", 999)
	if _, err := svc.VoidPayment(ctx, voided.ID, "测试作废"); err != nil {
		t.Fatalf("void payment: %v", err)
	}
	// 上月的原收据在本月退款：退款按自身 paid_on 归本月（−100），原收据不计入本月。
	original := pay(model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-11-20", 1000)
	seedMonthReceivedPayment(t, svc, PaymentInput{
		ContractID: contract.ID, Direction: model.PaymentDirectionOut, Category: model.PaymentCategoryRent,
		PaidOn: "2026-12-10", Amount: 100, RelatedPaymentID: original.ID,
	})

	list, err := svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	amounts := list.Summary.Amounts
	assertMonthMoney(t, "MonthReceived", amounts.MonthReceived, 700)
	// 既有 7 项金额口径不变：全期租金净额 500+300+900+800+1000−100 = 3400，押金 200。
	assertMonthMoney(t, "Receivable", amounts.Receivable, 1000)
	assertMonthMoney(t, "DueReceivable", amounts.DueReceivable, 1000)
	assertMonthMoney(t, "Received", amounts.Received, 3400)
	assertMonthMoney(t, "Outstanding", amounts.Outstanding, 0)
	assertMonthMoney(t, "Prepaid", amounts.Prepaid, 0)
	assertMonthMoney(t, "DepositReceived", amounts.DepositReceived, 200)
	assertMonthMoney(t, "RentedMonthlyRent", amounts.RentedMonthlyRent, 0)
}

func TestDashboardMonthReceivedShanghaiBusinessMonth(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() { time.Local = orig }()

	// 本地业务日已是 12-01 00:30，UTC 仍是 11-30 16:30：月界按本地业务日归月。
	svc := newMonthReceivedService(t, time.Date(2026, 12, 1, 0, 30, 0, 0, time.Local))
	ctx := context.Background()
	party := seedMonthReceivedParty(t, svc, "月初边界租户")
	contract := seedMonthReceivedContract(t, svc, party.ID, "月初边界合同", 2026)
	for _, tc := range []struct {
		paidOn string
		amount float64
	}{
		{"2026-12-01", 100},
		{"2026-11-30", 50},
	} {
		seedMonthReceivedPayment(t, svc, PaymentInput{
			ContractID: contract.ID, Direction: model.PaymentDirectionIn,
			Category: model.PaymentCategoryRent, PaidOn: tc.paidOn, Amount: tc.amount,
		})
	}

	list, err := svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	assertMonthMoney(t, "MonthReceived", list.Summary.Amounts.MonthReceived, 100)
}

func TestDashboardMonthReceivedCentsRounding(t *testing.T) {
	svc := newMonthReceivedService(t, time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local))
	ctx := context.Background()
	party := seedMonthReceivedParty(t, svc, "分币租户")
	contract := seedMonthReceivedContract(t, svc, party.ID, "分币合同", 2026)
	seedMonthReceivedPayment(t, svc, PaymentInput{
		ContractID: contract.ID, Direction: model.PaymentDirectionIn,
		Category: model.PaymentCategoryRent, PaidOn: "2026-12-05", Amount: 0.10,
	})
	seedMonthReceivedPayment(t, svc, PaymentInput{
		ContractID: contract.ID, Direction: model.PaymentDirectionIn,
		Category: model.PaymentCategoryRent, PaidOn: "2026-12-06", Amount: 0.20,
	})

	list, err := svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	assertMonthMoney(t, "MonthReceived", list.Summary.Amounts.MonthReceived, 0.30)
}

func TestDashboardMonthReceivedEmpty(t *testing.T) {
	svc := newMonthReceivedService(t, time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local))
	ctx := context.Background()

	none, err := svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard without contracts: %v", err)
	}
	assertMonthMoney(t, "empty MonthReceived", none.Summary.Amounts.MonthReceived, 0)

	party := seedMonthReceivedParty(t, svc, "空数据租户")
	seedMonthReceivedContract(t, svc, party.ID, "无收款合同", 2026)
	list, err := svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard without payments: %v", err)
	}
	assertMonthMoney(t, "no-payment MonthReceived", list.Summary.Amounts.MonthReceived, 0)
}

func TestDashboardMonthReceivedCandidateScopeAndAxisFilters(t *testing.T) {
	svc := newMonthReceivedService(t, time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local))
	ctx := context.Background()
	party := seedMonthReceivedParty(t, svc, "候选范围租户")
	inScope := seedMonthReceivedContract(t, svc, party.ID, "范围合同甲", 2026)
	otherYear := seedMonthReceivedContract(t, svc, party.ID, "范围合同乙", 2025)
	otherQuery := seedMonthReceivedContract(t, svc, party.ID, "别样合同丙", 2026)
	for _, seeded := range []struct {
		contractID string
		amount     float64
	}{{inScope.ID, 400}, {otherYear.ID, 300}, {otherQuery.ID, 200}} {
		seedMonthReceivedPayment(t, svc, PaymentInput{
			ContractID: seeded.contractID, Direction: model.PaymentDirectionIn,
			Category: model.PaymentCategoryRent, PaidOn: "2026-12-05", Amount: seeded.amount,
		})
	}

	monthReceived := func(name string, f model.PerformanceFilter) float64 {
		t.Helper()
		list, err := svc.DashboardContracts(ctx, f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return list.Summary.Amounts.MonthReceived
	}
	assertMonthMoney(t, "all candidates", monthReceived("all", model.PerformanceFilter{}), 900)
	assertMonthMoney(t, "year 2026", monthReceived("year", model.PerformanceFilter{Year: 2026}), 600)
	assertMonthMoney(t, "query", monthReceived("query", model.PerformanceFilter{Query: "范围合同"}), 700)
	assertMonthMoney(t, "year+query", monthReceived("year+query", model.PerformanceFilter{Year: 2026, Query: "范围合同"}), 400)
	// 轴过滤不改候选集口径：勾选收款状态不改变 MonthReceived。
	assertMonthMoney(t, "axis filter", monthReceived("axis filter",
		model.PerformanceFilter{PaymentStates: []string{model.PaymentStateUnpaid}}), 900)
}
