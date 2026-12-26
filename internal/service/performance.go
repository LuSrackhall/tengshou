package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// 履约/收款看板（S5 / REQ-009 DASH-1～DASH-7）。
//
// 取数：按 year/q 取候选合同（只含 active/terminated，归档与草稿不进看板），
// 批量聚合收款摘要与资产/租户名称，再在 Go 里派生三维状态。汇总卡在轴过滤
// 之前按 year/q 范围计算：勾选某一维度的 chips 不会改变其它维度的卡片。
// 排序按待办紧急度（待续签+待收款 > 待收款/待续签 > 无），同组内已到期天数
// 多的优先、即将到期天数少的优先，再按合同号。

// maxDashboardCandidates bounds the candidate scan; a local dataset that
// exceeds it should be narrowed with the year filter (S5.1).
const maxDashboardCandidates = 5000

var validLeaseStates = map[string]bool{
	model.LeaseStatePerforming: true,
	model.LeaseStateExpiring:   true,
	model.LeaseStateExpired:    true,
	model.LeaseStateTerminated: true,
}

var validPerformancePaymentStates = map[string]bool{
	model.PaymentStateUnpaid:   true,
	model.PaymentStatePartial:  true,
	model.PaymentStatePaid:     true,
	model.PaymentStateOverpaid: true,
}

var validPerformanceActions = map[string]bool{
	model.PerformanceActionCollect:         true,
	model.PerformanceActionRenew:           true,
	model.PerformanceActionRenewAndCollect: true,
	model.PerformanceActionNone:            true,
}

// DashboardContracts is the read surface of the performance dashboard.
func (s *Service) DashboardContracts(ctx context.Context, f model.PerformanceFilter) (model.PerformanceList, error) {
	if err := validatePerformanceFilter(f); err != nil {
		return model.PerformanceList{}, err
	}
	f.Normalize()

	candidates, err := s.dashboardCandidates(ctx, f)
	if err != nil {
		return model.PerformanceList{}, err
	}
	ids := make([]string, 0, len(candidates))
	partyIDs := make([]string, 0, len(candidates))
	for _, contract := range candidates {
		ids = append(ids, contract.ID)
		partyIDs = append(partyIDs, contract.PartyBID)
	}
	now := s.now()
	asOf, err := time.ParseInLocation("2006-01-02", model.BusinessDate(now), time.Local)
	if err != nil {
		return model.PerformanceList{}, fmt.Errorf("解析看板日期: %w", err)
	}
	monthStart := firstOfMonth(asOf).Format(billingDateLayout)
	monthEnd := lastOfMonth(asOf).Format(billingDateLayout)
	monthReceivedCents, err := s.rd.PaymentRentNetForContractsBetween(ctx, candidates, monthStart, monthEnd)
	if err != nil {
		return model.PerformanceList{}, fmt.Errorf("统计本月实收: %w", err)
	}
	summaries, err := s.paymentSummariesForContracts(ctx, candidates, asOf)
	if err != nil {
		return model.PerformanceList{}, fmt.Errorf("统计看板收款: %w", err)
	}
	assetNames, err := s.rd.ContractAssetNamesForContracts(ctx, ids)
	if err != nil {
		return model.PerformanceList{}, fmt.Errorf("读取看板资产: %w", err)
	}
	partyNames, err := s.rd.PartyNamesByIDs(ctx, partyIDs)
	if err != nil {
		return model.PerformanceList{}, fmt.Errorf("读取看板租户: %w", err)
	}

	items := make([]model.ContractPerformance, 0, len(candidates))
	for _, contract := range candidates {
		summary := summaries[contract.ID]
		leaseState := deriveLeaseState(contract, f.ThresholdDays)
		names := assetNames[contract.ID]
		if names == nil {
			names = []string{}
		}
		items = append(items, model.ContractPerformance{
			Contract:       contract,
			TenantName:     partyNames[contract.PartyBID],
			AssetNames:     names,
			LeaseState:     leaseState,
			PaymentState:   summary.State,
			ActionState:    deriveActionState(leaseState, summary.Outstanding),
			PaymentSummary: summary,
		})
	}

	summary := newPerformanceSummary()
	for _, item := range items {
		summary.LeaseCounts[item.LeaseState]++
		summary.PaymentCounts[item.PaymentState]++
		summary.ActionCounts[item.ActionState]++
		summary.Amounts.Receivable += item.PaymentSummary.Receivable
		summary.Amounts.DueReceivable += item.PaymentSummary.DueReceivable
		summary.Amounts.Received += item.PaymentSummary.RentReceived
		summary.Amounts.Outstanding += item.PaymentSummary.Outstanding
		summary.Amounts.Prepaid += item.PaymentSummary.Prepaid
		summary.Amounts.DepositReceived += item.PaymentSummary.DepositReceived
	}
	summary.Amounts.Receivable = roundMoney(summary.Amounts.Receivable)
	summary.Amounts.DueReceivable = roundMoney(summary.Amounts.DueReceivable)
	summary.Amounts.Received = roundMoney(summary.Amounts.Received)
	summary.Amounts.Outstanding = roundMoney(summary.Amounts.Outstanding)
	summary.Amounts.Prepaid = roundMoney(summary.Amounts.Prepaid)
	summary.Amounts.DepositReceived = roundMoney(summary.Amounts.DepositReceived)
	summary.Amounts.MonthReceived = roundMoney(float64(monthReceivedCents) / 100)
	summary.Amounts.RentedMonthlyRent, err = s.rentedAssetMonthlyRent(ctx, asOf)
	if err != nil {
		return model.PerformanceList{}, err
	}

	filtered := make([]model.ContractPerformance, 0, len(items))
	for _, item := range items {
		if !matchesPerformanceFilter(item, f) {
			continue
		}
		filtered = append(filtered, item)
	}
	sortPerformanceItems(filtered)

	total := len(filtered)
	start, end := f.Offset, f.Offset+f.Limit
	if start > total {
		start = total
	}
	if end > total {
		end = total
	}
	return model.PerformanceList{
		Items:   filtered[start:end],
		Total:   total,
		Limit:   f.Limit,
		Offset:  f.Offset,
		Summary: summary,
	}, nil
}

