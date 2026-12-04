package service_test

// 计价引擎测试：逐条覆盖 requirements 4.4 的全部计费示例（自然月口径、
// 整年特例、头尾都算），以及三种方案缺失金额、非法日期与舍入行为。

import (
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

func naturalMonthAsset(id string, monthly float64) service.BillingAsset {
	return service.BillingAsset{AssetID: id, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: monthly}
}

func dailyToMonthAsset(id string, daily float64) service.BillingAsset {
	return service.BillingAsset{AssetID: id, RentScheme: model.RentSchemeDailyToMonth, DailyRent: daily}
}

func annualAverageAsset(id string, annual, daily float64) service.BillingAsset {
	return service.BillingAsset{AssetID: id, RentScheme: model.RentSchemeAnnualAverage, AnnualRent: annual, DailyRent: daily}
}

func billOne(t *testing.T, a service.BillingAsset, start, end string) float64 {
	t.Helper()
	out, err := service.BillAssets([]service.BillingAsset{a}, start, end)
	if err != nil {
		t.Fatalf("BillAssets(%s, %s→%s): %v", a.AssetID, start, end, err)
	}
	if len(out) != 1 || out[0].AssetID != a.AssetID {
		t.Fatalf("billing output = %+v", out)
	}
	return out[0].Amount
}

func TestBillAssetsRequirements44Examples(t *testing.T) {
	cases := []struct {
		name       string
		asset      service.BillingAsset
		start, end string
		want       float64
	}{
		// 方案 A 标准月租
		{"A 整年（1 月 1 日起）", naturalMonthAsset("a", 1000), "2026-01-01", "2026-12-31", 12000},
		{"A 整年（年中起租）", naturalMonthAsset("a", 1000), "2026-01-15", "2027-01-14", 12000},
		{"A 1 月 31–2 月 28", naturalMonthAsset("a", 3100), "2026-01-31", "2026-02-28", 3200},
		{"A 1 月 15–2 月 14", naturalMonthAsset("a", 1000), "2026-01-15", "2026-02-14", 1048.39},
		{"A 1 月整月", naturalMonthAsset("a", 1000), "2026-01-01", "2026-01-31", 1000},
		{"A 2 月整月", naturalMonthAsset("a", 1000), "2026-02-01", "2026-02-28", 1000},
		{"A 1 月 15–3 月 31", naturalMonthAsset("a", 1000), "2026-01-15", "2026-03-31", 2548.39},
		{"A 1 月 15–3 月 14", naturalMonthAsset("a", 1000), "2026-01-15", "2026-03-14", 2000},
		{"A 跨自然月残段", naturalMonthAsset("a", 1000), "2026-01-15", "2026-02-10", 905.53},
		{"A 单日", naturalMonthAsset("a", 1000), "2026-01-15", "2026-01-15", 32.26},
		{"A 残月按当月实际天数（3100，17/31）", naturalMonthAsset("a", 3100), "2026-01-15", "2026-01-31", 1700},
		{"A 整年边界填成 1 月 1 日", naturalMonthAsset("a", 1000), "2026-01-01", "2027-01-01", 12032.26},
		{"A 闰日起租整年（钳制月末）", naturalMonthAsset("a", 1000), "2024-02-29", "2025-02-27", 12000},

		// 方案 B 日租折月
		{"B 跨月 27 天", dailyToMonthAsset("b", 150), "2026-01-15", "2026-02-10", 4050},
		{"B 整年 365 天", dailyToMonthAsset("b", 150), "2026-01-01", "2026-12-31", 54750},
		{"B 闰年 366 天", dailyToMonthAsset("b", 150), "2024-01-01", "2024-12-31", 54900},
		{"B 1 月整月 31 天", dailyToMonthAsset("b", 150), "2026-01-01", "2026-01-31", 4650},
		{"B 2 月整月 28 天", dailyToMonthAsset("b", 150), "2026-02-01", "2026-02-28", 4200},

		// 方案 C 年租平摊
		{"C 整年按年租", annualAverageAsset("c", 36000, 150), "2026-01-01", "2026-12-31", 36000},
		{"C 整年（年中起租）", annualAverageAsset("c", 36000, 150), "2026-01-15", "2027-01-14", 36000},
		{"C 非整年 月租 + 残月日租", annualAverageAsset("c", 36000, 150), "2026-01-15", "2026-03-14", 7650},
		{"C 整年边界填成 1 月 1 日", annualAverageAsset("c", 36000, 150), "2026-01-01", "2027-01-01", 36150},
		{"C 2 月整月", annualAverageAsset("c", 36000, 150), "2026-02-01", "2026-02-28", 3000},
		{"C 残月按日租（1 月 31–2 月 28）", annualAverageAsset("c", 36000, 150), "2026-01-31", "2026-02-28", 3150},
		{"C 跨月 27 天", annualAverageAsset("c", 36000, 150), "2026-01-15", "2026-02-10", 4050},
		{"C 年租除不尽按分舍入", annualAverageAsset("c", 10000, 150), "2026-02-01", "2026-02-28", 833.33},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := billOne(t, tc.asset, tc.start, tc.end); got != tc.want {
				t.Fatalf("amount = %.2f, want %.2f", got, tc.want)
			}
		})
	}
}

