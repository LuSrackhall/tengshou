package store_test

// S2 迁移（0022）测试：旧库升级后 contract_assets 必须按旧 asset_id 回填
// 一条快照（租金取迁移时的资产配置），旧合同的金额/动态字段/摘要输入
// 不被改写，新列取默认值。

import (
	"context"
	"database/sql"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// rewindToV21 turns a freshly migrated database back into the 0021 shape:
// no contract_assets table, no S2 contract columns and migration 22 unlogged,
// so reopening the store replays 0022 against the seeded legacy rows.
func rewindToV21(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP TABLE IF EXISTS contract_assets`); err != nil {
		t.Fatalf("drop contract_assets: %v", err)
	}
	for _, column := range []string{"termination_receivable", "deposit", "pricing_mode"} {
		if _, err := db.Exec(`ALTER TABLE contracts DROP COLUMN ` + column); err != nil {
			t.Fatalf("drop %s: %v", column, err)
		}
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = 22`); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationBackfillsContractAssets(t *testing.T) {
	st, path := openStore(t)
	ctx := context.Background()
	asset := model.Asset{Name: "回填房产", RentScheme: model.RentSchemeDailyToMonth, DailyRent: 150}
	putTestAsset(t, st, &asset)
	contract := model.Contract{
		Title: "迁移前合同", Year: 2025, Status: model.ContractActive,
		AssetID: asset.ID, Amount: 5000,
		Data: map[string]any{"rent": 5000.0},
	}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	st.Close()

	rewindToV21(t, path)

	upgraded, err := store.Open(path)
	if err != nil {
		t.Fatalf("upgrade v21 database: %v", err)
	}
	defer upgraded.Close()
	if v, _ := upgraded.SchemaVersion(); v != store.LatestSchemaVersion() {
		t.Fatalf("schema version = %d, want %d", v, store.LatestSchemaVersion())
	}
	rd := mustReader(t, upgraded)
	got, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 旧合同金额与内容不变，计价模式默认 manual、押金 0、未结算。
	if got.Amount != 5000 || got.Data["rent"] != 5000.0 {
		t.Fatalf("legacy contract changed by migration: %+v", got)
	}
	if got.PricingMode != model.PricingModeManual || got.Deposit != 0 || got.TerminationReceivable != nil {
		t.Fatalf("new columns not defaulted: mode=%q deposit=%v receivable=%v",
			got.PricingMode, got.Deposit, got.TerminationReceivable)
	}
	// 回填一条快照：租金取迁移时的资产配置，应收金额留 0（manual 不重算）。
	if len(got.Assets) != 1 {
		t.Fatalf("backfilled assets = %+v", got.Assets)
	}
	backfilled := got.Assets[0]
	if backfilled.AssetID != asset.ID || backfilled.Position != 0 {
		t.Fatalf("backfilled link = %+v", backfilled)
	}
	if backfilled.RentScheme != model.RentSchemeDailyToMonth || backfilled.DailyRent != 150 {
		t.Fatalf("backfilled snapshot = %+v, want migration-time archive rent", backfilled)
	}
	if backfilled.Amount != 0 {
		t.Fatalf("backfilled amount = %v, want 0 (manual contract)", backfilled.Amount)
	}
	// 旧列保留为兼容镜像。
	if got.AssetID != asset.ID {
		t.Fatalf("legacy asset_id = %q", got.AssetID)
	}
}

// TestMigrationBackfillsDanglingAssetID pins the LEFT JOIN fallback: a legacy
// contract whose asset_id points at a deleted archive still gets a link row
// with the default scheme and zero rents instead of being dropped.
func TestMigrationBackfillsDanglingAssetID(t *testing.T) {
	st, path := openStore(t)
	ctx := context.Background()
	contract := model.Contract{Title: "悬空回填合同", AssetID: "ast_gone"}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	st.Close()

	rewindToV21(t, path)

	upgraded, err := store.Open(path)
	if err != nil {
		t.Fatalf("upgrade v21 database: %v", err)
	}
	defer upgraded.Close()
	rd := mustReader(t, upgraded)
	got, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Assets) != 1 {
		t.Fatalf("dangling backfill = %+v", got.Assets)
	}
	link := got.Assets[0]
	if link.AssetID != "ast_gone" || link.RentScheme != model.RentSchemeNaturalMonth ||
		link.MonthlyRent != 0 || link.Amount != 0 {
		t.Fatalf("dangling backfill row = %+v", link)
	}
}
