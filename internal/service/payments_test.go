package service_test

// S4 收款与收据服务测试（requirements 第 6 节 S4 / implementation-plan
// S4.1-S4.3）：收据号本册连续、作废不复用、跨年不重置、写满换本与位数
// 扩展；退款上限/同合同/同科目/原收据未作废；作废关联限制；租金净额状态
// 与分精度；结算预览与终止结果一致；有收款记录的合同不能删除。

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func mustPayment(t *testing.T, svc *service.Service, in service.PaymentInput) model.Payment {
	t.Helper()
	payment, err := svc.SavePayment(context.Background(), in)
	if err != nil {
		t.Fatalf("save payment %+v: %v", in, err)
	}
	return payment
}

// paymentFieldErrors returns the set of field keys of a validation error.
func paymentFieldErrors(t *testing.T, err error) map[string]bool {
	t.Helper()
	var validation *service.ValidationErrors
	if !errors.As(err, &validation) {
		t.Fatalf("want validation errors, got %v", err)
	}
	fields := map[string]bool{}
	for _, item := range validation.Items {
		fields[item.Field] = true
	}
	return fields
}

func closeEnough(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// TestPaymentReceiptNumbering covers PAY-2: the server numbers receipts
// SJ-01-000001 continuously, never resets on the new year, keeps a voided
// number and never reuses it.
func TestPaymentReceiptNumbering(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "编号租户")
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "编号合同", PartyBID: party.ID, Amount: 1200, Status: "生效",
	})

	first := mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Direction: "in", Category: "rent",
		PaidOn: "2025-12-31", Amount: 300, Method: "现金",
	})
	if first.ReceiptNo != "SJ-01-000001" {
		t.Fatalf("first receipt = %q", first.ReceiptNo)
	}
	// 跨年继续本册：2026 年第一张紧接着 2025 年的序号，不重置。
	second := mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Direction: "in", Category: "rent",
		PaidOn: "2026-01-01", Amount: 200,
	})
	if second.ReceiptNo != "SJ-01-000002" {
		t.Fatalf("second receipt = %q", second.ReceiptNo)
	}

	voided, err := svc.VoidPayment(ctx, second.ID, "录入错误")
	if err != nil {
		t.Fatalf("void payment: %v", err)
	}
	if !voided.Voided || voided.VoidedLabel != "作废" || voided.VoidNote != "录入错误" ||
		voided.ReceiptNo != "SJ-01-000002" {
		t.Fatalf("voided payment = %+v", voided)
	}
	// 作废保留号码，号码不复用：下一张是 000003。
	third := mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Direction: "in", Category: "rent",
		PaidOn: "2026-01-02", Amount: 100,
	})
	if third.ReceiptNo != "SJ-01-000003" {
		t.Fatalf("third receipt = %q", third.ReceiptNo)
	}
	// 重复作废是冲突。
	if _, err := svc.VoidPayment(ctx, second.ID, ""); businessCode(t, err) != "conflict" {
		t.Fatalf("repeat void = %v", err)
	}

	// 列表：默认不含作废，include_voided 才返回作废收据。
	active, err := svc.ListPayments(ctx, model.PaymentFilter{ContractID: contract.ID})
	if err != nil || active.Total != 2 {
		t.Fatalf("active payments = %+v err=%v", active, err)
	}
	all, err := svc.ListPayments(ctx, model.PaymentFilter{ContractID: contract.ID, IncludeVoided: true})
	if err != nil || all.Total != 3 {
		t.Fatalf("all payments = %+v err=%v", all, err)
	}
	// 关键词可按收据号命中。
	byNo, err := svc.ListPayments(ctx, model.PaymentFilter{Query: "SJ-01-000003"})
	if err != nil || byNo.Total != 1 || byNo.Items[0].ID != third.ID {
		t.Fatalf("query by receipt no = %+v err=%v", byNo, err)
	}

	// PAY-8：收款与作废写入 payment 变更记录，摘要含收据号与金额。
	logs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{Entity: model.ChangeEntityPayment, Limit: 100})
	if err != nil {
		t.Fatalf("changelog: %v", err)
	}
	var created, voidAudited bool
	for _, entry := range logs.Items {
		if strings.Contains(entry.Summary, "记录收款 SJ-01-000001") &&
			strings.Contains(entry.Summary, contract.ContractNo) {
			created = true
		}
		if strings.Contains(entry.Summary, "作废收据 SJ-01-000002") {
			voidAudited = true
		}
	}
	if !created || !voidAudited {
		t.Fatalf("payment audit entries missing: %+v", logs.Items)
	}
}