// TestBillAssetsMixedSchemes covers the "混合资产" example: one contract can
// mix the three schemes and the contract amount is the sum of the assets.
func TestBillAssetsMixedSchemes(t *testing.T) {
	assets := []service.BillingAsset{
		naturalMonthAsset("a", 1000),
		dailyToMonthAsset("b", 150),
		annualAverageAsset("c", 36000, 150),
	}
	out, err := service.BillAssets(assets, "2026-01-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 {
		t.Fatalf("outputs = %+v", out)
	}
	want := map[string]float64{"a": 12000, "b": 54750, "c": 36000}
	total := 0.0
	for _, item := range out {
		if item.Amount != want[item.AssetID] {
			t.Fatalf("%s amount = %.2f, want %.2f", item.AssetID, item.Amount, want[item.AssetID])
		}
		if item.AmountCents != service.MoneyToCents(item.Amount) {
			t.Fatalf("%s cents = %d, amount = %.2f", item.AssetID, item.AmountCents, item.Amount)
		}
		total += item.Amount
	}
	if total != 102750 {
		t.Fatalf("contract total = %.2f, want 102750.00", total)
	}

	// 空资产列表不是错误（手工计价合同走不到这里，但 API 形状要求）
	empty, err := service.BillAssets(nil, "2026-01-01", "2026-12-31")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty assets = %+v, err = %v", empty, err)
	}
}

func TestBillAssetsErrors(t *testing.T) {
	cases := []struct {
		name   string
		assets []service.BillingAsset
		start  string
		end    string
		code   string
		msgHas string
	}{
		{"结束日早于起租日", []service.BillingAsset{naturalMonthAsset("a", 1000)}, "2026-02-01", "2026-01-31", "invalid_lease_period", "早于起租日"},
		{"起租日为空", []service.BillingAsset{naturalMonthAsset("a", 1000)}, "", "2026-01-31", "invalid_lease_period", "起租日"},
		{"日期格式非法", []service.BillingAsset{naturalMonthAsset("a", 1000)}, "2026-01-01", "2026-13-01", "invalid_lease_period", "格式无效"},
		{"标准月租缺月租金", []service.BillingAsset{naturalMonthAsset("ast_missing", 0)}, "2026-01-01", "2026-01-31", "invalid_pricing", "ast_missing"},
		{"日租折月缺日租金", []service.BillingAsset{dailyToMonthAsset("b", 0)}, "2026-01-01", "2026-01-31", "invalid_pricing", "日租金"},
		{"年租平摊缺年租金", []service.BillingAsset{annualAverageAsset("c", 0, 150)}, "2026-01-01", "2026-01-31", "invalid_pricing", "年租金"},
		{"年租平摊缺日租金", []service.BillingAsset{annualAverageAsset("c", 36000, 0)}, "2026-01-01", "2026-01-31", "invalid_pricing", "日租金"},
		{"未知方案", []service.BillingAsset{{AssetID: "x", RentScheme: "weekly", MonthlyRent: 100}}, "2026-01-01", "2026-01-31", "invalid_pricing", "weekly"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.BillAssets(tc.assets, tc.start, tc.end)
			if err == nil {
				t.Fatal("want error")
			}
			if code := businessCode(t, err); code != tc.code {
				t.Fatalf("code = %q, want %q", code, tc.code)
			}
			if !strings.Contains(err.Error(), tc.msgHas) {
				t.Fatalf("message %q does not mention %q", err.Error(), tc.msgHas)
			}
		})
	}
}

func TestMoneyCentsConversions(t *testing.T) {
	toCents := []struct {
		yuan  float64
		cents int64
	}{
		{0, 0},
		{0.01, 1},
		{1000, 100000},
		{1234.56, 123456},
		{548.39, 54839},
		{0.005, 1}, // 四舍五入（half away from zero）
		{-0.005, -1},
	}
	for _, tc := range toCents {
		if got := service.MoneyToCents(tc.yuan); got != tc.cents {
			t.Fatalf("MoneyToCents(%v) = %d, want %d", tc.yuan, got, tc.cents)
		}
	}
	// 反向转换只对整分金额成立（0.005 元本身不是合法记账金额）。
	toMoney := []struct {
		cents int64
		yuan  float64
	}{
		{0, 0},
		{1, 0.01},
		{100000, 1000},
		{123456, 1234.56},
		{54839, 548.39},
		{-100, -1},
	}
	for _, tc := range toMoney {
		if got := service.CentsToMoney(tc.cents); got != tc.yuan {
			t.Fatalf("CentsToMoney(%d) = %v, want %v", tc.cents, got, tc.yuan)
		}
	}
}
