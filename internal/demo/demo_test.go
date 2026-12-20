package demo_test

import (
	"context"
	"fmt"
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
	for _, in := range demo.DemoAssetFieldInputs() {
		fields, err := a.Service.ListFields(ctx, in.Entity, true)
		if err != nil {
			t.Fatalf("list asset fields: %v", err)
		}
		exists := false
		for _, field := range fields {
			if field.Key == in.Key {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		if _, err := a.Service.CreateField(ctx, in); err != nil {
			t.Fatalf("create demo asset field %s: %v", in.Key, err)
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

	assetInputs := demo.DemoAssetInputs()
	if len(assetInputs) != 2 {
		t.Fatalf("DemoAssetInputs len = %d, want 2", len(assetInputs))
	}
	assetNames := []string{"幸福村 3 组 12 号", "幸福村 2 组 8 号"}
	assetAreas := []float64{120, 96}
	assetRents := []float64{1200, 1000}
	assetIDs := [2]string{}
	for i, in := range assetInputs {
		if in.Name != assetNames[i] || in.AssetType != model.AssetTypeHouse {
			t.Fatalf("asset input %d = %+v", i, in)
		}
		if in.Enabled == nil || !*in.Enabled {
			t.Fatalf("asset input %d enabled = %v", i, in.Enabled)
		}
		if in.RentScheme == nil || *in.RentScheme != model.RentSchemeNaturalMonth {
			t.Fatalf("asset input %d rent scheme = %v", i, in.RentScheme)
		}
		if in.MonthlyRent == nil || *in.MonthlyRent != assetRents[i] {
			t.Fatalf("asset input %d monthly rent = %v", i, in.MonthlyRent)
		}
		if in.Data["address"] != assetNames[i] || in.Data["usage"] != "居住" {
			t.Fatalf("asset input %d data = %+v", i, in.Data)
		}
		if fmt.Sprint(in.Data["area_sqm"]) != fmt.Sprint(assetAreas[i]) {
			t.Fatalf("asset input %d area_sqm = %v", i, in.Data["area_sqm"])
		}
		asset, _, err := a.Service.SaveAsset(ctx, in)
		if err != nil {
			t.Fatalf("save demo asset %d: %v", i, err)
		}
		if asset.ID == "" {
			t.Fatalf("asset %d has empty id", i)
		}
		if asset.AssetType != model.AssetTypeHouse || asset.Name != assetNames[i] {
			t.Fatalf("saved asset %d = %+v", i, asset)
		}
		if asset.RentScheme != model.RentSchemeNaturalMonth || asset.MonthlyRent != assetRents[i] {
			t.Fatalf("saved asset %d rent = %s / %v", i, asset.RentScheme, asset.MonthlyRent)
		}
		if asset.LeaseStatus != "" && asset.LeaseStatus != model.LeaseStatusVacant {
			t.Fatalf("saved asset %d lease status before contract = %q", i, asset.LeaseStatus)
		}
		assetIDs[i] = asset.ID
	}
	if assetIDs[0] == assetIDs[1] {
		t.Fatalf("asset ids must differ: %v", assetIDs)
	}

	mainInput, historicalInput := demo.DemoContractInputs(template.ID, partyA.ID, partyB.ID, sigRel, assetIDs)
	wants := map[string][2]string{
		"DEMO-2026-001": {"2026-12-01", "2027-11-30"},
		"DEMO-2025-001": {"2025-01-10", "2025-12-31"},
	}
	assetIDByNo := map[string]string{
		"DEMO-2026-001": assetIDs[0],
		"DEMO-2025-001": assetIDs[1],
	}
	assetNameByNo := map[string]string{
		"DEMO-2026-001": assetNames[0],
		"DEMO-2025-001": assetNames[1],
	}
	assetRentByNo := map[string]float64{
		"DEMO-2026-001": assetRents[0],
		"DEMO-2025-001": assetRents[1],
	}
	for _, in := range []service.ContractInput{mainInput, historicalInput} {
		want, ok := wants[in.ContractNo]
		if !ok {
			t.Fatalf("unexpected contract no from helper: %s", in.ContractNo)
		}
		if in.AssetID != assetIDByNo[in.ContractNo] {
			t.Fatalf("helper %s asset id = %q, want %q", in.ContractNo, in.AssetID, assetIDByNo[in.ContractNo])
		}
		if in.Assets != nil {
			t.Fatalf("helper %s Assets must stay nil to keep pricing_mode=manual: %+v", in.ContractNo, in.Assets)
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
		if saved.PricingMode != model.PricingModeManual {
			t.Fatalf("saved %s pricing mode = %q, want %q", in.ContractNo, saved.PricingMode, model.PricingModeManual)
		}
		if saved.Amount != assetRentByNo[in.ContractNo] {
			t.Fatalf("saved %s amount = %v, want %v", in.ContractNo, saved.Amount, assetRentByNo[in.ContractNo])
		}
		if saved.AssetID != assetIDByNo[in.ContractNo] {
			t.Fatalf("saved %s asset id = %q, want %q", in.ContractNo, saved.AssetID, assetIDByNo[in.ContractNo])
		}
		if len(saved.Assets) != 1 || saved.Assets[0].AssetID != assetIDByNo[in.ContractNo] {
			t.Fatalf("saved %s assets = %+v", in.ContractNo, saved.Assets)
		}
		if saved.Assets[0].RentScheme != model.RentSchemeNaturalMonth || saved.Assets[0].MonthlyRent != assetRentByNo[in.ContractNo] {
			t.Fatalf("saved %s asset snapshot rent = %+v", in.ContractNo, saved.Assets[0])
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
		if len(detail.Assets) != 1 || detail.Assets[0].ID != assetIDByNo[in.ContractNo] || detail.Assets[0].Name != assetNameByNo[in.ContractNo] {
			t.Fatalf("detail %s assets = %+v", in.ContractNo, detail.Assets)
		}
		if detail.Asset == nil || detail.Asset.ID != assetIDByNo[in.ContractNo] || detail.Asset.Name != assetNameByNo[in.ContractNo] {
			t.Fatalf("detail %s asset = %+v", in.ContractNo, detail.Asset)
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

	// activeContractClause 只按合同 status=active 判定在租，不看租期日期：
	// 两份合同均为 active，所以已过租期的 2025 合同也同样计入在租与
	// rented_monthly_rent=2200。
	rented, err := a.Service.ListAssets(ctx, model.ListFilter{LeaseStatus: model.LeaseStatusRented, Limit: 50})
	if err != nil {
		t.Fatalf("list rented assets: %v", err)
	}
	if rented.Total != 2 || len(rented.Items) != 2 {
		t.Fatalf("rented assets = %d/%d, want 2", rented.Total, len(rented.Items))
	}
	for _, asset := range rented.Items {
		if asset.LeaseStatus != model.LeaseStatusRented {
			t.Fatalf("asset %s lease status = %q", asset.Name, asset.LeaseStatus)
		}
	}

	dashboard, err := a.Service.DashboardContracts(ctx, model.PerformanceFilter{Limit: 50})
	if err != nil {
		t.Fatalf("dashboard contracts: %v", err)
	}
	if dashboard.Total != 2 || dashboard.Summary.Amounts.RentedMonthlyRent != 2200 {
		t.Fatalf("dashboard total = %d, rented_monthly_rent = %v", dashboard.Total, dashboard.Summary.Amounts.RentedMonthlyRent)
	}
	for _, item := range dashboard.Items {
		wantName, ok := assetNameByNo[item.Contract.ContractNo]
		if !ok {
			t.Fatalf("unexpected dashboard contract %s", item.Contract.ContractNo)
		}
		if len(item.AssetNames) != 1 || item.AssetNames[0] != wantName {
			t.Fatalf("dashboard %s asset names = %v, want [%s]", item.Contract.ContractNo, item.AssetNames, wantName)
		}
	}
}

func TestDemoSeedIdempotent(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := context.Background()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

	checkCounts := func(stage string) {
		t.Helper()
		assets, err := a.Service.ListAssets(ctx, model.ListFilter{Limit: 50})
		if err != nil {
			t.Fatalf("%s list assets: %v", stage, err)
		}
		if assets.Total != 2 || len(assets.Items) != 2 {
			t.Fatalf("%s assets = %d/%d, want 2", stage, assets.Total, len(assets.Items))
		}
		contracts, err := a.Service.ListContracts(ctx, model.ListFilter{Limit: 50})
		if err != nil {
			t.Fatalf("%s list contracts: %v", stage, err)
		}
		if contracts.Total != 2 {
			t.Fatalf("%s contracts = %d, want 2", stage, contracts.Total)
		}
		ids := make([]string, 0, len(contracts.Items))
		for _, c := range contracts.Items {
			ids = append(ids, c.ID)
		}
		links, err := a.Reader.ListContractAssetsForContracts(ctx, ids)
		if err != nil {
			t.Fatalf("%s list contract assets: %v", stage, err)
		}
		total := 0
		for _, list := range links {
			total += len(list)
		}
		if total != 2 {
			t.Fatalf("%s contract_assets = %d, want 2", stage, total)
		}
	}
	for _, stage := range []string{"first", "second"} {
		if _, err := demo.Seed(ctx, a, now); err != nil {
			t.Fatalf("%s seed: %v", stage, err)
		}
		checkCounts(stage)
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