// dashboardCandidates loads the active and terminated contracts matching the
// year/q scope, capped at maxDashboardCandidates rows.
func (s *Service) dashboardCandidates(ctx context.Context, f model.PerformanceFilter) ([]model.Contract, error) {
	out := []model.Contract{}
	for _, status := range []string{model.ContractActive, model.ContractTerminated} {
		for offset := 0; len(out) < maxDashboardCandidates; offset += 500 {
			page, err := s.rd.ListContracts(ctx, model.ListFilter{
				Year: f.Year, Query: f.Query, Status: status, Limit: 500, Offset: offset,
			})
			if err != nil {
				return nil, fmt.Errorf("读取看板合同: %w", err)
			}
			out = append(out, page.Items...)
			if len(page.Items) == 0 || offset+len(page.Items) >= page.Total {
				break
			}
		}
		if len(out) >= maxDashboardCandidates {
			out = out[:maxDashboardCandidates]
			break
		}
	}
	return out, nil
}

// rentedAssetMonthlyRent totals the current monthly rent of every rented
// asset, folding each rent scheme to a monthly equivalent with the S3
// ASSETVIEW-2口径: 标准月租按月租、日租折月按日租 × 当月实际天数、年租平摊
// 按年租 ÷ 12。It is a property of the asset archive, not of the filtered
// contracts.
func (s *Service) rentedAssetMonthlyRent(ctx context.Context, asOf time.Time) (float64, error) {
	assets, err := pageAll(func(offset int) (model.List[model.Asset], error) {
		return s.rd.ListAssets(ctx, model.ListFilter{
			LeaseStatus: model.LeaseStatusRented, Limit: 500, Offset: offset,
		})
	})
	if err != nil {
		return 0, fmt.Errorf("统计在租资产月租金: %w", err)
	}
	days := time.Date(asOf.Year(), asOf.Month()+1, 0, 0, 0, 0, 0, time.Local).Day()
	total := 0.0
	for _, asset := range assets {
		switch asset.RentScheme {
		case model.RentSchemeDailyToMonth:
			total += asset.DailyRent * float64(days)
		case model.RentSchemeAnnualAverage:
			total += asset.AnnualRent / 12
		default:
			total += asset.MonthlyRent
		}
	}
	return roundMoney(total), nil
}