// TestPaymentReceiptBookRollover covers the book mechanics: a full book rolls
// to the next one (SJ-02-000001), the book digits expand past 99
// (SJ-100-000001), and the switch is audited.
func TestPaymentReceiptBookRollover(t *testing.T) {
	svc, rd, st := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "换本租户")
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "换本合同", PartyBID: party.ID, Amount: 100, Status: "生效",
	})

	// 第 01 本写满：高水位推到 999999，下一张自动开第 02 本。
	if err := st.SetMeta(ctx, "receipt_no_seq:SJ-01-", "999999"); err != nil {
		t.Fatal(err)
	}
	second := mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, PaidOn: "2026-01-01", Amount: 10,
	})
	if second.ReceiptNo != "SJ-02-000001" {
		t.Fatalf("rollover receipt = %q", second.ReceiptNo)
	}
	if book, _ := rd.GetMeta(ctx, "receipt_current_book"); book != "2" {
		t.Fatalf("current book = %q, want 2", book)
	}
	logs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{Entity: model.ChangeEntityPayment, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	switched := false
	for _, entry := range logs.Items {
		if strings.Contains(entry.Summary, "收据本册切换至第 02 本") {
			switched = true
		}
	}
	if !switched {
		t.Fatalf("book switch not audited: %+v", logs.Items)
	}

	// 本册号位数自动扩展：第 99 本写满后进入第 100 本（SJ-100-...）。
	if err := st.SetMeta(ctx, "receipt_current_book", "99"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeta(ctx, "receipt_no_seq:SJ-99-", "999999"); err != nil {
		t.Fatal(err)
	}
	third := mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, PaidOn: "2026-01-02", Amount: 10,
	})
	if third.ReceiptNo != "SJ-100-000001" {
		t.Fatalf("three-digit book receipt = %q", third.ReceiptNo)
	}
}

// TestPaymentValidation covers the field rules of PAY-1: direction / category
// enums, mandatory date and positive amount, the five optional payment
// methods, and the refund linkage requirement.
func TestPaymentValidation(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "校验租户")
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "校验合同", PartyBID: party.ID, Amount: 100, Status: "生效",
	})
	base := service.PaymentInput{
		ContractID: contract.ID, Direction: "in", Category: "rent",
		PaidOn: "2026-01-05", Amount: 100,
	}

	cases := []struct {
		name   string
		mutate func(*service.PaymentInput)
		field  string
	}{
		{"missing contract", func(in *service.PaymentInput) { in.ContractID = "" }, "contract_id"},
		{"unknown contract", func(in *service.PaymentInput) { in.ContractID = "ctr_missing" }, "contract_id"},
		{"bad direction", func(in *service.PaymentInput) { in.Direction = "sideways" }, "direction"},
		{"bad category", func(in *service.PaymentInput) { in.Category = "tax" }, "category"},
		{"missing date", func(in *service.PaymentInput) { in.PaidOn = "" }, "paid_on"},
		{"bad date", func(in *service.PaymentInput) { in.PaidOn = "2026-13-40" }, "paid_on"},
		{"zero amount", func(in *service.PaymentInput) { in.Amount = 0 }, "amount"},
		{"negative amount", func(in *service.PaymentInput) { in.Amount = -1 }, "amount"},
		{"bad method", func(in *service.PaymentInput) { in.Method = "支票" }, "method"},
		{"refund without original", func(in *service.PaymentInput) { in.Direction = "out" }, "related_payment_id"},
		{"receipt with original", func(in *service.PaymentInput) { in.RelatedPaymentID = "pay_x" }, "related_payment_id"},
	}
	for _, tc := range cases {
		in := base
		tc.mutate(&in)
		_, err := svc.SavePayment(ctx, in)
		fields := paymentFieldErrors(t, err)
		if !fields[tc.field] {
			t.Fatalf("%s: expected field %q in %+v", tc.name, tc.field, fields)
		}
	}

	// 可空收款方式；五个固定选项可用。
	if _, err := svc.SavePayment(ctx, base); err != nil {
		t.Fatalf("empty method should pass: %v", err)
	}
	for _, method := range service.PaymentMethods {
		withMethod := base
		withMethod.Method = method
		withMethod.PaidOn = "2026-01-06"
		if _, err := svc.SavePayment(ctx, withMethod); err != nil {
			t.Fatalf("method %q rejected: %v", method, err)
		}
	}
}

