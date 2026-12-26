package service

// rate_cents 预填来源推导（issue #182）：合同级动态字段无命中且合同按资产
// 自动计价时，从 contract_assets 签约快照推导建议单价与 prefill_state。

import (
	"math"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// prefill_state 取值（ContractBillingView.PrefillState，空 = 无来源）。
const (
	// PrefillStateContractField 合同级动态字段命中（精确）。
	PrefillStateContractField = "contract_field"
	// PrefillStateAssetsMonthly 资产签约快照 natural_month 月租合计（精确）。
	PrefillStateAssetsMonthly = "assets_monthly"
	// PrefillStateAssetsEstimated 资产签约快照含 annual_average 年租平摊（估算/合计口径）。
	PrefillStateAssetsEstimated = "assets_estimated"
	// PrefillStateAssetsUnconvertible 有 assets 计价资产快照但无法折算为单一固定月租。
	PrefillStateAssetsUnconvertible = "assets_unconvertible"
)

// contractRatePrefillResult is the shared rate_cents prefill result: Cents and
// Found carry the suggestion, State records which source produced it.
type contractRatePrefillResult struct {
	Cents int64
	Found bool
	State string
}

// assetSnapshotRatePrefill derives one contract-level monthly rate from the
// signed contract_assets snapshots: natural_month sums exact monthly rent;
// annual_average adds roundHalfUp(annualCents/12) (estimated); any
// daily_to_month, unknown scheme, missing/invalid rent or non-positive total
// makes the whole contract unconvertible. Empty assets means no source.
func assetSnapshotRatePrefill(assets []model.ContractAsset) contractRatePrefillResult {
	if len(assets) == 0 {
		return contractRatePrefillResult{}
	}
	var total int64
	estimated := false
	for _, asset := range assets {
		scheme := asset.RentScheme
		if scheme == "" {
			scheme = model.RentSchemeNaturalMonth
		}
		switch scheme {
		case model.RentSchemeNaturalMonth:
			cents, ok := positiveRentCents(asset.MonthlyRent)
			if !ok {
				return contractRatePrefillResult{State: PrefillStateAssetsUnconvertible}
			}
			total += cents
		case model.RentSchemeAnnualAverage:
			cents, ok := positiveRentCents(asset.AnnualRent)
			if !ok {
				return contractRatePrefillResult{State: PrefillStateAssetsUnconvertible}
			}
			total += roundHalfUp(float64(cents) / 12)
			estimated = true
		default:
			// daily_to_month has no fixed monthly rent (days × daily_rent);
			// unknown schemes are rejected rather than guessed.
			return contractRatePrefillResult{State: PrefillStateAssetsUnconvertible}
		}
	}
	if total <= 0 {
		return contractRatePrefillResult{State: PrefillStateAssetsUnconvertible}
	}
	state := PrefillStateAssetsMonthly
	if estimated {
		state = PrefillStateAssetsEstimated
	}
	return contractRatePrefillResult{Cents: total, Found: true, State: state}
}

func positiveRentCents(v float64) (int64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	return MoneyToCents(v), true
}
