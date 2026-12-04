package service

// 计价引擎（S2 / requirements 4.2-4.5）：自然月口径、整年特例、头尾都算。
// 金额一律以「分」为整数计算，每个资产、每个自然月分段先四舍五入到分再
// 求和，杜绝浮点累加误差；对外仍以元（2 位小数）返回。
//
// 规则摘要：
//   - 计费区间是闭区间 [起租日, 结束日]，头尾都算；
//   - 正好 N 个整年（对年同月同日的前一天到期，闰日按月末钳制）才用整年
//     特例；非整年一律按自然月：完整自然月 1 个整月，残月按当月实际天数
//     折算（方案 A 用「月租 ÷ 当月天数」，方案 C 残月用日租）；
//   - 方案 B（日租折月）没有整月概念，按日租 × 实际天数；
//   - 计费规则只在本文件实现，前端只做展示（PRICE 口径唯一实现点）。

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

const billingDateLayout = "2006-01-02"

// BillingAsset is one asset's rent snapshot input to the billing engine. The
// service layer fills it from a contract snapshot (signed rent) or from the
// asset archive (draft preview), never from client-supplied amounts.
type BillingAsset struct {
	AssetID     string
	RentScheme  string
	MonthlyRent float64
	DailyRent   float64
	AnnualRent  float64
}

// AssetBilling is one asset's receivable over the billed interval.
type AssetBilling struct {
	AssetID     string
	AmountCents int64
	Amount      float64
}

// AssetBillingDetail is one asset's receivable plus a display-only breakdown:
// full natural months, billed partial days and a readable formula
// ("12 个月 × 3,000.00" / "1 个月 × 3,000.00 + 17/31 × 3,000.00"). The formula
// never participates in calculation; amounts come from the same walk as
// BillAssets.
type AssetBillingDetail struct {
	AssetBilling
	Months      int
	PartialDays int
	Formula     string
}

// MoneyToCents converts yuan to integer cents (round half away from zero).
func MoneyToCents(v float64) int64 { return int64(math.Round(v * 100)) }

// CentsToMoney converts integer cents back to yuan with 2 decimals.
func CentsToMoney(c int64) float64 { return float64(c) / 100 }

// BillAssets computes each asset's receivable over the inclusive interval
// [start, endInclusive] under its own rent scheme, and returns one entry per
// input asset in the same order. Malformed dates, an inverted interval and a
// scheme missing its required amount are business errors that name the asset.
func BillAssets(assets []BillingAsset, start, endInclusive string) ([]AssetBilling, error) {
	details, err := BillAssetsDetailed(assets, start, endInclusive)
	if err != nil {
		return nil, err
	}
	out := make([]AssetBilling, 0, len(details))
	for _, d := range details {
		out = append(out, d.AssetBilling)
	}
	return out, nil
}

// BillAssetsDetailed is BillAssets plus the per-asset display breakdown used
// by the price-preview API.
func BillAssetsDetailed(assets []BillingAsset, start, endInclusive string) ([]AssetBillingDetail, error) {
	startDate, err := parseBillingDate("起租日", start)
	if err != nil {
		return nil, err
	}
	endDate, err := parseBillingDate("结束日", endInclusive)
	if err != nil {
		return nil, err
	}
	if endDate.Before(startDate) {
		return nil, business("invalid_lease_period", "计费结束日 %s 早于起租日 %s",
			endDate.Format(billingDateLayout), startDate.Format(billingDateLayout))
	}
	out := make([]AssetBillingDetail, 0, len(assets))
	for _, a := range assets {
		detail, err := billAssetDetail(a, startDate, endDate)
		if err != nil {
			return nil, err
		}
		out = append(out, detail)
	}
	return out, nil
}

// fullTermEndInclusive returns the billing end of a naturally expiring
// contract: the lease end date itself (inclusive). An assets-priced contract
// must have a complete lease term, so a missing or malformed end date is an
// error here rather than a silent zero.
func fullTermEndInclusive(leaseEnd string) (string, error) {
	end, err := parseBillingDate("到期日", leaseEnd)
	if err != nil {
		return "", err
	}
	return end.Format(billingDateLayout), nil
}

