package demo_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/app"
	"github.com/LuSrackhall/tengshou/internal/demo"
	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func TestDemoEndToEnd(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Generator(); err != nil {
		t.Skipf("no CJK font available: %v", err)
	}
	ctx := context.Background()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	res, err := demo.Run(ctx, a, now)
	if err != nil {
		t.Fatalf("demo: %v", err)
	}
	if _, err := os.Stat(res.PDFPath); err != nil {
		t.Fatalf("pdf missing: %v", err)
	}
	if res.Document.PageCount < 2 {
		t.Fatalf("page count = %d", res.Document.PageCount)
	}
	if res.Signature.SHA256 == "" || res.Signature.WidthPx == 0 {
		t.Fatalf("signature = %+v", res.Signature)
	}
	if _, err := os.Stat(filepath.Join(a.Paths.Root, res.Signature.AssetPath)); err != nil {
		t.Fatalf("signature file missing: %v", err)
	}
	for _, rel := range []string{"tengshou.db", "config.json", "templates/contract_basic.html"} {
		if _, err := os.Stat(filepath.Join(a.Paths.Root, rel)); err != nil {
			t.Fatalf("%s missing: %v", rel, err)
		}
	}
	stats, err := a.Reader.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Parties != 2 || stats.Contracts != 2 || stats.Templates != 1 || stats.Signatures != 1 || stats.Documents != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Fields < 20 {
		t.Fatalf("runtime fields were not created through the service: %+v", stats)
	}
	detail, err := a.Reader.GetContractDetail(ctx, res.Contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.PartyA == nil || detail.PartyB == nil {
		t.Fatalf("detail parties missing: %+v", detail)
	}
	field, err := a.Reader.GetFieldByKey(ctx, "contract", "area_sqm")
	if err != nil {
		t.Fatalf("runtime field area_sqm missing: %v", err)
	}
	if field.Label != "平方数" || field.BuiltIn {
		t.Fatalf("area_sqm field = %+v", field)
	}
	if got, ok := res.Contract.Data["area_sqm"].(float64); !ok || got != 120 {
		t.Fatalf("area_sqm value = %#v", res.Contract.Data["area_sqm"])
	}
	years, err := a.Reader.ContractYears(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(years) != 2 || years[0].Year != 2026 || years[1].Year != 2025 {
		t.Fatalf("cross-year view = %+v", years)
	}
	logs, err := a.Reader.ListChangeLogs(ctx, store.ChangeFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if logs.Total == 0 {
		t.Fatal("demo did not write any change-log entries")
	}

	// Re-running is idempotent for seed records (documents accumulate by id).
	res2, err := demo.Run(ctx, a, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("second demo: %v", err)
	}
	stats2, _ := a.Reader.Stats(ctx)
	if stats2.Parties != 2 || stats2.Contracts != 2 || stats2.Templates != 1 || stats2.Signatures != 1 || stats2.Documents != 1 {
		t.Fatalf("stats after rerun = %+v", stats2)
	}
	if res2.PDFPath == "" {
		t.Fatal("second run produced no pdf")
	}
}

func TestDemoLeaseFields(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := context.Background()

	for _, in := range demo.DemoFieldInputs() {
		if _, err := a.Service.CreateField(ctx, in); err != nil {
			t.Fatalf("create demo field %s: %v", in.Key, err)
		}
	}
	for _, in := range demo.DemoFieldInputs() {
		if in.Key != "signature" {
			continue
		}
		if in.Type != model.FieldTypeImage || in.InLedger == nil || *in.InLedger {
			t.Fatalf("signature field must be image and outside ledger: %+v", in)
		}
	}

	partyA, _, err := a.Service.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyOrganization,
		Name: "幸福村股份经济合作社",
	})
	if err != nil {
		t.Fatalf("save party A: %v", err)
	}
	partyB, _, err := a.Service.SaveParty(ctx, service.PartyInput{
		Kind:     model.PartyPerson,
		Name:     "张三",
		IDNumber: "11010119900101001X",
	})
	if err != nil {
		t.Fatalf("save party B: %v", err)
	}
	template := model.Template{
		ID:   "demo-template-basic",
		Name: "房屋租赁合同（示例）",
		HTML: "<p>合同模板</p>",
	}
	if err := a.Store.PutTemplate(ctx, &template); err != nil {
		t.Fatalf("put template: %v", err)
	}
	sigRel := "assets/signatures/demo-signature.png"
	if err := a.Store.PutSignature(ctx, &model.Signature{
		ID:        "demo-signature-1",
		PartyID:   partyB.ID,
		AssetPath: sigRel,
		SHA256:    "demo-signature-fixture",
	}); err != nil {
		t.Fatalf("put signature: %v", err)
	}

	mainInput, historicalInput := demo.DemoContractInputs(template.ID, partyA.ID, partyB.ID, sigRel)
	wants := map[string][2]string{
		"DEMO-2026-001": {"2026-12-01", "2027-11-30"},
		"DEMO-2025-001": {"2025-01-10", "2025-12-31"},
	}
	for _, in := range []service.ContractInput{mainInput, historicalInput} {
		want, ok := wants[in.ContractNo]
		if !ok {
			t.Fatalf("unexpected contract no from helper: %s", in.ContractNo)
		}
		if in.LeaseStart != want[0] || in.LeaseEnd != want[1] {
			t.Fatalf("helper %s lease = %s ~ %s, want %s ~ %s",
				in.ContractNo, in.LeaseStart, in.LeaseEnd, want[0], want[1])
		}
		if !(in.LeaseStart < in.LeaseEnd) {
			t.Fatalf("helper %s lease start must be before end: %s ~ %s",
				in.ContractNo, in.LeaseStart, in.LeaseEnd)
		}
	}

	for _, in := range []service.ContractInput{mainInput, historicalInput} {
		saved, _, err := a.Service.SaveContract(ctx, in)
		if err != nil {
			t.Fatalf("save contract %s: %v", in.ContractNo, err)
		}
		want := wants[in.ContractNo]
		if saved.ContractNo != in.ContractNo || saved.Year != in.Year ||
			saved.Title != in.Title || saved.SignedOn != in.SignedOn ||
			saved.Amount != in.Amount || saved.Status != in.Status ||
			saved.LeaseStart != in.LeaseStart || saved.LeaseEnd != in.LeaseEnd {
			t.Fatalf("saved contract differs from helper %s: %+v", in.ContractNo, saved)
		}
		if saved.LeaseStart != want[0] || saved.LeaseEnd != want[1] {
			t.Fatalf("saved %s lease = %s ~ %s, want %s ~ %s",
				in.ContractNo, saved.LeaseStart, saved.LeaseEnd, want[0], want[1])
		}

		detail, err := a.Reader.GetContractDetail(ctx, saved.ID)
		if err != nil {
			t.Fatalf("get contract detail %s: %v", in.ContractNo, err)
		}
		if detail.Contract.LeaseStart != want[0] || detail.Contract.LeaseEnd != want[1] ||
			!(detail.Contract.LeaseStart < detail.Contract.LeaseEnd) || detail.Contract.DaysRemaining == nil {
			t.Fatalf("detail %s lease = %s ~ %s, days_remaining = %v",
				in.ContractNo, detail.Contract.LeaseStart, detail.Contract.LeaseEnd, detail.Contract.DaysRemaining)
		}

		// 剩余天数由 reader 按真实时钟派生，因此不断言固定天数或 2026 合同的正负号。
		list, err := a.Service.ListContracts(ctx, model.ListFilter{Query: in.ContractNo, Limit: 50})
		if err != nil {
			t.Fatalf("list contracts %s: %v", in.ContractNo, err)
		}
		found := false
		for _, c := range list.Items {
			if c.ContractNo != in.ContractNo {
				continue
			}
			found = true
			if c.LeaseStart != want[0] || c.LeaseEnd != want[1] || c.DaysRemaining == nil {
				t.Fatalf("list %s lease = %s ~ %s, days_remaining = %v",
					in.ContractNo, c.LeaseStart, c.LeaseEnd, c.DaysRemaining)
			}
		}
		if !found {
			t.Fatalf("list contracts missing %s", in.ContractNo)
		}

		dashboard, err := a.Service.DashboardContracts(ctx, model.PerformanceFilter{Query: in.ContractNo, Limit: 50})
		if err != nil {
			t.Fatalf("dashboard contracts %s: %v", in.ContractNo, err)
		}
		found = false
		for _, item := range dashboard.Items {
			if item.Contract.ContractNo != in.ContractNo {
				continue
			}
			found = true
			c := item.Contract
			if c.LeaseStart != want[0] || c.LeaseEnd != want[1] || c.DaysRemaining == nil {
				t.Fatalf("dashboard %s lease = %s ~ %s, days_remaining = %v",
					in.ContractNo, c.LeaseStart, c.LeaseEnd, c.DaysRemaining)
			}
		}
		if !found {
			t.Fatalf("dashboard contracts missing %s", in.ContractNo)
		}
	}
}

func TestBackupFromApp(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	path, err := a.Backup()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
}