// TestPaymentRefundRules covers PAY-4: refunds must reference a non-voided
// original receipt of the same contract and category, may not exceed its
// remaining refundable amount, and a receipt with active refunds cannot be
// voided until they are voided first.
func TestPaymentRefundRules(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "退款租户")
	contractA := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "退款合同甲", PartyBID: party.ID, Amount: 1000, Status: "生效",
	})
	contractB := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "退款合同乙", PartyBID: party.ID, Amount: 500, Status: "生效",
	})
	original := mustPayment(t, svc, service.PaymentInput{
		ContractID: contractA.ID, Direction: "in", Category: "rent",
		PaidOn: "2026-01-05", Amount: 500, Method: "银行转账",
	})

	refund200 := mustPayment(t, svc, service.PaymentInput{
		ContractID: contractA.ID, Direction: "out", Category: "rent",
		PaidOn: "2026-01-10", Amount: 200, RelatedPaymentID: original.ID,
	})
	if refund200.Direction != "out" || refund200.RelatedPaymentID != original.ID ||
		refund200.ReceiptNo == original.ReceiptNo {
		t.Fatalf("refund = %+v", refund200)
	}

	// 超过可退余额（500−200=300）。
	_, err := svc.SavePayment(ctx, service.PaymentInput{
		ContractID: contractA.ID, Direction: "out", Category: "rent",
		PaidOn: "2026-01-11", Amount: 300.01, RelatedPaymentID: original.ID,
	})
	if businessCode(t, err) != "invalid_refund" {
		t.Fatalf("over-limit refund = %v", err)
	}
	// 有未作废退款时不能作废原收据。
	if _, err := svc.VoidPayment(ctx, original.ID, ""); businessCode(t, err) != "conflict" {
		t.Fatalf("void original with active refund = %v", err)
	}

	// 恰好退满余额。
	refund300 := mustPayment(t, svc, service.PaymentInput{
		ContractID: contractA.ID, Direction: "out", Category: "rent",
		PaidOn: "2026-01-12", Amount: 300, RelatedPaymentID: original.ID,
	})
	if _, err := svc.SavePayment(ctx, service.PaymentInput{
		ContractID: contractA.ID, Direction: "out", Category: "rent",
		PaidOn: "2026-01-13", Amount: 0.01, RelatedPaymentID: original.ID,
	}); businessCode(t, err) != "invalid_refund" {
		t.Fatalf("refund beyond full amount = %v", err)
	}

	// 同一原收据的退款链路校验：跨合同、跨科目、关联退款单都不行。
	original2 := mustPayment(t, svc, service.PaymentInput{
		ContractID: contractA.ID, Direction: "in", Category: "rent",
		PaidOn: "2026-01-15", Amount: 500,
	})
	_, err = svc.SavePayment(ctx, service.PaymentInput{
		ContractID: contractB.ID, Direction: "out", Category: "rent",
		PaidOn: "2026-01-16", Amount: 100, RelatedPaymentID: original2.ID,
	})
	if fields := paymentFieldErrors(t, err); !fields["related_payment_id"] {
		t.Fatalf("cross-contract refund fields = %+v", fields)
	}
	_, err = svc.SavePayment(ctx, service.PaymentInput{
		ContractID: contractA.ID, Direction: "out", Category: "deposit",
		PaidOn: "2026-01-16", Amount: 100, RelatedPaymentID: original2.ID,
	})
	if fields := paymentFieldErrors(t, err); !fields["related_payment_id"] {
		t.Fatalf("cross-category refund fields = %+v", fields)
	}
	_, err = svc.SavePayment(ctx, service.PaymentInput{
		ContractID: contractA.ID, Direction: "out", Category: "rent",
		PaidOn: "2026-01-16", Amount: 100, RelatedPaymentID: refund200.ID,
	})
	if fields := paymentFieldErrors(t, err); !fields["related_payment_id"] {
		t.Fatalf("refund-of-refund fields = %+v", fields)
	}

	// 先作废退款，才能作废原收据；作废后的原收据不能再退款。
	if _, err := svc.VoidPayment(ctx, refund200.ID, "退错"); err != nil {
		t.Fatalf("void refund: %v", err)
	}
	if _, err := svc.VoidPayment(ctx, refund300.ID, ""); err != nil {
		t.Fatalf("void second refund: %v", err)
	}
	if _, err := svc.VoidPayment(ctx, original.ID, "原收据作废"); err != nil {
		t.Fatalf("void original after refunds voided: %v", err)
	}
	_, err = svc.SavePayment(ctx, service.PaymentInput{
		ContractID: contractA.ID, Direction: "out", Category: "rent",
		PaidOn: "2026-01-20", Amount: 100, RelatedPaymentID: original.ID,
	})
	if fields := paymentFieldErrors(t, err); !fields["related_payment_id"] {
		t.Fatalf("refund of voided original fields = %+v", fields)
	}
}

