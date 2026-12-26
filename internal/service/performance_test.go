package service_test

// S5 履约/收款看板服务测试（requirements 第 6 节 S5 / implementation-plan
// S5.1）：三维状态派生（DASH-7）、阈值边界、待办组合、轴过滤与汇总卡
// （过滤前按 year/query 范围计数）、排序与分页、非法状态拒绝、归档/草稿
// 不进看板、在租资产月租金合计（按方案折算）。

import (
	"context"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

// utcDay 返回本地今天 +offset 天的 YYYY-MM-DD，与后端日期口径一致。
func utcDay(offset int) string {
	return time.Now().AddDate(0, 0, offset).Format("2006-01-02")
}

func mkPerfContract(t *testing.T, svc *service.Service, partyID, title, status, leaseEnd string, amount float64) model.Contract {
	t.Helper()
	return mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: title, PartyBID: partyID, Status: status,
		LeaseEnd: leaseEnd, Amount: amount,
	})
}

func perfItemsByID(t *testing.T, list model.PerformanceList) map[string]model.ContractPerformance {
	t.Helper()
	out := map[string]model.ContractPerformance{}
	for _, item := range list.Items {
		out[item.Contract.ID] = item
	}
	return out
}

func expectPerfState(t *testing.T, item model.ContractPerformance, lease, payment, action string) {
	t.Helper()
	if item.LeaseState != lease || item.PaymentState != payment || item.ActionState != action {
		t.Fatalf("%s states = %s/%s/%s, want %s/%s/%s",
			item.Contract.Title, item.LeaseState, item.PaymentState, item.ActionState,
			lease, payment, action)
	}
}

// dashboardFixture seeds one contract per dashboard bucket plus a draft and an
// archived contract that must stay off the board.
type dashboardFixture struct {
	svc            *service.Service
	expiredPartial model.Contract
	expiredPaid    model.Contract
	expiringPaid   model.Contract
	expiringSome   model.Contract
	performingPaid model.Contract
	thresholdEdge  model.Contract
	afterThreshold model.Contract
	terminatedDebt model.Contract
	draft          model.Contract
	archived       model.Contract
}

func newDashboardFixture(t *testing.T) *dashboardFixture {
	t.Helper()
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "看板租户")
	f := &dashboardFixture{svc: svc}

	f.expiredPartial = mkPerfContract(t, svc, party.ID, "看板·已到期部分收", "生效", utcDay(-10), 1000)
	mustPayment(t, svc, service.PaymentInput{
		ContractID: f.expiredPartial.ID, Direction: "in", Category: "rent",
		PaidOn: utcDay(0), Amount: 400,
	})
	f.expiredPaid = mkPerfContract(t, svc, party.ID, "看板·已到期已收齐", "生效", utcDay(-20), 500)
	mustPayment(t, svc, service.PaymentInput{
		ContractID: f.expiredPaid.ID, Direction: "in", Category: "rent",
		PaidOn: utcDay(0), Amount: 500,
	})
	f.expiringPaid = mkPerfContract(t, svc, party.ID, "看板·即将到期已收齐", "生效", utcDay(10), 800)
	mustPayment(t, svc, service.PaymentInput{
		ContractID: f.expiringPaid.ID, Direction: "in", Category: "rent",
		PaidOn: utcDay(0), Amount: 800,
	})
	f.expiringSome = mkPerfContract(t, svc, party.ID, "看板·即将到期部分收", "生效", utcDay(5), 600)
	mustPayment(t, svc, service.PaymentInput{
		ContractID: f.expiringSome.ID, Direction: "in", Category: "rent",
		PaidOn: utcDay(0), Amount: 100,
	})
	f.performingPaid = mkPerfContract(t, svc, party.ID, "看板·履行中", "生效", utcDay(40), 300)
	mustPayment(t, svc, service.PaymentInput{
		ContractID: f.performingPaid.ID, Direction: "in", Category: "rent",
		PaidOn: utcDay(0), Amount: 300,
	})
	f.thresholdEdge = mkPerfContract(t, svc, party.ID, "看板·阈值当天", "生效", utcDay(30), 100)
	f.afterThreshold = mkPerfContract(t, svc, party.ID, "看板·阈值次日", "生效", utcDay(31), 100)
	f.terminatedDebt = mkPerfContract(t, svc, party.ID, "看板·已终止欠款", "生效", "", 600)
	if _, err := svc.TerminateContract(ctx, f.terminatedDebt.ID, service.TerminationInput{
		TerminatedOn: utcDay(0), Reason: "early",
	}); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	f.draft = mkPerfContract(t, svc, party.ID, "看板·草稿", "草稿", utcDay(5), 100)
	f.archived = mkPerfContract(t, svc, party.ID, "看板·归档", "归档", utcDay(5), 100)
	return f
}

