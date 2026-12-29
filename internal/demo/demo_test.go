package demo_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/app"
	"github.com/LuSrackhall/tengshou/internal/demo"
	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/pdfdoc"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
	ledongthucpdf "github.com/ledongthuc/pdf"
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
	pdfText := demoPDFText(t, res.PDFPath)
	for _, want := range []string{"月租金", "1,200.00", "押金", "2,400.00"} {
		if !strings.Contains(pdfText, want) {
			t.Fatalf("demo pdf text missing %q: %s", want, pdfText)
		}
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
		if in.Key == "rent" || in.Key == "deposit" {
			t.Fatalf("demo seed must not create duplicate kernel field %q", in.Key)
		}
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
	depositByNo := map[string]float64{
		"DEMO-2026-001": 2400,
		"DEMO-2025-001": 0,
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
		if saved.Deposit != depositByNo[in.ContractNo] {
			t.Fatalf("saved %s deposit = %v, want %v", in.ContractNo, saved.Deposit, depositByNo[in.ContractNo])
		}
		for _, key := range []string{"rent", "deposit"} {
			if _, ok := saved.Data[key]; ok {
				t.Fatalf("saved %s data must not contain %q: %+v", in.ContractNo, key, saved.Data)
			}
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
		parties, err := a.Service.ListParties(ctx, model.ListFilter{Limit: 50})
		if err != nil {
			t.Fatalf("%s list parties: %v", stage, err)
		}
		if parties.Total != 2 || len(parties.Items) != 2 {
			t.Fatalf("%s parties = %d/%d, want 2", stage, parties.Total, len(parties.Items))
		}
		seenA, seenB := false, false
		for _, party := range parties.Items {
			switch party.Name {
			case "幸福村股份经济合作社":
				seenA = true
				if !party.IsSelf {
					t.Fatalf("%s partyA IsSelf = false, want true", stage)
				}
			case "张三":
				seenB = true
				if party.IsSelf {
					t.Fatalf("%s partyB IsSelf = true, want false", stage)
				}
			}
		}
		if !seenA || !seenB {
			t.Fatalf("%s parties missing seed records: %+v", stage, parties.Items)
		}
	}
	for _, stage := range []string{"first", "second"} {
		if _, err := demo.Seed(ctx, a, now); err != nil {
			t.Fatalf("%s seed: %v", stage, err)
		}
		checkCounts(stage)
	}
}

func TestDemoSeedPreservesExistingSameNamePartyDocuments(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := context.Background()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

	existing, _, err := a.Service.SaveParty(ctx, service.PartyInput{
		Kind:   model.PartyOrganization,
		Name:   "幸福村股份经济合作社",
		IsSelf: false,
		Documents: []service.PartyDocumentInput{{
			ID:      "keep-doc-1",
			Type:    "credit_code",
			Number:  "91110000KEEP00001X",
			Primary: true,
		}},
	})
	if err != nil {
		t.Fatalf("save existing party: %v", err)
	}
	if _, err := demo.Seed(ctx, a, now); err != nil {
		t.Fatalf("seed: %v", err)
	}
	parties, err := a.Service.ListParties(ctx, model.ListFilter{Limit: 50})
	if err != nil {
		t.Fatalf("list parties: %v", err)
	}
	if parties.Total != 2 {
		t.Fatalf("parties total = %d, want 2", parties.Total)
	}
	var updated model.Party
	matches := 0
	for _, party := range parties.Items {
		if party.Name == "幸福村股份经济合作社" {
			matches++
			updated = party
		}
	}
	if matches != 1 {
		t.Fatalf("same-name parties = %d, want 1", matches)
	}
	if updated.ID != existing.ID {
		t.Fatalf("party id = %q, want %q", updated.ID, existing.ID)
	}
	if !updated.IsSelf {
		t.Fatal("seeded party IsSelf = false, want true")
	}
	if len(updated.Documents) != 1 || updated.Documents[0].ID != "keep-doc-1" || updated.Documents[0].Number != "91110000KEEP00001X" {
		t.Fatalf("documents = %+v, want keep-doc-1 preserved", updated.Documents)
	}
}

func TestDemoSeedDedupesKernelRentAndDeposit(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := context.Background()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

	res, err := demo.Seed(ctx, a, now)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	fieldKeys := map[string]bool{}
	for _, in := range demo.DemoFieldInputs() {
		if in.Key == "rent" || in.Key == "deposit" {
			t.Fatalf("DemoFieldInputs still contains %q", in.Key)
		}
		fieldKeys[in.Key] = true
	}
	for _, key := range []string{"address", "area_sqm", "usage", "pay_method", "clause_1", "clause_2", "clause_3", "clause_4", "signature"} {
		if !fieldKeys[key] {
			t.Fatalf("DemoFieldInputs missing %q", key)
		}
	}
	for _, key := range []string{"rent", "deposit"} {
		if _, err := a.Reader.GetFieldByKey(ctx, model.FieldEntityContract, key); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("field %q err = %v, want store.ErrNotFound", key, err)
		}
	}

	main := res.Contract
	if main.Deposit != 2400 || main.Amount != 1200 || main.PricingMode != model.PricingModeManual {
		t.Fatalf("main contract deposit=%v amount=%v pricing_mode=%q", main.Deposit, main.Amount, main.PricingMode)
	}
	for _, key := range []string{"rent", "deposit"} {
		if _, ok := main.Data[key]; ok {
			t.Fatalf("main contract data must not contain %q: %+v", key, main.Data)
		}
	}
	if got, ok := main.Data["area_sqm"].(float64); !ok || got != 120 {
		t.Fatalf("main contract area_sqm = %#v", main.Data["area_sqm"])
	}
	historical := res.HistoricalContract
	if historical.Deposit != 0 || historical.Amount != 1000 {
		t.Fatalf("historical contract deposit=%v amount=%v", historical.Deposit, historical.Amount)
	}
	if _, ok := historical.Data["rent"]; ok {
		t.Fatalf("historical contract data must not contain rent: %+v", historical.Data)
	}

	// 续签草稿：DEMO-2025-001 是手工金额合同（manual/1000/1 件资产），续签
	// 保留原金额与口径，并把标题旧年度替换为续签年度（issue #189）。
	renewal, err := a.Service.RenewalDraft(ctx, historical.ID)
	if err != nil {
		t.Fatalf("historical renewal draft: %v", err)
	}
	if renewal.Source.PricingMode != model.PricingModeManual ||
		renewal.Input.PricingMode != model.PricingModeManual {
		t.Fatalf("historical renewal pricing mode source=%q input=%q, want manual",
			renewal.Source.PricingMode, renewal.Input.PricingMode)
	}
	if renewal.Input.Amount != 1000 {
		t.Fatalf("historical renewal amount = %v, want 1000", renewal.Input.Amount)
	}
	wantRenewalTitleSuffix := fmt.Sprintf("（%d 年）", renewal.Input.Year)
	if strings.Contains(renewal.Input.Title, "2025 年") ||
		!strings.HasSuffix(renewal.Input.Title, wantRenewalTitleSuffix) {
		t.Fatalf("historical renewal title = %q, want suffix %q without 2025 年",
			renewal.Input.Title, wantRenewalTitleSuffix)
	}
	if renewal.Input.LeaseStart != "2026-01-10" || renewal.Input.LeaseEnd != "2026-12-31" {
		t.Fatalf("historical renewal lease = %s ~ %s, want 2026-01-10 ~ 2026-12-31",
			renewal.Input.LeaseStart, renewal.Input.LeaseEnd)
	}
	renewed, _, err := a.Service.SaveContract(ctx, renewal.Input)
	if err != nil {
		t.Fatalf("save historical renewal: %v", err)
	}
	if renewed.PricingMode != model.PricingModeManual || renewed.Amount != 1000 {
		t.Fatalf("saved historical renewal pricing_mode=%q amount=%v, want manual/1000",
			renewed.PricingMode, renewed.Amount)
	}

	if strings.Contains(res.Template.HTML, ".Data.rent") || strings.Contains(res.Template.HTML, ".Data.deposit") {
		t.Fatalf("template still references legacy data keys: %s", res.Template.HTML)
	}
	vars := map[string]bool{}
	for _, key := range res.Template.Variables {
		vars[key] = true
	}
	if vars["rent"] || vars["deposit"] || !vars["address"] {
		t.Fatalf("template variables = %v", res.Template.Variables)
	}

	render := func(contract model.Contract) string {
		t.Helper()
		out, err := pdfdoc.ExecuteTemplate(res.Template.HTML, pdfdoc.TemplateData{
			Contract:   contract,
			PartyA:     &res.PartyA,
			PartyB:     &res.PartyB,
			Signatures: []model.Signature{res.Signature},
			Data:       res.Contract.Data,
		})
		if err != nil {
			t.Fatalf("render template: %v", err)
		}
		return out
	}
	rendered := render(main)
	for _, want := range []string{
		"<tr><td>月租金</td><td>1,200.00 元</td></tr>",
		"<tr><td>押金</td><td>2,400.00 元</td></tr>",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("rendered template missing %q:\n%s", want, rendered)
		}
	}
	zero := main
	zero.Deposit = 0
	zero.Amount = 1000
	renderedZero := render(zero)
	for _, want := range []string{
		"<tr><td>月租金</td><td>1,000.00 元</td></tr>",
		"<tr><td>押金</td><td></td></tr>",
	} {
		if !strings.Contains(renderedZero, want) {
			t.Fatalf("zero-deposit template missing %q:\n%s", want, renderedZero)
		}
	}

	for _, id := range []string{main.ID, historical.ID} {
		cents, found, err := a.Service.PrefillContractRateCents(ctx, id)
		if err != nil || cents != 0 || found {
			t.Fatalf("prefill contract %s = (%d, %v, %v), want (0, false, nil)", id, cents, found, err)
		}
		view, err := a.Service.GetContractBilling(ctx, id)
		if err != nil || view.PrefillFound || view.PrefillCents != 0 || view.PrefillState != "" {
			t.Fatalf("billing view contract %s = %+v err=%v", id, view, err)
		}
		_, err = a.Service.GenerateBills(ctx, service.GenerateBillsInput{ContractID: id, Mode: "whole"})
		if err == nil {
			t.Fatalf("generate bills without rate for %s: expected error", id)
		}
		var be *service.Error
		if !errors.As(err, &be) || be.Code != "invalid_billing_rules" || !strings.Contains(err.Error(), "未获取到有效单价") {
			t.Fatalf("generate bills without rate for %s err = %v", id, err)
		}
	}
	rate := int64(120000)
	bills, err := a.Service.GenerateBills(ctx, service.GenerateBillsInput{ContractID: main.ID, Mode: "whole", RateCents: &rate})
	if err != nil || len(bills) < 1 {
		t.Fatalf("generate bills with manual rate: bills=%d err=%v", len(bills), err)
	}
}

