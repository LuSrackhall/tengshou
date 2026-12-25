package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// TestBillsMigration covers migration 0024: bills and contract_billing tables,
// the generated-period partial unique index, bill_no uniqueness, status CHECK,
// foreign keys, and app_meta keys for defaults and the annual high water mark.
func TestBillsMigration(t *testing.T) {
	st, path := openStore(t)
	ctx := context.Background()
	if v, err := st.SchemaVersion(); err != nil || v != store.LatestSchemaVersion() {
		t.Fatalf("schema version = %d err=%v, want %d", v, err, store.LatestSchemaVersion())
	}
	rd := mustReader(t, st)

	contract := model.Contract{Title: "账单迁移合同", Status: model.ContractActive,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Amount: 1000, Data: map[string]any{}}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}

	bill := store.Bill{
		ContractID: contract.ID, BillNo: "BZ-2026-0001", PeriodIndex: 1,
		PeriodStart: "2026-01-01", PeriodEnd: "2026-01-31", AmountCents: 100000,
		DetailJSON:       `[{"label":"月租","amount_cents":100000}]`,
		RuleSnapshotJSON: `{"unit":"month","rate_cents":100000}`,
	}
	if err := st.InsertBill(ctx, &bill); err != nil {
		t.Fatalf("insert bill: %v", err)
	}
	if bill.ID == "" || bill.CreatedAt.IsZero() || bill.Status != "generated" {
		t.Fatalf("insert should assign id, timestamp and default status: %+v", bill)
	}
	got, err := rd.GetBill(ctx, bill.ID)
	if err != nil || got.BillNo != bill.BillNo || got.AmountCents != 100000 ||
		got.RuleSnapshotJSON != bill.RuleSnapshotJSON || got.DetailJSON != bill.DetailJSON {
		t.Fatalf("get bill = %+v err=%v", got, err)
	}
	byNo, err := rd.GetBillByNo(ctx, bill.BillNo)
	if err != nil || byNo.ID != bill.ID {
		t.Fatalf("get bill by no = %+v err=%v", byNo, err)
	}

	// bill_no 唯一索引（即使周期不同或已作废也不可复用号码）。
	dupNo := store.Bill{ContractID: contract.ID, BillNo: bill.BillNo,
		PeriodStart: "2026-02-01", PeriodEnd: "2026-02-28", AmountCents: 100000}
	if err := st.InsertBill(ctx, &dupNo); !errors.Is(err, store.ErrDuplicateBillNo) {
		t.Fatalf("duplicate bill_no error = %v", err)
	}

	// 部分唯一索引：同合同同周期只允许一张 generated 账单。
	dupPeriod := store.Bill{ContractID: contract.ID, BillNo: "BZ-2026-0002",
		PeriodStart: bill.PeriodStart, PeriodEnd: bill.PeriodEnd, AmountCents: 100000}
	if err := st.InsertBill(ctx, &dupPeriod); !errors.Is(err, store.ErrDuplicateBillPeriod) {
		t.Fatalf("duplicate active period error = %v", err)
	}
	if exists, err := rd.ActiveBillExists(ctx, contract.ID, bill.PeriodStart, bill.PeriodEnd); err != nil || !exists {
		t.Fatalf("active bill exists = %v err=%v", exists, err)
	}

	// 作废后保留号码与快照，允许重新生成同周期新账单。
	if err := st.VoidBill(ctx, bill.ID, "2026-02-01T00:00:00Z"); err != nil {
		t.Fatalf("void bill: %v", err)
	}
	if err := st.VoidBill(ctx, bill.ID, "2026-02-01T00:00:00Z"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("void already voided bill = %v", err)
	}
	reissued := store.Bill{ContractID: contract.ID, BillNo: "BZ-2026-0002",
		PeriodStart: bill.PeriodStart, PeriodEnd: bill.PeriodEnd, AmountCents: 90000}
	if err := st.InsertBill(ctx, &reissued); err != nil {
		t.Fatalf("reissue after void: %v", err)
	}
	voided, err := rd.GetBill(ctx, bill.ID)
	if err != nil || voided.Status != "voided" || voided.BillNo != bill.BillNo ||
		voided.RuleSnapshotJSON != bill.RuleSnapshotJSON {
		t.Fatalf("voided bill lost number or snapshot: %+v err=%v", voided, err)
	}
	list, err := rd.ListBillsByContract(ctx, contract.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("list bills = %+v err=%v", list, err)
	}
	generated, voidedCount, err := rd.BillStatusCounts(ctx)
	if err != nil || generated != 1 || voidedCount != 1 {
		t.Fatalf("status counts = %d/%d err=%v", generated, voidedCount, err)
	}

	// status CHECK 约束拒绝非法状态。
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO bills (id, contract_id, bill_no, period_start, period_end,
		amount_cents, detail_json, rule_snapshot_json, status, note, created_at, updated_at)
		VALUES ('bil_bad', ?, 'BZ-2026-0003', '2026-03-01', '2026-03-31', 0, '[]', '{}', 'paid', '',
		        '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, contract.ID)
	if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Fatalf("invalid status error = %v", err)
	}

	// 年度高水位：既有账单号码参与最大值计算。
	if max, err := rd.MaxBillNoSuffixForYear(ctx, "BZ-2026-"); err != nil || max != 2 {
		t.Fatalf("max bill suffix = %d err=%v", max, err)
	}
	if max, err := rd.MaxBillNoSuffixForYear(ctx, "BZ-2027-"); err != nil || max != 0 {
		t.Fatalf("max suffix of unused year = %d err=%v", max, err)
	}

	// app_meta 高水位键与全局默认规则键沿用既有读写面。
	if err := st.SetMeta(ctx, "billing_rules_default", `{"unit":"month"}`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeta(ctx, "billing_no_seq:BZ-2026-", "7"); err != nil {
		t.Fatal(err)
	}
	if v, err := rd.GetMeta(ctx, "billing_rules_default"); err != nil || v != `{"unit":"month"}` {
		t.Fatalf("billing_rules_default = %q err=%v", v, err)
	}
	if v, err := rd.GetMeta(ctx, "billing_no_seq:BZ-2026-"); err != nil || v != "7" {
		t.Fatalf("billing_no_seq = %q err=%v", v, err)
	}

	// contract_billing 独立表：插入、更新、读取与删除，不改 contracts 内核。
	cb := store.ContractBilling{ContractID: contract.ID, RulesJSON: `{"unit":"day"}`, RateCents: 12000}
	if err := st.PutContractBilling(ctx, &cb); err != nil {
		t.Fatalf("put contract billing: %v", err)
	}
	gotCB, err := rd.GetContractBilling(ctx, contract.ID)
	if err != nil || gotCB.RulesJSON != cb.RulesJSON || gotCB.RateCents != 12000 || gotCB.UpdatedAt.IsZero() {
		t.Fatalf("get contract billing = %+v err=%v", gotCB, err)
	}
	cb.RulesJSON, cb.RateCents = `{"unit":"night"}`, 18000
	if err := st.PutContractBilling(ctx, &cb); err != nil {
		t.Fatal(err)
	}
	gotCB, err = rd.GetContractBilling(ctx, contract.ID)
	if err != nil || gotCB.RulesJSON != `{"unit":"night"}` || gotCB.RateCents != 18000 {
		t.Fatalf("updated contract billing = %+v err=%v", gotCB, err)
	}
	if err := st.DeleteContractBilling(ctx, contract.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := rd.GetContractBilling(ctx, contract.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted contract billing = %v", err)
	}

	// 两张新表均对合同 ON DELETE RESTRICT。
	cb = store.ContractBilling{ContractID: contract.ID, RulesJSON: `{}`, RateCents: 100}
	if err := st.PutContractBilling(ctx, &cb); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteContract(ctx, contract.ID); err == nil || !strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY") {
		t.Fatalf("delete contract with bills/contract_billing = %v", err)
	}
	if _, err := rd.GetBill(ctx, bill.ID); err != nil {
		t.Fatalf("bill lost after refused delete: %v", err)
	}

	// 重复执行迁移与旧库升级兼容。
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	if v, _ := reopened.SchemaVersion(); v != store.LatestSchemaVersion() {
		t.Fatalf("version after reopen = %d", v)
	}
	if _, err := mustReader(t, reopened).GetBill(ctx, reissued.ID); err != nil {
		t.Fatalf("bill lost after reopen: %v", err)
	}
}

