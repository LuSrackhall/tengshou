package service

import (
	"math"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func TestAssetSnapshotRatePrefill(t *testing.T) {
	asset := func(scheme string, monthly, daily, annual float64) model.ContractAsset {
		return model.ContractAsset{RentScheme: scheme, MonthlyRent: monthly, DailyRent: daily, AnnualRent: annual}
	}
	for _, tc := range []struct {
		name   string
		assets []model.ContractAsset
		want   contractRatePrefillResult
	}{
		{
			name:   "nil assets has no source",
			assets: nil,
			want:   contractRatePrefillResult{},
		},
		{
			name:   "empty assets has no source",
			assets: []model.ContractAsset{},
			want:   contractRatePrefillResult{},
		},
		{
			name:   "natural_month sums exact monthly rent",
			assets: []model.ContractAsset{asset(model.RentSchemeNaturalMonth, 1000, 0, 0)},
			want:   contractRatePrefillResult{Cents: 100000, Found: true, State: PrefillStateAssetsMonthly},
		},
		{
			name: "empty scheme defaults to natural_month",
			assets: []model.ContractAsset{
				asset("", 1000, 0, 0),
				asset(model.RentSchemeNaturalMonth, 1200, 0, 0),
			},
			want: contractRatePrefillResult{Cents: 220000, Found: true, State: PrefillStateAssetsMonthly},
		},
		{
			name: "natural_month plus annual_average is estimated",
			assets: []model.ContractAsset{
				asset(model.RentSchemeNaturalMonth, 1000, 0, 0),
				asset(model.RentSchemeAnnualAverage, 0, 100, 12000),
			},
			want: contractRatePrefillResult{Cents: 200000, Found: true, State: PrefillStateAssetsEstimated},
		},
		{
			name: "annual_average only needs annual rent",
			assets: []model.ContractAsset{
				asset(model.RentSchemeAnnualAverage, 0, 0, 36000),
			},
			want: contractRatePrefillResult{Cents: 300000, Found: true, State: PrefillStateAssetsEstimated},
		},
		{
			name: "annual rent rounds half up to cents",
			assets: []model.ContractAsset{
				asset(model.RentSchemeAnnualAverage, 0, 100, 12.01),
			},
			want: contractRatePrefillResult{Cents: 100, Found: true, State: PrefillStateAssetsEstimated},
		},
		{
			name:   "daily_to_month is unconvertible",
			assets: []model.ContractAsset{asset(model.RentSchemeDailyToMonth, 0, 100, 0)},
			want:   contractRatePrefillResult{State: PrefillStateAssetsUnconvertible},
		},
		{
			name: "mixed daily_to_month is unconvertible",
			assets: []model.ContractAsset{
				asset(model.RentSchemeNaturalMonth, 1000, 0, 0),
				asset(model.RentSchemeDailyToMonth, 0, 100, 0),
			},
			want: contractRatePrefillResult{State: PrefillStateAssetsUnconvertible},
		},
		{
			name:   "zero monthly rent is unconvertible",
			assets: []model.ContractAsset{asset(model.RentSchemeNaturalMonth, 0, 0, 0)},
			want:   contractRatePrefillResult{State: PrefillStateAssetsUnconvertible},
		},
		{
			name:   "NaN monthly rent is unconvertible",
			assets: []model.ContractAsset{asset(model.RentSchemeNaturalMonth, math.NaN(), 0, 0)},
			want:   contractRatePrefillResult{State: PrefillStateAssetsUnconvertible},
		},
		{
			name:   "Inf monthly rent is unconvertible",
			assets: []model.ContractAsset{asset(model.RentSchemeNaturalMonth, math.Inf(1), 0, 0)},
			want:   contractRatePrefillResult{State: PrefillStateAssetsUnconvertible},
		},
		{
			name:   "missing annual rent is unconvertible",
			assets: []model.ContractAsset{asset(model.RentSchemeAnnualAverage, 0, 100, 0)},
			want:   contractRatePrefillResult{State: PrefillStateAssetsUnconvertible},
		},
		{
			name:   "unknown scheme is unconvertible",
			assets: []model.ContractAsset{asset("weekly", 1000, 0, 0)},
			want:   contractRatePrefillResult{State: PrefillStateAssetsUnconvertible},
		},
		{
			name: "total rounding to zero is unconvertible",
			assets: []model.ContractAsset{
				asset(model.RentSchemeNaturalMonth, 0.001, 0, 0),
			},
			want: contractRatePrefillResult{State: PrefillStateAssetsUnconvertible},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := assetSnapshotRatePrefill(tc.assets); got != tc.want {
				t.Fatalf("assetSnapshotRatePrefill() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