// TestPaymentSummaryDueBasis covers the receivables-due-basis口径 end to end:
// an assets-priced 12-month contract sees only the natural months already due
// as outstanding, and rent ahead of due is reported as prepaid instead of
// overpaid.
func TestPaymentSummaryDueBasis(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "到期口径租户")
	asset := saveRentAsset(t, svc, "到期口径房产", model.RentSchemeNaturalMonth, 3000, 0, 0)

	// 租期：上上个月 1 日 → 往后第 10 个月月末，共 12 个自然月。
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	leaseStart := monthStart.AddDate(0, -2, 0).Format("2006-01-02")
	leaseEnd := monthStart.AddDate(0, 10, 0).AddDate(0, 0, -1).Format("2006-01-02")
	contract, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: now.Year(), Title: "到期口径合同", PartyBID: party.ID,
		LeaseStart: leaseStart, LeaseEnd: leaseEnd, Status: "生效",
		Assets: []service.ContractAssetInput{{AssetID: asset.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if contract.PricingMode != model.PricingModeAssets || contract.Amount != 36000 {
		t.Fatalf("contract pricing = %s / %v", contract.PricingMode, contract.Amount)
	}

	summary, err := svc.PaymentSummaryForContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Receivable != 36000 || summary.DueReceivable != 9000 ||
		summary.Outstanding != 9000 || summary.State != model.PaymentStateUnpaid {
		t.Fatalf("initial due-basis summary = %+v", summary)
	}

	// 只收 1 个月：欠款 6000（不是全期 33000），状态部分收。
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Category: "rent", PaidOn: leaseStart, Amount: 3000,
	})
	summary, err = svc.PaymentSummaryForContract(ctx, contract.ID)
	if err != nil || summary.Outstanding != 6000 || summary.State != model.PaymentStatePartial {
		t.Fatalf("one-month summary = %+v err=%v", summary, err)
	}

	// 补收 6000：到期部分收齐，无预收。
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Category: "rent", PaidOn: leaseStart, Amount: 6000,
	})
	summary, err = svc.PaymentSummaryForContract(ctx, contract.ID)
	if err != nil || summary.Outstanding != 0 || summary.Prepaid != 0 ||
		summary.State != model.PaymentStatePaid {
		t.Fatalf("settled-to-due summary = %+v err=%v", summary, err)
	}

	// 再收 3000：预收 3000，不是应退；详情与单条摘要一致。
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Category: "rent", PaidOn: leaseStart, Amount: 3000,
	})
	summary, err = svc.PaymentSummaryForContract(ctx, contract.ID)
	if err != nil || summary.Prepaid != 3000 || summary.Overpaid != 0 ||
		summary.State != model.PaymentStatePaid {
		t.Fatalf("prepaid summary = %+v err=%v", summary, err)
	}
	detail, err := svc.ContractDetail(ctx, contract.ID)
	if err != nil || detail.PaymentSummary != summary {
		t.Fatalf("detail summary = %+v err=%v, want %+v", detail.PaymentSummary, err, summary)
	}
}