// deriveLeaseState labels one candidate on the lease axis (DASH-7). Today
// itself and the threshold day both count as 即将到期; expiry never changes
// the stored status (D4). The countdown is the one the store reader already
// derived on the row (COUNT-1), so the badge can never disagree with the
// days_remaining column.
func deriveLeaseState(contract model.Contract, thresholdDays int) string {
	if contract.Status != model.ContractActive {
		return model.LeaseStateTerminated
	}
	days := contract.DaysRemaining
	if days == nil {
		return model.LeaseStatePerforming
	}
	switch {
	case *days < 0:
		return model.LeaseStateExpired
	case *days <= thresholdDays:
		return model.LeaseStateExpiring
	default:
		return model.LeaseStatePerforming
	}
}

// deriveActionState folds the lease and payment axes into the催办 dimension
// (DASH-7): collect = 欠款 > 0 (including terminated rows), renew = active
// and already past its lease end; both at once is renew_and_collect.
func deriveActionState(leaseState string, outstanding float64) string {
	collect := outstanding > 0
	renew := leaseState == model.LeaseStateExpired
	switch {
	case collect && renew:
		return model.PerformanceActionRenewAndCollect
	case collect:
		return model.PerformanceActionCollect
	case renew:
		return model.PerformanceActionRenew
	default:
		return model.PerformanceActionNone
	}
}

func newPerformanceSummary() model.PerformanceSummary {
	leaseCounts := map[string]int{}
	for state := range validLeaseStates {
		leaseCounts[state] = 0
	}
	paymentCounts := map[string]int{}
	for state := range validPerformancePaymentStates {
		paymentCounts[state] = 0
	}
	actionCounts := map[string]int{}
	for action := range validPerformanceActions {
		actionCounts[action] = 0
	}
	return model.PerformanceSummary{
		LeaseCounts:   leaseCounts,
		PaymentCounts: paymentCounts,
		ActionCounts:  actionCounts,
	}
}

func validatePerformanceFilter(f model.PerformanceFilter) error {
	for _, state := range f.LeaseStates {
		if !validLeaseStates[state] {
			return business("invalid_filter", "非法的租期状态：%s", state)
		}
	}
	for _, state := range f.PaymentStates {
		if !validPerformancePaymentStates[state] {
			return business("invalid_filter", "非法的收款状态：%s", state)
		}
	}
	for _, action := range f.Actions {
		if !validPerformanceActions[action] {
			return business("invalid_filter", "非法的待办状态：%s", action)
		}
	}
	return nil
}

func matchesPerformanceFilter(item model.ContractPerformance, f model.PerformanceFilter) bool {
	return axisAllows(f.LeaseStates, item.LeaseState) &&
		axisAllows(f.PaymentStates, item.PaymentState) &&
		axisAllows(f.Actions, item.ActionState)
}

// axisAllows treats an empty selection as "no restriction".
func axisAllows(selected []string, value string) bool {
	if len(selected) == 0 {
		return true
	}
	for _, item := range selected {
		if item == value {
			return true
		}
	}
	return false
}

// actionRank orders the催办 axis: renew_and_collect first, then the single
// reminders, then nothing to do.
var actionRank = map[string]int{
	model.PerformanceActionRenewAndCollect: 0,
	model.PerformanceActionCollect:         1,
	model.PerformanceActionRenew:           1,
	model.PerformanceActionNone:            2,
}

// sortPerformanceItems orders rows by action urgency, then by countdown
// (most overdue first, soonest expiry first; rows without a countdown after
// rows with one), then by contract number.
func sortPerformanceItems(items []model.ContractPerformance) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if rankA, rankB := actionRank[a.ActionState], actionRank[b.ActionState]; rankA != rankB {
			return rankA < rankB
		}
		daysA, daysB := a.Contract.DaysRemaining, b.Contract.DaysRemaining
		switch {
		case daysA != nil && daysB != nil:
			if *daysA != *daysB {
				return *daysA < *daysB
			}
		case daysA != nil:
			return true
		case daysB != nil:
			return false
		}
		if a.Contract.ContractNo != b.Contract.ContractNo {
			return a.Contract.ContractNo < b.Contract.ContractNo
		}
		return a.Contract.ID < b.Contract.ID
	})
}

func roundMoney(value float64) float64 { return math.Round(value*100) / 100 }