func TestDashboardThreeAxisStates(t *testing.T) {
	f := newDashboardFixture(t)
	list, err := f.svc.DashboardContracts(context.Background(), model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	items := perfItemsByID(t, list)
	if list.Total != 8 || len(items) != 8 {
		t.Fatalf("dashboard total = %d (items %d), want 8 (draft/archived excluded)", list.Total, len(items))
	}
	if _, ok := items[f.draft.ID]; ok {
		t.Fatal("draft contract must not appear on the dashboard")
	}
	if _, ok := items[f.archived.ID]; ok {
		t.Fatal("archived contract must not appear on the dashboard")
	}

	expectPerfState(t, items[f.expiredPartial.ID], "expired", "partial", "renew_and_collect")
	expectPerfState(t, items[f.expiredPaid.ID], "expired", "paid", "renew")
	expectPerfState(t, items[f.expiringPaid.ID], "expiring", "paid", "none")
	expectPerfState(t, items[f.expiringSome.ID], "expiring", "partial", "collect")
	expectPerfState(t, items[f.performingPaid.ID], "performing", "paid", "none")
	expectPerfState(t, items[f.thresholdEdge.ID], "expiring", "unpaid", "collect")
	expectPerfState(t, items[f.afterThreshold.ID], "performing", "unpaid", "collect")
	expectPerfState(t, items[f.terminatedDebt.ID], "terminated", "unpaid", "collect")

	// COUNT-1：剩余天数是派生数值，已到期为负、今天到期为 0。
	item := items[f.expiredPartial.ID]
	if item.Contract.DaysRemaining == nil || *item.Contract.DaysRemaining != -10 {
		t.Fatalf("days_remaining = %v, want -10", item.Contract.DaysRemaining)
	}
	if items[f.terminatedDebt.ID].Contract.DaysRemaining != nil {
		t.Fatal("terminated contract must not carry days_remaining")
	}
	if item.TenantName != "看板租户" {
		t.Fatalf("tenant name = %q", item.TenantName)
	}
	if item.PaymentSummary.Receivable != 1000 || item.PaymentSummary.RentReceived != 400 ||
		item.PaymentSummary.Outstanding != 600 {
		t.Fatalf("payment summary = %+v", item.PaymentSummary)
	}

	// 汇总卡在轴过滤前按 year/query 范围计数，所有键都存在（含 0）。
	wantLease := map[string]int{"performing": 2, "expiring": 3, "expired": 2, "terminated": 1}
	wantPayment := map[string]int{"unpaid": 3, "partial": 2, "paid": 3, "overpaid": 0}
	wantAction := map[string]int{"renew_and_collect": 1, "collect": 4, "renew": 1, "none": 2}
	for state, want := range wantLease {
		if got := list.Summary.LeaseCounts[state]; got != want {
			t.Fatalf("lease_counts[%s] = %d, want %d", state, got, want)
		}
	}
	for state, want := range wantPayment {
		if got := list.Summary.PaymentCounts[state]; got != want {
			t.Fatalf("payment_counts[%s] = %d, want %d", state, got, want)
		}
	}
	for state, want := range wantAction {
		if got := list.Summary.ActionCounts[state]; got != want {
			t.Fatalf("action_counts[%s] = %d, want %d", state, got, want)
		}
	}
	// 金额：应收 4000、到期应收 4000（手工合同）、已收 2100（400+500+800+100+300）、
	// 本月实收 2100（种子收款 paid_on 均为今天，属当前自然月）、欠款 1900、预收 0；
	// 押金/在租资产合计暂为 0。
	amounts := list.Summary.Amounts
	if amounts.Receivable != 4000 || amounts.DueReceivable != 4000 ||
		amounts.Received != 2100 || amounts.MonthReceived != 2100 ||
		amounts.Outstanding != 1900 || amounts.Prepaid != 0 || amounts.DepositReceived != 0 {
		t.Fatalf("amounts = %+v", amounts)
	}
}

func TestDashboardThresholdBoundary(t *testing.T) {
	f := newDashboardFixture(t)
	// 阈值只影响租期状态：+30 是阈值当天（即将到期）、+31 是次日（履行中）。
	// 阈值改成 7 后，+10 变履行中、+5 仍即将到期；恰好 7 天也算即将到期。
	edge := mkPerfContract(t, f.svc, mustParty(t, f.svc, "阈值租户").ID, "看板·阈值 7 天", "生效", utcDay(7), 100)
	list, err := f.svc.DashboardContracts(context.Background(), model.PerformanceFilter{ThresholdDays: 7})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	items := perfItemsByID(t, list)
	if items[edge.ID].LeaseState != "expiring" {
		t.Fatalf("threshold-day lease state = %q, want expiring", items[edge.ID].LeaseState)
	}
	if items[f.expiringSome.ID].LeaseState != "expiring" {
		t.Fatalf("+5 with threshold 7 = %q, want expiring", items[f.expiringSome.ID].LeaseState)
	}
	// +10 在阈值 7 之外 → 履行中；但默认阈值 30 下它是即将到期（上一测试）。
	if items[f.expiringPaid.ID].LeaseState != "performing" {
		t.Fatalf("+10 with threshold 7 = %q, want performing", items[f.expiringPaid.ID].LeaseState)
	}
	// 台账倒计时数值不受阈值影响（DASH-4）。
	if days := items[f.expiringPaid.ID].Contract.DaysRemaining; days == nil || *days != 10 {
		t.Fatalf("days_remaining = %v, want 10 (threshold must not touch the countdown)", days)
	}
}

func TestDashboardCountdownDayBoundaries(t *testing.T) {
	f := newDashboardFixture(t)
	party := mustParty(t, f.svc, "倒计时边界租户")
	today := mkPerfContract(t, f.svc, party.ID, "看板·今天到期", "生效", utcDay(0), 100)
	yesterday := mkPerfContract(t, f.svc, party.ID, "看板·昨天到期", "生效", utcDay(-1), 100)
	list, err := f.svc.DashboardContracts(context.Background(), model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	items := perfItemsByID(t, list)
	// DASH-7：今天到期（0 天）也算「即将到期」，倒计时数值本身是 0。
	item := items[today.ID]
	if days := item.Contract.DaysRemaining; days == nil || *days != 0 {
		t.Fatalf("today days_remaining = %v, want 0", days)
	}
	if item.LeaseState != model.LeaseStateExpiring {
		t.Fatalf("today lease state = %q, want expiring", item.LeaseState)
	}
	// −1 天已是逾期：已到期未续签 + 待续签。
	yesterdayItem := items[yesterday.ID]
	if days := yesterdayItem.Contract.DaysRemaining; days == nil || *days != -1 {
		t.Fatalf("yesterday days_remaining = %v, want -1", days)
	}
	if yesterdayItem.LeaseState != model.LeaseStateExpired {
		t.Fatalf("yesterday lease state = %q, want expired", yesterdayItem.LeaseState)
	}
}

func TestDashboardOverpaidRow(t *testing.T) {
	f := newDashboardFixture(t)
	party := mustParty(t, f.svc, "多收租户")
	overpaid := mkPerfContract(t, f.svc, party.ID, "看板·多收应退", "生效", utcDay(60), 1000)
	mustPayment(t, f.svc, service.PaymentInput{
		ContractID: overpaid.ID, Direction: "in", Category: "rent",
		PaidOn: utcDay(0), Amount: 1200,
	})
	list, err := f.svc.DashboardContracts(context.Background(), model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	item := perfItemsByID(t, list)[overpaid.ID]
	// 应收 1000 / 实收 1200 → 多收应退（S4 摘要原样透传到看板行与汇总卡）。
	if item.PaymentState != model.PaymentStateOverpaid {
		t.Fatalf("payment state = %q, want overpaid", item.PaymentState)
	}
	if item.PaymentSummary.Overpaid != 200 {
		t.Fatalf("overpaid amount = %v, want 200", item.PaymentSummary.Overpaid)
	}
	if got := list.Summary.PaymentCounts[model.PaymentStateOverpaid]; got != 1 {
		t.Fatalf("summary overpaid count = %d, want 1", got)
	}
}

func TestDashboardFiltersAndSummaryStayStable(t *testing.T) {
	f := newDashboardFixture(t)
	ctx := context.Background()
	base, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}

	filtered, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{
		LeaseStates: []string{model.LeaseStateExpired},
	})
	if err != nil {
		t.Fatalf("filtered dashboard: %v", err)
	}
	if filtered.Total != 2 {
		t.Fatalf("expired filter total = %d, want 2", filtered.Total)
	}
	for _, item := range filtered.Items {
		if item.LeaseState != model.LeaseStateExpired {
			t.Fatalf("leasing filter leaked %q", item.LeaseState)
		}
	}
	// 选中租期维度不改变任何汇总卡（DASH-2/S5.1）。
	if filtered.Summary.LeaseCounts["expired"] != base.Summary.LeaseCounts["expired"] ||
		filtered.Summary.PaymentCounts["paid"] != base.Summary.PaymentCounts["paid"] ||
		filtered.Summary.Amounts.Receivable != base.Summary.Amounts.Receivable {
		t.Fatalf("summary moved under a filter: %+v vs %+v", filtered.Summary, base.Summary)
	}

	combo, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{
		LeaseStates:   []string{model.LeaseStateExpired, model.LeaseStateTerminated},
		PaymentStates: []string{model.PaymentStateUnpaid, model.PaymentStatePartial},
		Actions:       []string{model.PerformanceActionRenewAndCollect, model.PerformanceActionCollect},
	})
	if err != nil {
		t.Fatalf("combo dashboard: %v", err)
	}
	// 「已到期仍欠款」快捷预设：已到期+部分收（1）与已终止+未收（1）。
	if combo.Total != 2 {
		t.Fatalf("overdue-unpaid preset total = %d, want 2", combo.Total)
	}

	// 待办轴单独窄化（E1）：只选「待续签+待收款」时列表只剩已到期+部分收
	// 那一条；空过滤下 actions 是唯一设了值的轴，结论不会再被其它轴掩盖。
	actions, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{
		Actions: []string{model.PerformanceActionRenewAndCollect},
	})
	if err != nil {
		t.Fatalf("actions dashboard: %v", err)
	}
	if actions.Total != 1 || len(actions.Items) != 1 || actions.Items[0].Contract.ID != f.expiredPartial.ID {
		t.Fatalf("actions filter total = %d, want 1 (expiredPartial)", actions.Total)
	}

	// 年度范围窄化（E3）：fixture 合同都在 2026，2025 查不到任何行。
	year2025, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{Year: 2025})
	if err != nil {
		t.Fatalf("year 2025 dashboard: %v", err)
	}
	if year2025.Total != 0 {
		t.Fatalf("year 2025 total = %d, want 0", year2025.Total)
	}
	year2026, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{Year: 2026})
	if err != nil {
		t.Fatalf("year 2026 dashboard: %v", err)
	}
	if year2026.Total != base.Total {
		t.Fatalf("year 2026 total = %d, want %d (all fixture contracts)", year2026.Total, base.Total)
	}

	keyword, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{Query: "已到期"})
	if err != nil {
		t.Fatalf("keyword dashboard: %v", err)
	}
	if keyword.Total != 2 {
		t.Fatalf("keyword total = %d, want 2", keyword.Total)
	}
}