// TestPaymentSummaryStates covers PAY-5/PAY-6: net rent drives the four
// states, deposits are counted separately, voided receipts drop out, and the
// cents aggregation never leaks float error.
func TestPaymentSummaryStates(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "状态租户")
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "状态合同", PartyBID: party.ID, Amount: 1000, Status: "生效",
	})
	summary := func() model.PaymentSummary {
		t.Helper()
		s, err := svc.PaymentSummaryForContract(ctx, contract.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	if s := summary(); s.State != model.PaymentStateUnpaid || s.Receivable != 1000 || s.Outstanding != 1000 {
		t.Fatalf("initial summary = %+v", s)
	}
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Category: "rent", PaidOn: "2026-01-05", Amount: 400,
	})
	if s := summary(); s.State != model.PaymentStatePartial || s.RentReceived != 400 || s.Outstanding != 600 {
		t.Fatalf("partial summary = %+v", s)
	}
	// 押金单独统计，不改变租金状态。
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Category: "deposit", PaidOn: "2026-01-05", Amount: 200,
	})
	if s := summary(); s.State != model.PaymentStatePartial || s.DepositReceived != 200 || s.Receivable != 1000 {
		t.Fatalf("deposit summary = %+v", s)
	}
	// 其他科目不参与收款状态。
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Category: "other", PaidOn: "2026-01-05", Amount: 50,
	})
	if s := summary(); s.RentReceived != 400 {
		t.Fatalf("other category leaked into rent: %+v", s)
	}
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Category: "rent", PaidOn: "2026-01-06", Amount: 600,
	})
	if s := summary(); s.State != model.PaymentStatePaid || s.Outstanding != 0 || s.Overpaid != 0 {
		t.Fatalf("paid summary = %+v", s)
	}
	// 多收应退；作废后回到已收齐。
	extra := mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Category: "rent", PaidOn: "2026-01-07", Amount: 10.5,
	})
	if s := summary(); s.State != model.PaymentStateOverpaid || !closeEnough(s.Overpaid, 10.5) {
		t.Fatalf("overpaid summary = %+v", s)
	}
	if _, err := svc.VoidPayment(ctx, extra.ID, ""); err != nil {
		t.Fatal(err)
	}
	if s := summary(); s.State != model.PaymentStatePaid {
		t.Fatalf("summary after void = %+v", s)
	}

	// 应收=0 视为无需收款（已收齐）；再收钱才算多收。
	zero := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "零应收合同", PartyBID: party.ID, Status: "生效",
	})
	zeroSummary, err := svc.PaymentSummaryForContract(ctx, zero.ID)
	if err != nil || zeroSummary.State != model.PaymentStatePaid || zeroSummary.Outstanding != 0 {
		t.Fatalf("zero receivable summary = %+v err=%v", zeroSummary, err)
	}

	// 分工况检查：0.1 + 0.2 分求和后应精确等于 0.30。
	tiny := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "分精度合同", PartyBID: party.ID, Amount: 0.3, Status: "生效",
	})
	mustPayment(t, svc, service.PaymentInput{ContractID: tiny.ID, Category: "rent", PaidOn: "2026-01-05", Amount: 0.1})
	mustPayment(t, svc, service.PaymentInput{ContractID: tiny.ID, Category: "rent", PaidOn: "2026-01-05", Amount: 0.2})
	tinySummary, err := svc.PaymentSummaryForContract(ctx, tiny.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !closeEnough(tinySummary.RentReceived, 0.3) || tinySummary.State != model.PaymentStatePaid {
		t.Fatalf("cent precision summary = %+v", tinySummary)
	}

	// 合同详情返回收款摘要与收款列表（PAY-6）。
	detail, err := svc.ContractDetail(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.PaymentSummary.State != model.PaymentStatePaid || len(detail.Payments) != 5 {
		t.Fatalf("detail payments = %+v / %d", detail.PaymentSummary, len(detail.Payments))
	}
	// 详情列表按日期倒序：最新一张在最前。
	if detail.Payments[0].PaidOn < detail.Payments[len(detail.Payments)-1].PaidOn {
		t.Fatalf("payments not newest-first: %+v", detail.Payments)
	}
}

// TestSettlementPreviewMatchesTermination covers PAY-7: the preview and the
// stored termination receivable come from the same computation; the preview
// also reports collected / outstanding / refund due / deposit separately.
func TestSettlementPreviewMatchesTermination(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "结算租户")

	// 自动计价合同：月租 3100，2026-01-01 起租，终止日 2026-06-30。
	asset := saveRentAsset(t, svc, "结算房产", model.RentSchemeNaturalMonth, 3100, 0, 0)
	contract, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "结算合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
		Assets: []service.ContractAssetInput{{AssetID: asset.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Direction: "in", Category: "rent", PaidOn: "2026-01-05", Amount: 1000,
	})
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Direction: "in", Category: "deposit", PaidOn: "2026-01-05", Amount: 3100,
	})

	preview, err := svc.SettlementPreview(ctx, contract.ID, "2026-06-30")
	if err != nil {
		t.Fatal(err)
	}
	// 6 个整月 × 3100 = 18600。
	if preview.Receivable != 18600 {
		t.Fatalf("preview receivable = %+v", preview)
	}
	if preview.Received != 1000 || preview.Outstanding != 17600 || preview.RefundDue != 0 ||
		preview.DepositReceived != 3100 || preview.Settled {
		t.Fatalf("preview collection = %+v", preview)
	}

	terminated, err := svc.TerminateContract(ctx, contract.ID, service.TerminationInput{
		TerminatedOn: "2026-06-30", Reason: "提前退租",
	})
	if err != nil {
		t.Fatal(err)
	}
	if terminated.TerminationReceivable == nil || *terminated.TerminationReceivable != preview.Receivable {
		t.Fatalf("termination receivable = %v, preview %v", terminated.TerminationReceivable, preview.Receivable)
	}
	// 终止后收款状态按已存结算金额计算。
	summary, err := svc.PaymentSummaryForContract(ctx, contract.ID)
	if err != nil || summary.Receivable != 18600 || summary.Outstanding != 17600 {
		t.Fatalf("terminated summary = %+v err=%v", summary, err)
	}
	// 补缴后结清；再收一笔变成多收应退。
	mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, Direction: "in", Category: "rent", PaidOn: "2026-07-01", Amount: 17600,
	})
	if summary, _ = svc.PaymentSummaryForContract(ctx, contract.ID); summary.State != model.PaymentStatePaid {
		t.Fatalf("settled summary = %+v", summary)
	}
	// 归档保留已存结算金额：收款摘要应收不回退为合同全额（S4 评审必需修复 1）。
	archived, _, err := svc.SaveContract(ctx, service.ContractInput{
		ID: contract.ID, Title: contract.Title, PartyBID: party.ID,
		LeaseStart: contract.LeaseStart, LeaseEnd: contract.LeaseEnd, Status: "归档",
	})
	if err != nil {
		t.Fatal(err)
	}
	if archived.Status != model.ContractArchived || archived.TerminationReceivable == nil ||
		*archived.TerminationReceivable != 18600 {
		t.Fatalf("archived = %+v", archived)
	}
	if summary, err = svc.PaymentSummaryForContract(ctx, contract.ID); err != nil ||
		summary.Receivable != 18600 || summary.State != model.PaymentStatePaid || summary.Outstanding != 0 {
		t.Fatalf("archived summary = %+v err=%v", summary, err)
	}
	// 未终止合同的预览与手工金额合同口径一致。
	manual := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "手工结算合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效", Amount: 1200,
	})
	manualPreview, err := svc.SettlementPreview(ctx, manual.ID, "2026-06-30")
	if err != nil || manualPreview.Receivable != 1200 || manualPreview.Outstanding != 1200 ||
		manualPreview.Settled {
		t.Fatalf("manual preview = %+v err=%v", manualPreview, err)
	}
}

