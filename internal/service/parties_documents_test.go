package service_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

func TestSavePartyPersistsTypedDocuments(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyOrganization, Name: "多证件单位",
		Documents: []service.PartyDocumentInput{
			{Type: model.PartyDocCreditCode, Number: " 91330100TYPED01 ", Primary: true},
			{Type: model.PartyDocIDCard, Number: "110101199001010011"},
		},
	})
	if err != nil {
		t.Fatalf("save typed documents: %v", err)
	}
	if party.IDNumber != "91330100TYPED01" {
		t.Fatalf("derived id_number = %q", party.IDNumber)
	}
	got, err := rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Documents) != 2 {
		t.Fatalf("documents = %+v, want 2", got.Documents)
	}
	byType := map[string]model.PartyDocument{}
	for _, doc := range got.Documents {
		byType[doc.Type] = doc
	}
	if doc := byType[model.PartyDocCreditCode]; !doc.Primary || doc.Number != "91330100TYPED01" || doc.ID == "" {
		t.Fatalf("credit code document = %+v", doc)
	}
	if doc := byType[model.PartyDocIDCard]; doc.Primary || doc.Number != "110101199001010011" {
		t.Fatalf("id card document = %+v", doc)
	}
}

func TestSavePartyFallsBackToLegacyIDNumber(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyOrganization, Name: "兼容单值单位",
		IDNumber: "91330100LEGACY01", RequireIDNumber: true,
	})
	if err != nil {
		t.Fatalf("legacy single value: %v", err)
	}
	got, err := rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Documents) != 1 {
		t.Fatalf("fallback documents = %+v", got.Documents)
	}
	doc := got.Documents[0]
	if doc.Type != model.PartyDocCreditCode || doc.Number != "91330100LEGACY01" || !doc.Primary {
		t.Fatalf("fallback document = %+v", doc)
	}
}

func TestSavePartyValidatesDocuments(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	cases := []struct {
		name      string
		documents []service.PartyDocumentInput
		field     string
		message   string
	}{
		{
			name: "multiple primaries",
			documents: []service.PartyDocumentInput{
				{Type: model.PartyDocIDCard, Number: "110101199001010021", Primary: true},
				{Type: model.PartyDocPassport, Number: "E12345678", Primary: true},
			},
			field: "documents", message: "只能指定一条主证件",
		},
		{
			name: "no primary",
			documents: []service.PartyDocumentInput{
				{Type: model.PartyDocIDCard, Number: "110101199001010022"},
			},
			field: "documents", message: "请指定一条主证件",
		},
		{
			name: "unknown type",
			documents: []service.PartyDocumentInput{
				{Type: "driver_license", Number: "X", Primary: true},
			},
			field: "documents", message: "不在内置枚举内",
		},
		{
			name: "blank number",
			documents: []service.PartyDocumentInput{
				{Type: model.PartyDocIDCard, Number: "   ", Primary: true},
			},
			field: "documents", message: "不能为空",
		},
	}
	for _, tc := range cases {
		_, _, err := svc.SaveParty(ctx, service.PartyInput{
			Kind: model.PartyPerson, Name: tc.name, Documents: tc.documents,
		})
		var validation *service.ValidationErrors
		if !errors.As(err, &validation) {
			t.Fatalf("%s: err = %v, want validation error", tc.name, err)
		}
		found := false
		for _, item := range validation.Items {
			if item.Field == tc.field && strings.Contains(item.Message, tc.message) {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: validation items = %+v", tc.name, validation.Items)
		}
	}
	// Creating without any document and without the require flag stays allowed
	// for bulk paths; the archive surface sets the flag.
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "批量建档无证件",
	}); err != nil {
		t.Fatalf("bulk create without documents: %v", err)
	}
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "界面建档无证件", RequireIDNumber: true,
	}); err == nil || !strings.Contains(err.Error(), "证件号") {
		t.Fatalf("require flag should demand one document, got %v", err)
	}
}

func TestSavePartyDuplicateDocumentIsTypeAware(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "甲",
		Documents: []service.PartyDocumentInput{
			{Type: model.PartyDocIDCard, Number: "SHARED-NUMBER-01", Primary: true},
		},
	}); err != nil {
		t.Fatalf("create first: %v", err)
	}
	// The same digits as another document type are a different document.
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "乙",
		Documents: []service.PartyDocumentInput{
			{Type: model.PartyDocCreditCode, Number: "SHARED-NUMBER-01", Primary: true},
		},
	}); err != nil {
		t.Fatalf("same number, different type should pass: %v", err)
	}
	_, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyOrganization, Name: "丙",
		Documents: []service.PartyDocumentInput{
			{Type: model.PartyDocCreditCode, Number: "SHARED-NUMBER-01", Primary: true},
		},
	})
	if code := businessCode(t, err); code != "duplicate_document" {
		t.Fatalf("duplicate code = %q, want duplicate_document", code)
	}
}