func TestDashboardSortingAndPagination(t *testing.T) {
	f := newDashboardFixture(t)
	ctx := context.Background()
	list, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	wantOrder := []string{
		f.expiredPartial.ID, // 待续签+待收款（最紧急）
		f.expiredPaid.ID,    // 待续签（逾期 -20 先于其它）
		f.expiringSome.ID,   // 待收款：+5
		f.thresholdEdge.ID,  // 待收款：+30
		f.afterThreshold.ID, // 待收款：+31
		f.terminatedDebt.ID, // 待收款：已终止无倒计时排在有倒计时之后
		f.expiringPaid.ID,   // 无待办：+10
		f.performingPaid.ID, // 无待办：+40
	}
	if len(list.Items) != len(wantOrder) {
		t.Fatalf("items = %d, want %d", len(list.Items), len(wantOrder))
	}
	for i, want := range wantOrder {
		if list.Items[i].Contract.ID != want {
			t.Fatalf("order[%d] = %q (%s), want %q", i, list.Items[i].Contract.Title,
				list.Items[i].Contract.ID, want)
		}
	}

	page, err := f.svc.DashboardContracts(ctx, model.PerformanceFilter{Limit: 2, Offset: 1})
	if err != nil {
		t.Fatalf("paged dashboard: %v", err)
	}
	if page.Total != 8 || page.Limit != 2 || page.Offset != 1 || len(page.Items) != 2 {
		t.Fatalf("page = total %d limit %d offset %d items %d", page.Total, page.Limit, page.Offset, len(page.Items))
	}
	if page.Items[0].Contract.ID != f.expiredPaid.ID || page.Items[1].Contract.ID != f.expiringSome.ID {
		t.Fatalf("page items = %s / %s", page.Items[0].Contract.Title, page.Items[1].Contract.Title)
	}
}