// TestDeleteContractWithPaymentsBlocked covers PAY-9: a contract with payment
// records cannot be deleted (terminate or archive instead), even when every
// receipt is voided; a contract without payments still deletes.
func TestDeleteContractWithPaymentsBlocked(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "删除租户")
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "删除合同", PartyBID: party.ID, Amount: 100, Status: "生效",
	})
	payment := mustPayment(t, svc, service.PaymentInput{
		ContractID: contract.ID, PaidOn: "2026-01-05", Amount: 100,
	})

	err := svc.DeleteContract(ctx, contract.ID)
	if businessCode(t, err) != "in_use" || !strings.Contains(err.Error(), "不能删除") {
		t.Fatalf("delete with payment = %v", err)
	}
	if _, err := rd.GetContract(ctx, contract.ID); err != nil {
		t.Fatalf("contract vanished after refused delete: %v", err)
	}
	// 作废的收据同样是财务凭证，合同仍不能删除。
	if _, err := svc.VoidPayment(ctx, payment.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteContract(ctx, contract.ID); businessCode(t, err) != "in_use" {
		t.Fatalf("delete with voided payment = %v", err)
	}
	// 无收款记录的合同可以正常删除。
	plain := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "无收款合同", PartyBID: party.ID, Status: "草稿",
	})
	if err := svc.DeleteContract(ctx, plain.ID); err != nil {
		t.Fatalf("delete plain contract: %v", err)
	}
	if _, err := rd.GetContract(ctx, plain.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("plain contract still present: %v", err)
	}
}

