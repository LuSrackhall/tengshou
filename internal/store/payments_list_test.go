package store_test

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func seedPaymentListContract(t *testing.T, st *store.Store, title, contractNo, tenant string) model.Contract {
	t.Helper()
	ctx := context.Background()
	party := model.Party{Kind: model.PartyPerson, Name: tenant}
	if err := st.PutParty(ctx, &party); err != nil {
		t.Fatalf("put party %s: %v", tenant, err)
	}
	contract := model.Contract{
		Title: title, ContractNo: contractNo, PartyBID: party.ID,
		Status: model.ContractActive, Amount: 1000,
	}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatalf("put contract %s: %v", contractNo, err)
	}
	return contract
}

func TestListPaymentsAmountTotal(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	rd := mustReader(t, st)

	empty, err := rd.ListPayments(ctx, model.PaymentFilter{})
	if err != nil {
		t.Fatalf("empty list: %v", err)
	}
	if empty.Total != 0 || len(empty.Items) != 0 || empty.AmountTotal != 0 {
		t.Fatalf("empty list = %+v, want zero total and amount", empty)
	}

	contract1 := seedPaymentListContract(t, st, "列表合计合同甲", "HT-LIST-001", "甲租户")
	contract2 := seedPaymentListContract(t, st, "列表合计合同乙", "HT-LIST-002", "乙租户")
	contract3 := seedPaymentListContract(t, st, "列表合计合同丙", "HT-LIST-003", "丙租户")
	contract4 := seedPaymentListContract(t, st, "列表合计合同丁", "HT-LIST-004", "丁租户")

	seq := 0
	add := func(contractID, direction, category, paidOn string, amount float64) model.Payment {
		seq++
		p := model.Payment{
			ContractID: contractID, ReceiptNo: fmt.Sprintf("SJ-LIST-%06d", seq),
			Direction: direction, Category: category, PaidOn: paidOn, Amount: amount,
		}
		if err := st.InsertPayment(ctx, &p); err != nil {
			t.Fatalf("insert payment %d: %v", seq, err)
		}
		return p
	}
	void := func(p model.Payment) {
		if err := st.VoidPayment(ctx, p.ID, "2026-02-15", "测试作废"); err != nil {
			t.Fatalf("void payment %s: %v", p.ReceiptNo, err)
		}
	}

	// 合同甲：in/out、rent/deposit/other、跨日期与作废都有。
	add(contract1.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-01-01", 500)
	add(contract1.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-01-15", 300)
	add(contract1.ID, model.PaymentDirectionOut, model.PaymentCategoryRent, "2026-01-20", 100)
	add(contract1.ID, model.PaymentDirectionIn, model.PaymentCategoryDeposit, "2026-01-05", 200)
	add(contract1.ID, model.PaymentDirectionIn, model.PaymentCategoryOther, "2026-02-01", 50)
	void(add(contract1.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-02-10", 999))
	add(contract1.ID, model.PaymentDirectionOut, model.PaymentCategoryDeposit, "2026-01-06", 20)

	// 合同乙：另一合同，验证 contract_id 隔离与 q 的租户名匹配。
	add(contract2.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-01-03", 400)
	void(add(contract2.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-01-04", 100))

	// 合同丙：out 大于 in，净额为负。
	add(contract3.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-03-01", 100)
	add(contract3.ID, model.PaymentDirectionOut, model.PaymentCategoryRent, "2026-03-02", 300)

	// 合同丁：分币舍入 0.10 + 0.20 → 0.30。
	add(contract4.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-04-01", 0.10)
	add(contract4.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-04-02", 0.20)

	assertList := func(name string, f model.PaymentFilter, wantTotal int, wantAmount float64) model.PaymentList {
		t.Helper()
		got, err := rd.ListPayments(ctx, f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Total != wantTotal {
			t.Fatalf("%s: Total = %d, want %d", name, got.Total, wantTotal)
		}
		if math.Abs(got.AmountTotal-wantAmount) > 1e-9 {
			t.Fatalf("%s: AmountTotal = %v, want %v", name, got.AmountTotal, wantAmount)
		}
		return got
	}

	// 全量（默认不含作废）跨合同合计。
	assertList("all", model.PaymentFilter{}, 11, 1130.3)

	// contract_id 单独过滤：每份合同的合计不能串到别的合同。
	assertList("contract1", model.PaymentFilter{ContractID: contract1.ID}, 6, 930)
	assertList("contract2", model.PaymentFilter{ContractID: contract2.ID}, 1, 400)
	assertList("contract3", model.PaymentFilter{ContractID: contract3.ID}, 2, -200)
	assertList("contract4", model.PaymentFilter{ContractID: contract4.ID}, 2, 0.30)

	// 科目 / 方向筛选。
	assertList("category rent", model.PaymentFilter{ContractID: contract1.ID, Category: model.PaymentCategoryRent}, 3, 700)
	assertList("category deposit", model.PaymentFilter{ContractID: contract1.ID, Category: model.PaymentCategoryDeposit}, 2, 180)
	assertList("category other", model.PaymentFilter{ContractID: contract1.ID, Category: model.PaymentCategoryOther}, 1, 50)
	assertList("direction in", model.PaymentFilter{ContractID: contract1.ID, Direction: model.PaymentDirectionIn}, 4, 1050)
	assertList("direction out", model.PaymentFilter{ContractID: contract1.ID, Direction: model.PaymentDirectionOut}, 2, -120)

	// 日期区间：首尾边界计入，前一日/后一日排除。
	assertList("date range january", model.PaymentFilter{ContractID: contract1.ID, DateFrom: "2026-01-01", DateTo: "2026-01-31"}, 5, 880)
	assertList("date first day boundary", model.PaymentFilter{ContractID: contract1.ID, DateFrom: "2026-01-01", DateTo: "2026-01-01"}, 1, 500)
	assertList("date last day boundary", model.PaymentFilter{ContractID: contract1.ID, DateFrom: "2026-02-01", DateTo: "2026-02-01"}, 1, 50)
	assertList("date excludes neighbours", model.PaymentFilter{ContractID: contract1.ID, DateFrom: "2026-01-02", DateTo: "2026-01-04"}, 0, 0)

	// q：租户名、合同号、收据号，以及多条件组合。
	assertList("q tenant", model.PaymentFilter{Query: "甲租户"}, 6, 930)
	assertList("q contract no", model.PaymentFilter{Query: "HT-LIST-001"}, 6, 930)
	assertList("q receipt no", model.PaymentFilter{Query: "SJ-LIST-000001"}, 1, 500)
	assertList("combined filters", model.PaymentFilter{
		ContractID: contract1.ID, Category: model.PaymentCategoryRent,
		Direction: model.PaymentDirectionIn, DateFrom: "2026-01-01", DateTo: "2026-01-31", Query: "甲租户",
	}, 2, 800)

	// include_voided：默认不含作废，勾选后按同符号计入。
	assertList("include voided contract1", model.PaymentFilter{ContractID: contract1.ID, IncludeVoided: true}, 7, 1929)
	assertList("include voided contract2", model.PaymentFilter{ContractID: contract2.ID, IncludeVoided: true}, 2, 500)
	assertList("include voided rent", model.PaymentFilter{ContractID: contract1.ID, Category: model.PaymentCategoryRent, IncludeVoided: true}, 4, 1699)

	// 分页只影响 Items，不影响 Total / AmountTotal。
	paged := assertList("paged", model.PaymentFilter{ContractID: contract1.ID, Limit: 1, Offset: 1}, 6, 930)
	if len(paged.Items) != 1 {
		t.Fatalf("paged items = %d, want 1", len(paged.Items))
	}
}
