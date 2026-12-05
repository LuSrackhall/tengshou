package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// TestPaymentsMigration covers migration 0023 (S4): the payments table exists
// with the receipt-number unique index, the partial index tolerates empty
// receipt numbers, and the contract foreign key is ON DELETE RESTRICT (PAY-9).
func TestPaymentsMigration(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	if v, err := st.SchemaVersion(); err != nil || v != store.LatestSchemaVersion() {
		t.Fatalf("schema version = %d err=%v, want %d", v, err, store.LatestSchemaVersion())
	}
	rd := mustReader(t, st)

	contract := model.Contract{Title: "收款迁移合同", Status: model.ContractActive,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Amount: 1000, Data: map[string]any{}}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	payment := model.Payment{ContractID: contract.ID, ReceiptNo: "SJ-01-000001",
		Direction: model.PaymentDirectionIn, Category: model.PaymentCategoryRent,
		PaidOn: "2026-01-05", Amount: 400, Method: "现金"}
	if err := st.InsertPayment(ctx, &payment); err != nil {
		t.Fatalf("insert payment: %v", err)
	}
	if payment.ID == "" || payment.CreatedAt.IsZero() {
		t.Fatalf("insert should assign id and timestamps: %+v", payment)
	}

	// 收据号唯一索引：重复非空号码被拒，并映射为可重试的哨兵错误。
	dup := model.Payment{ContractID: contract.ID, ReceiptNo: "SJ-01-000001",
		PaidOn: "2026-01-06", Amount: 1}
	err := st.InsertPayment(ctx, &dup)
	if !errors.Is(err, store.ErrDuplicateReceiptNo) {
		t.Fatalf("duplicate receipt no error = %v", err)
	}
	// 空号码不受部分索引约束（为将来无号登记留口）。
	for i := 0; i < 2; i++ {
		unnumbered := model.Payment{ContractID: contract.ID, PaidOn: "2026-01-07", Amount: 1}
		if err := st.InsertPayment(ctx, &unnumbered); err != nil {
			t.Fatalf("empty receipt no #%d: %v", i, err)
		}
	}

	// 读取面：单条、列表与高水位。
	got, err := rd.GetPayment(ctx, payment.ID)
	if err != nil || got.ReceiptNo != "SJ-01-000001" || got.ContractNo != contract.ContractNo {
		t.Fatalf("get payment = %+v err=%v", got, err)
	}
	list, err := rd.ListPayments(ctx, model.PaymentFilter{ContractID: contract.ID})
	if err != nil || list.Total != 3 {
		t.Fatalf("list payments = %+v err=%v", list, err)
	}
	if seq, err := rd.MaxReceiptSeqForBook(ctx, "SJ-01-"); err != nil || seq != 1 {
		t.Fatalf("max receipt seq = %d err=%v", seq, err)
	}
	if seq, err := rd.MaxReceiptSeqForBook(ctx, "SJ-02-"); err != nil || seq != 0 {
		t.Fatalf("max seq of unused book = %d err=%v", seq, err)
	}

	// 删除合同被 payments 的 ON DELETE RESTRICT 拒绝，收款记录保留。
	err = st.DeleteContract(ctx, contract.ID)
	if err == nil || !strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY") {
		t.Fatalf("delete contract with payments = %v", err)
	}
	if _, err := rd.GetPayment(ctx, payment.ID); err != nil {
		t.Fatalf("payment lost after refused delete: %v", err)
	}
}
