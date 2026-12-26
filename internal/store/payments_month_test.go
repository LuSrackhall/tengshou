package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func TestPaymentRentNetForContractsBetween(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	rd := mustReader(t, st)

	contractA := seedPaymentListContract(t, st, "本月实收合同甲", "HT-MONTH-001", "甲租户")
	contractB := seedPaymentListContract(t, st, "本月实收合同乙", "HT-MONTH-002", "乙租户")
	contractC := seedPaymentListContract(t, st, "本月实收合同丙", "HT-MONTH-003", "丙租户")
	contractD := seedPaymentListContract(t, st, "本月实收合同丁", "HT-MONTH-004", "丁租户")

	seq := 0
	add := func(contractID, direction, category, paidOn string, amount float64) model.Payment {
		seq++
		p := model.Payment{
			ContractID: contractID, ReceiptNo: fmt.Sprintf("SJ-MONTH-%06d", seq),
			Direction: direction, Category: category, PaidOn: paidOn, Amount: amount,
		}
		if err := st.InsertPayment(ctx, &p); err != nil {
			t.Fatalf("insert payment %d: %v", seq, err)
		}
		return p
	}
	void := func(p model.Payment) {
		if err := st.VoidPayment(ctx, p.ID, "2026-12-15", "测试作废"); err != nil {
			t.Fatalf("void payment %s: %v", p.ReceiptNo, err)
		}
	}

	// 合同甲：月首 / 月末含端点、前一日 / 后一日排除、退款冲减、作废排除、押金 / 其他排除。
	add(contractA.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-01", 500)
	add(contractA.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-31", 300)
	add(contractA.ID, model.PaymentDirectionOut, model.PaymentCategoryRent, "2026-12-10", 100)
	add(contractA.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-11-30", 900)
	add(contractA.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2027-01-01", 800)
	add(contractA.ID, model.PaymentDirectionIn, model.PaymentCategoryDeposit, "2026-12-05", 200)
	add(contractA.ID, model.PaymentDirectionIn, model.PaymentCategoryOther, "2026-12-06", 50)
	void(add(contractA.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-07", 999))

	// 合同乙：跨合同隔离。
	add(contractB.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-02", 400)
	void(add(contractB.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-03", 100))

	// 合同丙：分币舍入 0.10 + 0.20 → 0.30。
	add(contractC.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-05", 0.10)
	add(contractC.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-06", 0.20)

	// 合同丁：退款大于收款时净额为负。
	add(contractD.ID, model.PaymentDirectionIn, model.PaymentCategoryRent, "2026-12-05", 100)
	add(contractD.ID, model.PaymentDirectionOut, model.PaymentCategoryRent, "2026-12-06", 300)

	assertCents := func(name string, contracts []model.Contract, from, to string, want int64) {
		t.Helper()
		got, err := rd.PaymentRentNetForContractsBetween(ctx, contracts, from, to)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != want {
			t.Fatalf("%s: cents = %d, want %d", name, got, want)
		}
	}

	// 合同甲：500 + 300 − 100 = 700 元；作废 999、押金 200、其他 50、跨月 900/800 不计入。
	assertCents("contract A", []model.Contract{contractA}, "2026-12-01", "2026-12-31", 70000)
	assertCents("contract B", []model.Contract{contractB}, "2026-12-01", "2026-12-31", 40000)
	assertCents("contracts A+B", []model.Contract{contractA, contractB}, "2026-12-01", "2026-12-31", 110000)
	assertCents("duplicate ids deduped", []model.Contract{contractA, contractA}, "2026-12-01", "2026-12-31", 70000)
	assertCents("contract C rounding", []model.Contract{contractC}, "2026-12-01", "2026-12-31", 30)
	assertCents("contract D negative net", []model.Contract{contractD}, "2026-12-01", "2026-12-31", -20000)
	// 单日窗口：首日 / 末日含端点。
	assertCents("first day only", []model.Contract{contractA}, "2026-12-01", "2026-12-01", 50000)
	assertCents("last day only", []model.Contract{contractA}, "2026-12-31", "2026-12-31", 30000)
	assertCents("outside window", []model.Contract{contractA}, "2026-01-01", "2026-01-31", 0)
	assertCents("nil contracts", nil, "2026-12-01", "2026-12-31", 0)
	assertCents("empty contracts", []model.Contract{}, "2026-12-01", "2026-12-31", 0)
	assertCents("blank contract id", []model.Contract{{}}, "2026-12-01", "2026-12-31", 0)
}
