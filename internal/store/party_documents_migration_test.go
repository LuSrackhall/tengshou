package store_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// TestMigrationBackfillsPartyDocuments simulates a v19 database (no
// party_documents table, no rep_party_id column) and replays the v20
// migration: every non-empty id_number becomes one primary document whose type
// follows the archive kind; empty archives get no rows; the derived column and
// the old value are preserved.
func TestMigrationBackfillsPartyDocuments(t *testing.T) {
	st, path := openStore(t)
	ctx := context.Background()
	person := model.Party{Kind: model.PartyPerson, Name: "旧版个人", IDNumber: "110101199001010011"}
	org := model.Party{Kind: model.PartyOrganization, Name: "旧版单位", IDNumber: "91330100LEGACY20"}
	empty := model.Party{Kind: model.PartyPerson, Name: "无证件旧档"}
	for _, party := range []*model.Party{&person, &org, &empty} {
		if err := st.PutParty(ctx, party); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()

	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`DELETE FROM schema_migrations WHERE version = 20`,
		`DROP TABLE party_documents`,
		`ALTER TABLE parties DROP COLUMN rep_party_id`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("rewind v19: %v", err)
		}
	}
	db.Close()

	upgraded, err := store.Open(path)
	if err != nil {
		t.Fatalf("upgrade v19 database: %v", err)
	}
	defer upgraded.Close()
	if v, _ := upgraded.SchemaVersion(); v != store.LatestSchemaVersion() {
		t.Fatalf("schema version = %d, want %d", v, store.LatestSchemaVersion())
	}
	reader := mustReader(t, upgraded)

	cases := []struct {
		id      string
		docType string
		want    string
	}{
		{person.ID, model.PartyDocIDCard, "110101199001010011"},
		{org.ID, model.PartyDocCreditCode, "91330100LEGACY20"},
	}
	for _, tc := range cases {
		got, err := reader.GetParty(ctx, tc.id)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Documents) != 1 {
			t.Fatalf("%s documents = %+v, want 1", got.Name, got.Documents)
		}
		doc := got.Documents[0]
		if doc.Type != tc.docType || doc.Number != tc.want || !doc.Primary || doc.ID == "" {
			t.Fatalf("%s backfilled document = %+v", got.Name, doc)
		}
		if got.IDNumber != tc.want {
			t.Fatalf("%s id_number = %q, want %q", got.Name, got.IDNumber, tc.want)
		}
		if got.RepPartyID != "" {
			t.Fatalf("%s rep_party_id = %q, want empty", got.Name, got.RepPartyID)
		}
	}
	gotEmpty, err := reader.GetParty(ctx, empty.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotEmpty.Documents) != 0 {
		t.Fatalf("empty archive documents = %+v, want none", gotEmpty.Documents)
	}

	field, err := reader.GetFieldByKey(ctx, model.FieldEntityParty, model.FieldPartyIDNo)
	if err != nil {
		t.Fatal(err)
	}
	if field.Note != "主证件号（派生）" {
		t.Fatalf("id_number note = %q, want 主证件号（派生）", field.Note)
	}

	// Reopening an already migrated database is idempotent.
	upgraded.Close()
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen migrated database: %v", err)
	}
	defer reopened.Close()
	again, err := mustReader(t, reopened).GetParty(ctx, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Documents) != 1 || again.Documents[0].Type != model.PartyDocCreditCode {
		t.Fatalf("documents lost after reopen: %+v", again.Documents)
	}
}

// TestPartyDocumentsPersistence pins replace-on-save semantics, the single
// primary index, cascade deletion and representative clearing.
func TestPartyDocumentsPersistence(t *testing.T) {
	st, path := openStore(t)
	ctx := context.Background()
	reader := mustReader(t, st)

	rep := model.Party{
		Kind: model.PartyPerson, Name: "法定代表人",
		Documents: []model.PartyDocument{{
			Type: model.PartyDocIDCard, Number: "110101198001010010", Primary: true,
		}},
	}
	if err := st.PutParty(ctx, &rep); err != nil {
		t.Fatal(err)
	}
	org := model.Party{
		Kind: model.PartyOrganization, Name: "示例单位", RepPartyID: rep.ID,
		Documents: []model.PartyDocument{
			{Type: model.PartyDocCreditCode, Number: "91330100DOCS0001", Primary: true},
			{Type: model.PartyDocIDCard, Number: "110101199001010019"},
		},
	}
	if err := st.PutParty(ctx, &org); err != nil {
		t.Fatal(err)
	}
	got, err := reader.GetParty(ctx, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Documents) != 2 {
		t.Fatalf("documents = %+v, want 2", got.Documents)
	}
	// Primary documents come first for simple displays.
	if !got.Documents[0].Primary || got.Documents[0].Type != model.PartyDocCreditCode {
		t.Fatalf("primary document should sort first: %+v", got.Documents)
	}
	if got.IDNumber != "91330100DOCS0001" {
		t.Fatalf("derived id_number = %q", got.IDNumber)
	}
	if got.RepPartyID != rep.ID {
		t.Fatalf("rep_party_id = %q, want %q", got.RepPartyID, rep.ID)
	}

	// Replace semantics: drop the ID-card row, keep the credit code.
	got.Documents = got.Documents[:1]
	got.Documents[0].Number = "91330100DOCS0002"
	if err := st.PutParty(ctx, &got); err != nil {
		t.Fatal(err)
	}
	replaced, err := reader.GetParty(ctx, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(replaced.Documents) != 1 || replaced.Documents[0].Number != "91330100DOCS0002" {
		t.Fatalf("document replacement = %+v", replaced.Documents)
	}
	if replaced.IDNumber != "91330100DOCS0002" {
		t.Fatalf("derived id_number after replace = %q", replaced.IDNumber)
	}

	// The partial unique index keeps at most one primary per party.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		INSERT INTO party_documents (id, party_id, doc_type, doc_number, is_primary, created_at, updated_at)
		VALUES ('pdoc_dup_primary', ?, 'passport', 'P1234567', 1, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		org.ID)
	if err == nil {
		t.Fatal("second primary document must be rejected by the unique index")
	}
	db.Close()

	// Deleting the representative clears the organization's link and removes
	// the representative's own documents.
	if err := st.DeleteParty(ctx, rep.ID); err != nil {
		t.Fatal(err)
	}
	afterDelete, err := reader.GetParty(ctx, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterDelete.RepPartyID != "" {
		t.Fatalf("rep_party_id after delete = %q, want empty", afterDelete.RepPartyID)
	}
	if len(afterDelete.Documents) != 1 {
		t.Fatalf("organization documents changed by rep delete: %+v", afterDelete.Documents)
	}
	var remaining int
	db2, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if err := db2.QueryRow(`SELECT COUNT(*) FROM party_documents WHERE party_id = ?`, rep.ID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("documents left after party delete = %d", remaining)
	}
}
