package store_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// TestMigrationAddsPartyIsSelfColumn simulates a database created before the
// party self-flag migration (schema version 18, no is_self column) and checks
// existing party rows default to false and keep the flag after the upgrade. It
// also pins idempotency: opening the upgraded database again must not re-run or
// fail the additive migration.
func TestMigrationAddsPartyIsSelfColumn(t *testing.T) {
	st, path := openStore(t)
	ctx := context.Background()
	legacy := model.Party{
		Kind: model.PartyOrganization, Name: "旧版出租方", IDNumber: "91330100LEGACY19",
	}
	if err := st.PutParty(ctx, &legacy); err != nil {
		t.Fatal(err)
	}
	st.Close()

	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE parties DROP COLUMN is_self`); err != nil {
		t.Fatalf("drop is_self: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = 19`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	upgraded, err := store.Open(path)
	if err != nil {
		t.Fatalf("upgrade v18 database: %v", err)
	}
	defer upgraded.Close()
	if v, _ := upgraded.SchemaVersion(); v != store.LatestSchemaVersion() {
		t.Fatalf("schema version = %d, want %d", v, store.LatestSchemaVersion())
	}
	reader := mustReader(t, upgraded)
	got, err := reader.GetParty(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.IsSelf {
		t.Fatalf("legacy party should default is_self=false: %+v", got)
	}
	got.IsSelf = true
	if err := upgraded.PutParty(ctx, &got); err != nil {
		t.Fatal(err)
	}
	again, err := reader.GetParty(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !again.IsSelf {
		t.Fatalf("is_self did not persist after the upgrade: %+v", again)
	}

	// Reopening an already migrated database keeps the flag and stays idempotent.
	upgraded.Close()
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen migrated database: %v", err)
	}
	defer reopened.Close()
	reloaded, err := mustReader(t, reopened).GetParty(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.IsSelf {
		t.Fatalf("is_self lost after reopen: %+v", reloaded)
	}
}