// settlementEndInclusive returns the billing end for an early termination:
// the termination day (inclusive). A termination after the lease end settles
// the full term, so the lease end wins there (requirements 4.5).
func settlementEndInclusive(leaseEnd, terminatedOn string) (string, error) {
	end, err := parseBillingDate("到期日", leaseEnd)
	if err != nil {
		return "", err
	}
	term, err := parseBillingDate("终止日", terminatedOn)
	if err != nil {
		return "", err
	}
	if term.After(end) {
		return end.Format(billingDateLayout), nil
	}
	return term.Format(billingDateLayout), nil
}

func billAsset(a BillingAsset, start, end time.Time) (int64, error) {
	detail, err := billAssetDetail(a, start, end)
	if err != nil {
		return 0, err
	}
	return detail.AmountCents, nil
}

// billAssetDetail bills one asset and reports the display breakdown alongside
// the amount. Both come from the same segment walk so the formula can never
// disagree with the charged cents.
func billAssetDetail(a BillingAsset, start, end time.Time) (AssetBillingDetail, error) {
	scheme := a.RentScheme
	if scheme == "" {
		scheme = model.RentSchemeNaturalMonth
	}
	detail := AssetBillingDetail{AssetBilling: AssetBilling{AssetID: a.AssetID}}
	switch scheme {
	case model.RentSchemeNaturalMonth:
		monthly, err := requiredCents(a.MonthlyRent, a.AssetID, "月租金")
		if err != nil {
			return detail, err
		}
		if years, ok := wholeYearCount(start, end); ok {
			months := years * 12
			detail.Months = months
			detail.AmountCents = int64(months) * monthly
			detail.Formula = fmt.Sprintf("%d 个月 × %s", months, moneySpan(monthly))
		} else {
			parts := []string{}
			months := 0
			detail.AmountCents = eachMonthSegment(start, end, func(seg monthSegment) int64 {
				if seg.full {
					months++
					return monthly
				}
				detail.PartialDays += seg.days
				parts = append(parts, fmt.Sprintf("%d/%d × %s", seg.days, seg.daysInMonth, moneySpan(monthly)))
				return roundHalfUp(float64(monthly) * float64(seg.days) / float64(seg.daysInMonth))
			})
			detail.Months = months
			if months > 0 {
				parts = append([]string{fmt.Sprintf("%d 个月 × %s", months, moneySpan(monthly))}, parts...)
			}
			detail.Formula = strings.Join(parts, " + ")
		}
		detail.Amount = CentsToMoney(detail.AmountCents)
		return detail, nil
	case model.RentSchemeDailyToMonth:
		daily, err := requiredCents(a.DailyRent, a.AssetID, "日租金")
		if err != nil {
			return detail, err
		}
		days := daysInclusive(start, end)
		detail.PartialDays = days
		detail.AmountCents = daily * int64(days)
		detail.Amount = CentsToMoney(detail.AmountCents)
		detail.Formula = fmt.Sprintf("%d 天 × %s", days, moneySpan(daily))
		return detail, nil
	case model.RentSchemeAnnualAverage:
		annual, err := requiredCents(a.AnnualRent, a.AssetID, "年租金")
		if err != nil {
			return detail, err
		}
		daily, err := requiredCents(a.DailyRent, a.AssetID, "日租金")
		if err != nil {
			return detail, err
		}
		if years, ok := wholeYearCount(start, end); ok {
			detail.Months = years * 12
			detail.AmountCents = int64(years) * annual
			detail.Amount = CentsToMoney(detail.AmountCents)
			detail.Formula = fmt.Sprintf("%d 年 × %s", years, moneySpan(annual))
			return detail, nil
		}
		// 非整年：月租 = 年租 ÷ 12 四舍五入到分，残月按日租 × 天数。
		monthly := roundHalfUp(float64(annual) / 12)
		parts := []string{}
		months := 0
		detail.AmountCents = eachMonthSegment(start, end, func(seg monthSegment) int64 {
			if seg.full {
				months++
				return monthly
			}
			detail.PartialDays += seg.days
			parts = append(parts, fmt.Sprintf("%d 天 × %s", seg.days, moneySpan(daily)))
			return daily * int64(seg.days)
		})
		detail.Months = months
		if months > 0 {
			parts = append([]string{fmt.Sprintf("%d 个月 × %s", months, moneySpan(monthly))}, parts...)
		}
		detail.Amount = CentsToMoney(detail.AmountCents)
		detail.Formula = strings.Join(parts, " + ")
		return detail, nil
	default:
		return detail, business("invalid_pricing", "%s 的租金方案 %q 无效", billingAssetLabel(a.AssetID), a.RentScheme)
	}
}

