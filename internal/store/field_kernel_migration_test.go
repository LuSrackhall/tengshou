package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
	_ "modernc.org/sqlite"
)

// TestMigrationV17FieldKernel rewinds a current database to schema 16 with the
// v0.1/v0.2 shape (type / valid_from / valid_to columns on contracts,
// phone / address / note on parties, all six seeded as built_in=1) and replays
// migration 0017. It pins the kernel redistribution: the six columns are
// dropped, their field definitions become ordinary editable fields, the two
// legacy date field rows are deleted, and existing records survive intact.
func TestMigrationV17FieldKernel(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tengshou.db")

	// Seed one party and one contract through the normal store so the data is
	// shaped exactly like production rows at the moment v17 ships.
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	party := model.Party{Kind: model.PartyPerson, Name: "张三", IDNumber: "11010119900101001X",
		Data: map[string]any{"phone": "13800000001"}}
	if err := st.PutParty(ctx, &party); err != nil {
		t.Fatal(err)
	}
	contract := model.Contract{ContractNo: "HT-2026-0001", Year: 2026, Title: "幸福村房屋租赁合同",
		PartyBID: party.ID, Status: model.ContractActive, SignedOn: "2026-01-01",
		Amount: 1200, Data: map[string]any{"rent": 1200.0}}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	st.Close()

	// Rewind to schema 16: restore the columns and built-in flags that 0017
	// removes, and forget the migration so Open replays it.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	rewind := []string{
		`DELETE FROM schema_migrations WHERE version = 17`,
		// v17 rebuilds the parties table from a fixed column list, so the
		// later additive v19 and v20 migrations must replay after it. v20 also
		// creates party_documents, which has to be dropped along with its
		// migration record before the replay.
		`DELETE FROM schema_migrations WHERE version = 19`,
		`DELETE FROM schema_migrations WHERE version = 20`,
		// v17 按固定列清单重建 contracts，会丢掉 0022 新增的计价列；把 0022
		// 一并退回，让重开数据库时在重建之后补回这些列。
		`DELETE FROM schema_migrations WHERE version = 22`,
		`DROP TABLE party_documents`,
		`ALTER TABLE contracts ADD COLUMN type TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE contracts ADD COLUMN valid_from TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE contracts ADD COLUMN valid_to TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE parties ADD COLUMN phone TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE parties ADD COLUMN address TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE parties ADD COLUMN note TEXT NOT NULL DEFAULT ''`,
		`UPDATE contracts SET type = '房屋租赁', valid_from = '2026-02-01', valid_to = '2027-01-31'`,
		`UPDATE parties SET phone = '13800000001', address = '幸福村 3 组 12 号', note = '老备注'`,
		`UPDATE field_definitions SET built_in = 1, group_name = '' WHERE entity = 'contract' AND key = 'type'`,
		`UPDATE field_definitions SET built_in = 1 WHERE entity = 'party' AND key IN ('phone', 'address', 'note')`,
		`INSERT INTO field_definitions
			(id, entity, key, label, type, required, default_value, options_json,
			 in_ledger, in_template, built_in, archived, sort_order, note, created_at, updated_at)
		 VALUES
			('fd_valid_from', 'contract', 'valid_from', '生效日期', 'date', 0, '', '[]', 1, 1, 1, 0, 80, '', '2026-11-22T00:00:00Z', '2026-11-22T00:00:00Z'),
			('fd_valid_to',   'contract', 'valid_to',   '到期日期', 'date', 0, '', '[]', 1, 1, 1, 0, 90, '', '2026-11-22T00:00:00Z', '2026-11-22T00:00:00Z')`,
	}
	for _, statement := range rewind {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("rewind: %v", err)
		}
	}
	db.Close()

	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("apply field kernel migration: %v", err)
	}
	defer reopened.Close()
	reader := mustReader(t, reopened)

	// Records written before the migration keep their values and data.
	gotContract, err := reader.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotContract.Title != contract.Title || gotContract.ContractNo != "HT-2026-0001" ||
		gotContract.Amount != 1200 || gotContract.Data["rent"] != 1200.0 {
		t.Fatalf("contract changed by migration: %+v", gotContract)
	}
	gotParty, err := reader.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotParty.Name != "张三" || gotParty.Data["phone"] != "13800000001" {
		t.Fatalf("party changed by migration: %+v", gotParty)
	}

	// The six legacy columns are gone from the rebuilt tables.
	assertColumns(t, path, "contracts", []string{"type", "valid_from", "valid_to"}, false)
	assertColumns(t, path, "parties", []string{"phone", "address", "note"}, false)

	// The redistributed fields are ordinary now; the legacy dates are gone.
	typeField, err := reader.GetFieldByKey(ctx, model.FieldEntityContract, "type")
	if err != nil {
		t.Fatal(err)
	}
	if typeField.BuiltIn || typeField.Group != "基本信息" || typeField.SortOrder != 40 {
		t.Fatalf("contract type field = %+v, want ordinary field in 基本信息", typeField)
	}
	for _, key := range []string{"phone", "address", "note"} {
		field, err := reader.GetFieldByKey(ctx, model.FieldEntityParty, key)
		if err != nil {
			t.Fatalf("party field %s: %v", key, err)
		}
		if field.BuiltIn {
			t.Fatalf("party field %s still built-in", key)
		}
	}
	for _, key := range []string{"valid_from", "valid_to"} {
		if _, err := reader.GetFieldByKey(ctx, model.FieldEntityContract, key); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("legacy field %s still present: err=%v", key, err)
		}
	}

	// Schema version advanced and foreign keys stayed consistent after both
	// 12-step rebuilds.
	checkDB, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()
	var version int
	if err := checkDB.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != store.LatestSchemaVersion() {
		t.Fatalf("schema version = %d, want %d", version, store.LatestSchemaVersion())
	}
	rows, err := checkDB.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign_key_check reported violations after migration")
	}
}

// assertColumns fails when the table's columns do or do not include keys.
func assertColumns(t *testing.T, path, table string, keys []string, want bool) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	present := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		present[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if present[key] != want {
			t.Fatalf("%s column %q present = %v, want %v", table, key, present[key], want)
		}
	}
}
