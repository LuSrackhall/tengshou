package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// 收款摘要的「到期应收」口径（receivables-due-basis）：自动计价合同按
// 自然月收款期、每期期初到期，用计价引擎重算「起租日 → 截至今日已经
// 开始的最后自然月月末（不晚于到期日）」的应收；手工合同、历史合同与
// 终止合同沿用合同应收（终止合同为结算应收）。欠款只看到期部分，预收是
// 租金净收超过到期但未超过合同的部分。

// dueReceivableCents derives the due receivable in cents at asOf. Every
// fallback keeps legacy data on the contract receivable: termination
// (settlement is due in full), non-active status, manual pricing, missing
// asset snapshots and an invalid lease period.
func dueReceivableCents(contract model.Contract, assets []model.ContractAsset, asOf time.Time) (int64, error) {
	receivableCents := model.ContractReceivableCents(contract)
	if contract.TerminationReceivable != nil || contract.Status != model.ContractActive {
		return receivableCents, nil
	}
	if contract.PricingMode != model.PricingModeAssets || len(assets) == 0 {
		return receivableCents, nil
	}
	leaseStart, ok := parseContractDate(contract.LeaseStart)
	if !ok {
		return receivableCents, nil
	}
	leaseEnd, ok := parseContractDate(contract.LeaseEnd)
	if !ok || leaseEnd.Before(leaseStart) {
		return receivableCents, nil
	}
	asOfDate := time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, time.UTC)
	if asOfDate.Before(leaseStart) {
		return 0, nil
	}
	billEnd := leaseEnd
	if asOfDate.Before(leaseEnd) {
		billEnd = lastOfMonth(asOfDate)
		if billEnd.After(leaseEnd) {
			billEnd = leaseEnd
		}
	}
	billings, err := BillAssets(snapshotBillingAssets(assets),
		leaseStart.Format(billingDateLayout), billEnd.Format(billingDateLayout))
	if err != nil {
		return 0, err
	}
	var sum int64
	for _, billing := range billings {
		sum += billing.AmountCents
	}
	if sum > receivableCents {
		sum = receivableCents
	}
	return sum, nil
}

func parseContractDate(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	date, err := time.Parse(billingDateLayout, value)
	if err != nil {
		return time.Time{}, false
	}
	return date, true
}

// paymentSummaryForContract derives one contract's collection summary from
// its loaded asset snapshots and payment totals.
func (s *Service) paymentSummaryForContract(ctx context.Context, contract model.Contract, asOf time.Time) (model.PaymentSummary, error) {
	rentCents, depositCents, err := s.rd.PaymentTotalsForContract(ctx, contract.ID)
	if err != nil {
		return model.PaymentSummary{}, err
	}
	dueCents, err := dueReceivableCents(contract, contract.Assets, asOf)
	if err != nil {
		return model.PaymentSummary{}, fmt.Errorf("计算到期应收: %w", err)
	}
	return model.NewPaymentSummary(model.ContractReceivableCents(contract), dueCents, rentCents, depositCents), nil
}

// paymentSummariesForContracts batch-derives summaries without an N+1: one
// payment aggregation and one asset snapshot query for the whole candidate
// set.
func (s *Service) paymentSummariesForContracts(ctx context.Context, contracts []model.Contract, asOf time.Time) (map[string]model.PaymentSummary, error) {
	out := make(map[string]model.PaymentSummary, len(contracts))
	if len(contracts) == 0 {
		return out, nil
	}
	totals, err := s.rd.PaymentTotalsForContracts(ctx, contracts)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(contracts))
	for _, contract := range contracts {
		ids = append(ids, contract.ID)
	}
	assetsByContract, err := s.rd.ListContractAssetsForContracts(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, contract := range contracts {
		assets := contract.Assets
		if len(assets) == 0 {
			assets = assetsByContract[contract.ID]
		}
		dueCents, err := dueReceivableCents(contract, assets, asOf)
		if err != nil {
			return nil, fmt.Errorf("计算合同 %s 的到期应收: %w", contract.ID, err)
		}
		total := totals[contract.ID]
		out[contract.ID] = model.NewPaymentSummary(model.ContractReceivableCents(contract),
			dueCents, total.Rent, total.Deposit)
	}
	return out, nil
}

// ContractDetail returns one contract detail with the payment summary derived
// by the service (the store fills the receipt list but not the summary).
func (s *Service) ContractDetail(ctx context.Context, id string) (model.ContractDetail, error) {
	detail, err := s.rd.GetContractDetail(ctx, id)
	if err != nil {
		return model.ContractDetail{}, err
	}
	summary, err := s.paymentSummaryForContract(ctx, detail.Contract, s.now().UTC())
	if err != nil {
		return model.ContractDetail{}, fmt.Errorf("读取合同收款摘要: %w", err)
	}
	detail.PaymentSummary = summary
	return detail, nil
}