// moneySpan renders cents as a plain two-decimal yuan string for formulas.
func moneySpan(cents int64) string {
	return formatMoneyValue(CentsToMoney(cents))
}

// monthSegment is one natural-month slice of the billed interval.
type monthSegment struct {
	full        bool // 完整自然月（1 日至月末）
	days        int  // 头尾都算的计费天数
	daysInMonth int  // 该自然月的实际天数
}

// eachMonthSegment splits [start, end] by natural months and sums the per-
// segment amount. Segments are walked from the first of the start month to
// the last of the end month, so a partial start or end month is billed with
// its own month length (requirements 4.3).
func eachMonthSegment(start, end time.Time, amount func(monthSegment) int64) int64 {
	total := int64(0)
	for cursor := firstOfMonth(start); !cursor.After(end); cursor = cursor.AddDate(0, 1, 0) {
		monthEnd := lastOfMonth(cursor)
		segStart := start
		if cursor.After(segStart) {
			segStart = cursor
		}
		segEnd := end
		if monthEnd.Before(segEnd) {
			segEnd = monthEnd
		}
		total += amount(monthSegment{
			full:        segStart.Equal(cursor) && segEnd.Equal(monthEnd),
			days:        daysInclusive(segStart, segEnd),
			daysInMonth: monthEnd.Day(),
		})
	}
	return total
}

// wholeYearCount reports whether [start, end] spans exactly N whole years
// (N >= 1): the end is the day before the same month/day N years later, with
// leap days clamped to the month end. Only whole years get the yearly special
// case; half years and quarters stay on the natural-month rule.
func wholeYearCount(start, end time.Time) (int, bool) {
	for n := 1; n <= end.Year()-start.Year()+1; n++ {
		if addYearsClamped(start, n).AddDate(0, 0, -1).Equal(end) {
			return n, true
		}
	}
	return 0, false
}

func addYearsClamped(t time.Time, years int) time.Time {
	year, month, day := t.Year()+years, t.Month(), t.Day()
	if last := lastOfMonth(time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)); day > last.Day() {
		day = last.Day()
	}
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func firstOfMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func lastOfMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
}

// daysInclusive counts billed days with both ends included.
func daysInclusive(start, end time.Time) int {
	return int(end.Sub(start)/(24*time.Hour)) + 1
}

func roundHalfUp(v float64) int64 {
	return int64(math.Round(v))
}

func requiredCents(v float64, assetID, label string) (int64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, business("invalid_pricing", "%s 缺少%s或金额无效（必须大于 0）", billingAssetLabel(assetID), label)
	}
	return MoneyToCents(v), nil
}

func billingAssetLabel(assetID string) string {
	if strings.TrimSpace(assetID) == "" {
		return "资产（未指定）"
	}
	return "资产「" + assetID + "」"
}

func parseBillingDate(label, value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, business("invalid_lease_period", "%s不能为空（自动计价需要完整租期）", label)
	}
	d, err := time.Parse(billingDateLayout, value)
	if err != nil {
		return time.Time{}, business("invalid_lease_period", "%s格式无效（需为 YYYY-MM-DD）：%s", label, value)
	}
	return d, nil
}
