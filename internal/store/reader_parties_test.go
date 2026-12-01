package store_test

import (
	"context"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// 档案列表搜索（te-x3jvk）：q 覆盖 party_documents 的全部证件号码，
// 不只是派生 id_number 的主证件号。
func TestListPartiesSearchesAllDocumentNumbers(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	target := &model.Party{
		Kind: model.PartyPerson,
		Name: "多证件搜索对象",
		Documents: []model.PartyDocument{
			{Type: model.PartyDocIDCard, Number: "110101199001011234", Primary: true},
			{Type: model.PartyDocPassport, Number: "E90000001"},
		},
	}
	if err := st.PutParty(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := st.PutParty(ctx, &model.Party{
		Kind: model.PartyPerson, Name: "无关档案", IDNumber: "110101199001015678",
	}); err != nil {
		t.Fatal(err)
	}
	reader := mustReader(t, st)

	// 非主证件的护照号也能搜索命中。
	cases := map[string]string{
		"non-primary passport": "E90000001",
		"primary id_card":      "110101199001011234",
	}
	for name, query := range cases {
		got, err := reader.ListParties(ctx, model.ListFilter{Query: query})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got.Items) != 1 || got.Items[0].ID != target.ID {
			t.Fatalf("%s items = %+v, total = %d", name, got.Items, got.Total)
		}
	}
}
