package service

import (
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// 白盒：主体多证件与负责人绑定的校验、求值与告警（te-x3jvk）。
func TestValidateBindingAcceptsPartyDocumentKeys(t *testing.T) {
	contractFields := map[string]model.FieldDefinition{}
	partyFields := map[string]model.FieldDefinition{}
	valid := []string{
		"party_a.doc.credit_code",
		"party_b.doc.id_card",
		"party_a.doc.passport",
		"party_a.rep.name",
		"party_b.rep.name",
		"party_a.rep.doc.id_card",
		"party_b.rep.doc.credit_code",
	}
	for _, key := range valid {
		if err := validateBinding(key, contractFields, partyFields); err != nil {
			t.Fatalf("%s rejected: %v", key, err)
		}
	}
	invalid := map[string]string{
		"party_a.doc.driver_license": "未知的证件类型",
		"party_b.rep.doc.foo":        "未知的负责人证件类型",
		"party_a.rep.number":         "未知的相对方字段",
	}
	for key, want := range invalid {
		err := validateBinding(key, contractFields, partyFields)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s error = %v, want %q", key, err, want)
		}
	}
}

func TestPartyDocumentBindingValues(t *testing.T) {
	rc := &templateRenderContext{
		partyA: &model.Party{
			ID: "a", Kind: model.PartyOrganization, Name: "甲方单位",
			IDNumber: "91330100PRIMARY",
			Documents: []model.PartyDocument{
				{Type: model.PartyDocCreditCode, Number: "91330100PRIMARY", Primary: true},
				{Type: model.PartyDocIDCard, Number: "110101199001010001"},
			},
			RepPartyID: "rep-a",
		},
		repA: &model.Party{
			ID: "rep-a", Kind: model.PartyPerson, Name: "甲方法定代表人",
			Documents: []model.PartyDocument{
				{Type: model.PartyDocIDCard, Number: "110101198001010001", Primary: true},
			},
		},
		partyB: &model.Party{
			ID: "b", Kind: model.PartyPerson, Name: "乙方",
			IDNumber: "110101199001010002",
			Documents: []model.PartyDocument{
				{Type: model.PartyDocPassport, Number: "E00000002", Primary: true},
			},
		},
		partyFields: map[string]model.FieldDefinition{},
	}
	cases := map[string]string{
		"party_a.doc.credit_code":     "91330100PRIMARY",
		"party_a.doc.id_card":         "110101199001010001",
		"party_a.id_number":           "91330100PRIMARY",
		"party_a.rep.name":            "甲方法定代表人",
		"party_a.rep.doc.id_card":     "110101198001010001",
		"party_b.doc.passport":        "E00000002",
		"party_b.rep.name":            "",
		"party_b.rep.doc.id_card":     "",
		"party_a.doc.passport":        "",
		"party_a.doc.not_a_real_type": "",
	}
	for key, want := range cases {
		if got := rc.textValue(key); got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}

	// Pre-migration archives only carry the derived number: it still answers
	// for the kind's default document type.
	legacy := &model.Party{Kind: model.PartyPerson, Name: "旧档案", IDNumber: "110101199001010003"}
	if got := partyDocumentNumber(legacy, model.PartyDocIDCard); got != "110101199001010003" {
		t.Fatalf("legacy id_card fallback = %q", got)
	}
	if got := partyDocumentNumber(legacy, model.PartyDocPassport); got != "" {
		t.Fatalf("legacy passport should be empty, got %q", got)
	}
}

func TestRepBindingWarnings(t *testing.T) {
	partyA := &model.Party{ID: "a", Kind: model.PartyOrganization, Name: "甲方"}
	partyB := &model.Party{ID: "b", Kind: model.PartyPerson, Name: "乙方"}
	rc := &templateRenderContext{
		partyA: partyA,
		partyB: partyB,
		repA: &model.Party{
			ID: "rep-a", Kind: model.PartyPerson, Name: "负责人",
			Documents: []model.PartyDocument{
				{Type: model.PartyDocPassport, Number: "E11111111", Primary: true},
			},
		},
		template: model.Template{Placements: []model.Placement{
			{ID: "pos_rep_name", Type: model.PlacementField, Field: "party_a.rep.name"},
			{ID: "pos_rep_card", Type: model.PlacementField, Field: "party_a.rep.doc.id_card"},
			{ID: "pos_b_rep", Type: model.PlacementField, Field: "party_b.rep.name"},
			{ID: "pos_name", Type: model.PlacementField, Field: "party_a.name"},
		}},
	}
	warnings := rc.repBindingWarnings()
	byID := map[string]string{}
	for _, warning := range warnings {
		byID[warning.PlacementID] = warning.Message
	}
	if _, ok := byID["pos_rep_name"]; ok {
		t.Fatalf("rep.name should not warn when the representative exists: %v", warnings)
	}
	if msg, ok := byID["pos_rep_card"]; !ok || !strings.Contains(msg, "没有该证件") {
		t.Fatalf("missing representative document warning = %v", warnings)
	}
	if msg, ok := byID["pos_b_rep"]; !ok || !strings.Contains(msg, "没有设置负责人") {
		t.Fatalf("missing representative warning = %v", warnings)
	}
	if _, ok := byID["pos_name"]; ok {
		t.Fatalf("plain name binding must not warn: %v", warnings)
	}
}