// TestListPaymentsAmountTotal covers the amount_total envelope: full filtered
// set signed net (refunds subtract, voided always excluded), independent of
// pagination, with every filter narrowing both list and total together.
func TestListPaymentsAmountTotal(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	partyA := mustParty(t, svc, "合计租户甲")
	partyB := mustParty(t, svc, "合计租户乙")
	c1 := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "合计合同甲", PartyBID: partyA.ID, Amount: 2000, Status: "生效",
	})
	c2 := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "合计合同乙", PartyBID: partyB.ID, Amount: 2000, Status: "生效",
	})

	p100 := mustPayment(t, svc, service.PaymentInput{
		ContractID: c1.ID, Category: "rent", PaidOn: "2026-03-05", Amount: 100, Method: "现金",
	})
	mustPayment(t, svc, service.PaymentInput{
		ContractID: c1.ID, Category: "deposit", PaidOn: "2026-03-06", Amount: 300,
	})
	mustPayment(t, svc, service.PaymentInput{
		ContractID: c1.ID, Category: "rent", PaidOn: "2026-03-07", Amount: 50,
	})
	mustPayment(t, svc, service.PaymentInput{
		ContractID: c2.ID, Category: "rent", PaidOn: "2026-03-08", Amount: 200,
	})
	mustPayment(t, svc, service.PaymentInput{
		ContractID: c2.ID, Category: "rent", PaidOn: "2026-04-08", Amount: 500,
	})
	voided := mustPayment(t, svc, service.PaymentInput{
		ContractID: c2.ID, Category: "rent", PaidOn: "2026-03-09", Amount: 900,
	})
	if _, err := svc.VoidPayment(ctx, voided.ID, "错账"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		f    model.PaymentFilter
		want int
	}{
		{"no filter", model.PaymentFilter{}, 1150},
		{"by contract", model.PaymentFilter{ContractID: c1.ID}, 450},
		{"by category", model.PaymentFilter{Category: "deposit"}, 300},
		{"by direction", model.PaymentFilter{Direction: "in"}, 1150},
		{"by date range", model.PaymentFilter{DateFrom: "2026-03-01", DateTo: "2026-03-31"}, 650},
		{"by keyword", model.PaymentFilter{Query: p100.ReceiptNo}, 100},
		{"combined", model.PaymentFilter{ContractID: c1.ID, Category: "rent", DateFrom: "2026-03-05", DateTo: "2026-03-05"}, 100},
		{"include voided still excludes from total", model.PaymentFilter{IncludeVoided: true}, 1150},
		{"limit 1", model.PaymentFilter{Limit: 1}, 1150},
		{"offset", model.PaymentFilter{Limit: 1, Offset: 2}, 1150},
		{"empty", model.PaymentFilter{ContractID: "ctr_missing"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.ListPayments(ctx, tc.f)
			if err != nil {
				t.Fatalf("list payments: %v", err)
			}
			if !closeEnough(got.AmountTotal, float64(tc.want)) {
				t.Fatalf("amount_total = %v, want %v", got.AmountTotal, tc.want)
			}
		})
	}

	// 退款按负值冲减：原净额 1150 + 60 新收款 − 40 退款 = 1170。
	refund := mustPayment(t, svc, service.PaymentInput{
		ContractID: c2.ID, Category: "rent", Direction: "out", PaidOn: "2026-03-10",
		Amount: 40, RelatedPaymentID: mustPayment(t, svc, service.PaymentInput{
			ContractID: c2.ID, Category: "rent", PaidOn: "2026-03-11", Amount: 60,
		}).ID,
	})
	_ = refund
	got, err := svc.ListPayments(ctx, model.PaymentFilter{})
	if err != nil {
		t.Fatalf("list payments: %v", err)
	}
	if !closeEnough(got.AmountTotal, 1170) {
		t.Fatalf("amount_total with refund = %v, want 1170", got.AmountTotal)
	}
}