// TestBillsMigrationFromV23 simulates a database created before migration 0024
// (with a contract and a payment) and checks the upgrade keeps existing rows.
func TestBillsMigrationFromV23(t *testing.T) {
	st, path := openStore(t)
	ctx := context.Background()
	contract := model.Contract{Title: "升级前合同", Status: model.ContractActive, Data: map[string]any{"rent": 800.0}}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	payment := model.Payment{ContractID: contract.ID, ReceiptNo: "SJ-01-000001", Amount: 800}
	if err := st.InsertPayment(ctx, &payment); err != nil {
		t.Fatal(err)
	}
	st.Close()

	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE bills`); err != nil {
		t.Fatalf("drop bills: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE contract_billing`); err != nil {
		t.Fatalf("drop contract_billing: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = 24`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	upgraded, err := store.Open(path)
	if err != nil {
		t.Fatalf("upgrade v23 database: %v", err)
	}
	defer upgraded.Close()
	if v, _ := upgraded.SchemaVersion(); v != store.LatestSchemaVersion() {
		t.Fatalf("version = %d, want %d", v, store.LatestSchemaVersion())
	}
	rd := mustReader(t, upgraded)
	got, err := rd.GetContract(ctx, contract.ID)
	if err != nil || got.Title != "升级前合同" || got.Data["rent"] != 800.0 {
		t.Fatalf("legacy contract changed: %+v err=%v", got, err)
	}
	if _, err := rd.GetPayment(ctx, payment.ID); err != nil {
		t.Fatalf("legacy payment lost: %v", err)
	}
	bill := store.Bill{ContractID: contract.ID, BillNo: "BZ-2026-0001",
		PeriodStart: "2026-01-01", PeriodEnd: "2026-01-31", AmountCents: 80000}
	if err := upgraded.InsertBill(ctx, &bill); err != nil {
		t.Fatalf("insert bill after upgrade: %v", err)
	}
	if _, err := rd.GetBill(ctx, bill.ID); err != nil {
		t.Fatalf("read bill after upgrade: %v", err)
	}
}