func TestPartyRepresentativeRules(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	person, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "负责人",
		IDNumber: "110101198001010033",
	})
	if err != nil {
		t.Fatal(err)
	}
	org, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyOrganization, Name: "公司", IDNumber: "91330100REP00001",
		RepPartyID: person.ID,
	})
	if err != nil {
		t.Fatalf("save representative: %v", err)
	}
	if org.RepPartyID != person.ID {
		t.Fatalf("rep_party_id = %q, want %q", org.RepPartyID, person.ID)
	}

	assertRepValidation := func(t *testing.T, err error, want string) {
		t.Helper()
		var validation *service.ValidationErrors
		if !errors.As(err, &validation) {
			t.Fatalf("err = %v, want validation message %q", err, want)
		}
		for _, item := range validation.Items {
			if item.Field == "rep_party_id" && strings.Contains(item.Message, want) {
				return
			}
		}
		t.Fatalf("representative validation items = %+v, want %q", validation.Items, want)
	}

	// A unit cannot be another unit's representative.
	_, _, err = svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyOrganization, Name: "另一家公司", IDNumber: "91330100REP00002",
		RepPartyID: org.ID,
	})
	assertRepValidation(t, err, "个人档案")

	// 负责人不能指向档案自身。
	_, _, err = svc.SaveParty(ctx, service.PartyInput{
		ID: org.ID, Kind: model.PartyOrganization, Name: "公司",
		IDNumber: "91330100REP00001", RepPartyID: org.ID,
	})
	assertRepValidation(t, err, "不能指向档案自身")

	// 负责人档案不存在时按字段错误返回，不静默置空。
	_, _, err = svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "无负责人", IDNumber: "110101198001010099",
		RepPartyID: "pty_missing",
	})
	assertRepValidation(t, err, "负责人档案不存在")

	// Deleting the representative clears the organization's link.
	if err := svc.DeleteParty(ctx, person.ID); err != nil {
		t.Fatalf("delete representative: %v", err)
	}
	reloaded, err := rd.GetParty(ctx, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.RepPartyID != "" {
		t.Fatalf("rep_party_id after delete = %q, want empty", reloaded.RepPartyID)
	}
}

func TestUpdatePartyReplacesDocuments(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyOrganization, Name: "替换证件",
		Documents: []service.PartyDocumentInput{
			{Type: model.PartyDocCreditCode, Number: "91330100BEFORE01", Primary: true},
			{Type: model.PartyDocIDCard, Number: "110101199001010044"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, _, err := svc.SaveParty(ctx, service.PartyInput{
		ID: party.ID, Kind: model.PartyOrganization, Name: "替换证件",
		Documents: []service.PartyDocumentInput{
			{Type: model.PartyDocPassport, Number: "E98765432", Primary: true},
		},
	})
	if err != nil {
		t.Fatalf("update documents: %v", err)
	}
	if updated.IDNumber != "E98765432" {
		t.Fatalf("derived id_number after update = %q", updated.IDNumber)
	}
	got, err := rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Documents) != 1 || got.Documents[0].Type != model.PartyDocPassport {
		t.Fatalf("documents after update = %+v", got.Documents)
	}

	// An omitted documents list falls back to the legacy single-value path.
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		ID: party.ID, Kind: model.PartyOrganization, Name: "替换证件", IDNumber: "91330100AFTER01",
	}); err != nil {
		t.Fatalf("legacy update: %v", err)
	}
	legacy, err := rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy.Documents) != 1 || legacy.Documents[0].Type != model.PartyDocCreditCode ||
		legacy.Documents[0].Number != "91330100AFTER01" {
		t.Fatalf("legacy fallback documents = %+v", legacy.Documents)
	}
}

// Enrollment accepts an explicitly chosen document type and dedupes on the
// (type, number) pair.
func TestEnrollPartyUsesSubmittedDocType(t *testing.T) {
	svc, rd, _ := openService(t)
	svc.SetDataDir(t.TempDir())
	ctx := context.Background()
	sigPNG := testPNG(t, 12, 6)
	sum := sha256.Sum256(sigPNG)
	party, err := svc.EnrollParty(ctx, service.EnrollPartyInput{
		Kind:            "person",
		Name:            "护照租户",
		DocType:         model.PartyDocPassport,
		IDNumber:        "E12345678",
		IDFront:         testPNG(t, 20, 12),
		IDBack:          testPNG(t, 20, 12),
		SignaturePNG:    sigPNG,
		SignatureSHA256: hex.EncodeToString(sum[:]),
		SignatureWidth:  30,
		SignatureHeight: 10,
	})
	if err != nil {
		t.Fatalf("enroll with passport: %v", err)
	}
	got, err := rd.GetParty(ctx, party.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Documents) != 1 || got.Documents[0].Type != model.PartyDocPassport ||
		got.Documents[0].Number != "E12345678" || !got.Documents[0].Primary {
		t.Fatalf("enrolled documents = %+v", got.Documents)
	}
	if got.IDNumber != "E12345678" {
		t.Fatalf("enrolled derived id_number = %q", got.IDNumber)
	}
	// Same number under another type is not a duplicate.
	if _, _, err := svc.SaveParty(ctx, service.PartyInput{
		Kind: model.PartyPerson, Name: "身份证同号",
		Documents: []service.PartyDocumentInput{
			{Type: model.PartyDocIDCard, Number: "E12345678", Primary: true},
		},
	}); err != nil {
		t.Fatalf("same number under id_card should pass: %v", err)
	}
}