func TestDashboardRejectsInvalidStates(t *testing.T) {
	f := newDashboardFixture(t)
	ctx := context.Background()
	cases := []model.PerformanceFilter{
		{LeaseStates: []string{"bogus"}},
		{PaymentStates: []string{"bogus"}},
		{Actions: []string{"bogus"}},
	}
	for _, filter := range cases {
		if _, err := f.svc.DashboardContracts(ctx, filter); businessCode(t, err) != "invalid_filter" {
			t.Fatalf("filter %+v err = %v, want invalid_filter", filter, err)
		}
	}
}

func TestDashboardRentedMonthlyRentAndAssetNames(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "资产看板租户")
	a1 := saveRentAsset(t, svc, "看板资产 501", model.RentSchemeNaturalMonth, 3000, 0, 0)
	a2 := saveRentAsset(t, svc, "看板资产 502", model.RentSchemeDailyToMonth, 0, 100, 0)
	a3 := saveRentAsset(t, svc, "看板资产 503", model.RentSchemeAnnualAverage, 0, 200, 12000)
	contract, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "看板资产合同", PartyBID: party.ID, Status: "生效",
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{
			{AssetID: a1.ID}, {AssetID: a2.ID}, {AssetID: a3.ID},
		},
	})
	if err != nil {
		t.Fatalf("save contract: %v", err)
	}
	list, err := svc.DashboardContracts(ctx, model.PerformanceFilter{})
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	items := perfItemsByID(t, list)
	item := items[contract.ID]
	wantNames := []string{"看板资产 501", "看板资产 502", "看板资产 503"}
	if len(item.AssetNames) != len(wantNames) {
		t.Fatalf("asset names = %v", item.AssetNames)
	}
	for i, want := range wantNames {
		if item.AssetNames[i] != want {
			t.Fatalf("asset names[%d] = %q, want %q", i, item.AssetNames[i], want)
		}
	}
	// 在租资产月租金合计（ASSETVIEW-2 口径）：
	// A 月租 3000 + B 日租 × 当月天数 + C 年租 ÷ 12。
	now := time.Now().UTC()
	days := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	want := 3000 + 100*float64(days) + 12000/12
	if got := list.Summary.Amounts.RentedMonthlyRent; got != want {
		t.Fatalf("rented monthly rent = %v, want %v", got, want)
	}
}