func TestDemoSeedRejectsLegacyDataDir(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := context.Background()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

	for _, in := range demo.DemoFieldInputs() {
		if _, err := a.Service.CreateField(ctx, in); err != nil {
			t.Fatalf("create demo field %s: %v", in.Key, err)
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
	inLedger, inTemplate := true, true
	for _, legacy := range []service.FieldInput{
		{Entity: model.FieldEntityContract, Key: "rent", Label: "月租金", Type: model.FieldTypeMoney, InLedger: &inLedger, InTemplate: &inTemplate},
		{Entity: model.FieldEntityContract, Key: "deposit", Label: "押金", Type: model.FieldTypeMoney, InLedger: &inLedger, InTemplate: &inTemplate},
	} {
		if _, err := a.Service.CreateField(ctx, legacy); err != nil {
			t.Fatalf("create legacy field %s: %v", legacy.Key, err)
		}
	}

	if err := a.Store.PutTemplate(ctx, &model.Template{
		ID:   "demo-template-basic",
		Name: "房屋租赁合同（示例）",
		HTML: "<p>旧模板</p>",
	}); err != nil {
		t.Fatalf("put legacy template: %v", err)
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
	assetIDs := [2]string{}
	for i, in := range demo.DemoAssetInputs() {
		asset, _, err := a.Service.SaveAsset(ctx, in)
		if err != nil {
			t.Fatalf("save demo asset %d: %v", i, err)
		}
		assetIDs[i] = asset.ID
	}

	mainInput, _ := demo.DemoContractInputs("demo-template-basic", partyA.ID, partyB.ID, "assets/signatures/demo-signature.png", assetIDs)
	mainInput.Deposit = 0
	mainInput.Data["rent"] = 1200
	mainInput.Data["deposit"] = 2400
	legacy, _, err := a.Service.SaveContract(ctx, mainInput)
	if err != nil {
		t.Fatalf("save legacy contract: %v", err)
	}
	if legacy.Deposit != 0 || legacy.Status != model.ContractActive {
		t.Fatalf("legacy contract deposit=%v status=%q", legacy.Deposit, legacy.Status)
	}

	if _, err := demo.Seed(ctx, a, now); err == nil {
		t.Fatal("reseed over legacy data dir succeeded, want immutable_content")
	} else {
		var be *service.Error
		if !errors.As(err, &be) || be.Code != "immutable_content" || !strings.Contains(err.Error(), "合同已签订，内容不可修改") {
			t.Fatalf("reseed err = %v", err)
		}
	}

	detail, err := a.Reader.GetContractDetail(ctx, legacy.ID)
	if err != nil {
		t.Fatalf("get legacy contract detail: %v", err)
	}
	if detail.Contract.Deposit != 0 || detail.Contract.Amount != 1200 || detail.Contract.Status != model.ContractActive {
		t.Fatalf("legacy contract after reseed = deposit %v amount %v status %q",
			detail.Contract.Deposit, detail.Contract.Amount, detail.Contract.Status)
	}
	if got, ok := detail.Contract.Data["rent"].(float64); !ok || got != 1200 {
		t.Fatalf("legacy contract data rent = %#v", detail.Contract.Data["rent"])
	}
	if got, ok := detail.Contract.Data["deposit"].(float64); !ok || got != 2400 {
		t.Fatalf("legacy contract data deposit = %#v", detail.Contract.Data["deposit"])
	}
	contracts, err := a.Service.ListContracts(ctx, model.ListFilter{Limit: 50})
	if err != nil {
		t.Fatalf("list contracts: %v", err)
	}
	if contracts.Total != 1 || len(contracts.Items) != 1 {
		t.Fatalf("contracts after reseed = %d/%d, want 1", contracts.Total, len(contracts.Items))
	}
}

func demoPDFText(t *testing.T, path string) string {
	t.Helper()
	f, r, err := ledongthucpdf.Open(path)
	if err != nil {
		t.Fatalf("open demo pdf: %v", err)
	}
	defer f.Close()
	var b strings.Builder
	for i := 1; i <= r.NumPage(); i++ {
		page := r.Page(i)
		if page.V.IsNull() {
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			t.Fatalf("extract demo pdf text page %d: %v", i, err)
		}
		b.WriteString(text)
	}
	return strings.Join(strings.Fields(b.String()), "")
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

func TestResetDataDirPreservesJournalAndImportedTemplates(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	if _, err := demo.Seed(ctx, a, now); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a.Close()

	journal := "## 第 1 轮\n- 场景：旧场景\n"
	if err := os.WriteFile(filepath.Join(dir, "journal.md"), []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	userTemplate := filepath.Join(dir, "templates", "user-imported.html")
	if err := os.WriteFile(userTemplate, []byte("<html>user</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := demo.ResetDataDir(dir); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "journal.md")); err != nil || string(got) != journal {
		t.Fatalf("journal after reset = %q, err = %v", got, err)
	}
	if _, err := os.Stat(userTemplate); err != nil {
		t.Fatalf("imported template removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tengshou.db")); !os.IsNotExist(err) {
		t.Fatalf("database still exists after reset: %v", err)
	}
	if err := demo.ResetDataDir(filepath.Join(dir, "nonexistent")); err == nil {
		t.Fatal("reset on non-demo dir should fail")
	}
	a, err = app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := demo.Seed(ctx, a, now); err != nil {
		t.Fatalf("re-seed after reset: %v", err)
	}
}
