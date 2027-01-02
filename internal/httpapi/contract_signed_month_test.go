package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/xuri/excelize/v2"
)

type signedMonthAPIFixture struct {
	partyBID      string
	partyOtherBID string
}

// seedSignedMonthAPIContracts 在空库上直接写 3 份合同（不走 service 创建，避免
// 模板/租期/资产必填校验）；标题与相对方名均不含 "2026-11" 子串，保证 q 断言有效。
func seedSignedMonthAPIContracts(t *testing.T, f *fixture) signedMonthAPIFixture {
	t.Helper()
	ctx := context.Background()
	partyB := model.Party{Kind: model.PartyPerson, Name: "张三"}
	partyOtherB := model.Party{Kind: model.PartyPerson, Name: "李四"}
	if err := f.store.PutParty(ctx, &partyB); err != nil {
		t.Fatalf("put partyB: %v", err)
	}
	if err := f.store.PutParty(ctx, &partyOtherB); err != nil {
		t.Fatalf("put partyOtherB: %v", err)
	}
	rows := []model.Contract{
		{ContractNo: "DEMO-2026-001", Title: "幸福村 3 组房屋租赁合同", Year: 2026, SignedOn: "2026-11-22", Status: model.ContractActive, PartyBID: partyB.ID},
		{ContractNo: "DEMO-2025-001", Title: "幸福村 5 组房屋租赁合同", Year: 2025, SignedOn: "2025-01-05", Status: model.ContractActive, PartyBID: partyB.ID},
		{ContractNo: "HT-2026-12-DRAFT", Title: "幸福村 7 组房屋租赁合同（草稿）", Year: 2026, SignedOn: "2026-12-05", Status: model.ContractDraft, PartyBID: partyOtherB.ID},
	}
	for i := range rows {
		if err := f.store.PutContract(ctx, &rows[i]); err != nil {
			t.Fatalf("put contract %s: %v", rows[i].ContractNo, err)
		}
	}
	return signedMonthAPIFixture{partyBID: partyB.ID, partyOtherBID: partyOtherB.ID}
}

func getContractList(t *testing.T, f *fixture, path string, auth bool) model.List[model.Contract] {
	t.Helper()
	resp, body := f.get(t, path, auth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d body = %s", path, resp.StatusCode, body)
	}
	var page model.List[model.Contract]
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatalf("decode %s: %v (body=%s)", path, err, body)
	}
	return page
}

func assertAPIContractNos(t *testing.T, label string, page model.List[model.Contract], wantTotal int, wantNos ...string) {
	t.Helper()
	want := append([]string(nil), wantNos...)
	sort.Strings(want)
	nos := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		nos = append(nos, item.ContractNo)
	}
	sort.Strings(nos)
	if page.Total != wantTotal || len(nos) != len(want) {
		t.Fatalf("%s: total=%d items=%v, want total=%d items=%v", label, page.Total, nos, wantTotal, want)
	}
	for i := range want {
		if nos[i] != want[i] {
			t.Fatalf("%s: items=%v, want %v", label, nos, want)
		}
	}
}

func TestAppContractsSignedMonthFilter(t *testing.T) {
	f := newFixtureWithOptions(t, fixtureOptions{empty: true})
	ids := seedSignedMonthAPIContracts(t, f)

	t.Run("signed_month 命中单月", func(t *testing.T) {
		page := getContractList(t, f, "/app/api/v1/contracts?limit=50&signed_month=2026-11", false)
		assertAPIContractNos(t, "signed_month=2026-11", page, 1, "DEMO-2026-001")
	})

	t.Run("year 与 signed_month 以 AND 叠加", func(t *testing.T) {
		empty := getContractList(t, f, "/app/api/v1/contracts?limit=50&year=2026&signed_month=2025-01", false)
		assertAPIContractNos(t, "year=2026&signed_month=2025-01", empty, 0)
		both := getContractList(t, f, "/app/api/v1/contracts?limit=50&year=2026&signed_month=2026-11", false)
		assertAPIContractNos(t, "year=2026&signed_month=2026-11", both, 1, "DEMO-2026-001")
	})

	t.Run("q 不匹配 signed_on", func(t *testing.T) {
		page := getContractList(t, f, "/app/api/v1/contracts?limit=50&year=2026&q=2026-11", false)
		assertAPIContractNos(t, "q=2026-11", page, 0)
	})

	t.Run("空值或非法 signed_month 忽略并返回全量", func(t *testing.T) {
		for _, path := range []string{
			"/app/api/v1/contracts?limit=50&signed_month=bad",
			"/app/api/v1/contracts?limit=50&signed_month=2026-13",
			"/app/api/v1/contracts?limit=50&signed_month=",
			"/app/api/v1/contracts?limit=50",
		} {
			page := getContractList(t, f, path, false)
			assertAPIContractNos(t, path, page, 3, "DEMO-2026-001", "DEMO-2025-001", "HT-2026-12-DRAFT")
		}
	})

	t.Run("status 与 signed_month 叠加", func(t *testing.T) {
		page := getContractList(t, f, "/app/api/v1/contracts?limit=50&signed_month=2026-11&status=draft", false)
		assertAPIContractNos(t, "signed_month=2026-11&status=draft", page, 0)
		draft := getContractList(t, f, "/app/api/v1/contracts?limit=50&signed_month=2026-12&status=draft", false)
		assertAPIContractNos(t, "signed_month=2026-12&status=draft", draft, 1, "HT-2026-12-DRAFT")
	})

	t.Run("party_id 与 signed_month 叠加", func(t *testing.T) {
		page := getContractList(t, f, "/app/api/v1/contracts?limit=50&signed_month=2026-12&party_id="+ids.partyOtherBID, false)
		assertAPIContractNos(t, "signed_month=2026-12&party_id=other", page, 1, "HT-2026-12-DRAFT")
		miss := getContractList(t, f, "/app/api/v1/contracts?limit=50&signed_month=2026-12&party_id="+ids.partyBID, false)
		assertAPIContractNos(t, "signed_month=2026-12&party_id=b", miss, 0)
	})

	t.Run("只读公共接口同口径", func(t *testing.T) {
		page := getContractList(t, f, "/api/v1/contracts?signed_month=2026-11", true)
		assertAPIContractNos(t, "GET /api/v1/contracts?signed_month=2026-11", page, 1, "DEMO-2026-001")
	})
}

func ledgerContractNumbers(t *testing.T, f *fixture, path string) []string {
	t.Helper()
	resp, body := f.get(t, path, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d body = %s", path, resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "spreadsheetml") {
		t.Fatalf("GET %s content-type = %q, want spreadsheetml", path, ct)
	}
	book, err := excelize.OpenReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("open ledger %s: %v", path, err)
	}
	defer book.Close()
	rows, err := book.GetRows("合同台账")
	if err != nil {
		t.Fatalf("read ledger sheet %s: %v", path, err)
	}
	if len(rows) == 0 {
		t.Fatalf("ledger %s has no header row", path)
	}
	noCol := -1
	for i, header := range rows[0] {
		if strings.TrimSpace(header) == "合同编号" {
			noCol = i
			break
		}
	}
	if noCol < 0 {
		t.Fatalf("ledger %s header = %v, missing 合同编号", path, rows[0])
	}
	nos := make([]string, 0, len(rows)-1)
	for _, row := range rows[1:] {
		if noCol < len(row) {
			nos = append(nos, strings.TrimSpace(row[noCol]))
		}
	}
	sort.Strings(nos)
	return nos
}

func TestAppContractsSignedMonthLedgerExport(t *testing.T) {
	f := newFixtureWithOptions(t, fixtureOptions{empty: true})
	seedSignedMonthAPIContracts(t, f)

	t.Run("导出按 signed_month 过滤", func(t *testing.T) {
		nos := ledgerContractNumbers(t, f, "/app/api/v1/excel/ledger?signed_month=2026-11")
		if len(nos) != 1 || nos[0] != "DEMO-2026-001" {
			t.Fatalf("ledger signed_month=2026-11 contract numbers = %v, want [DEMO-2026-001]", nos)
		}
	})

	t.Run("非法 signed_month 导出全量", func(t *testing.T) {
		nos := ledgerContractNumbers(t, f, "/app/api/v1/excel/ledger?signed_month=bad")
		want := []string{"DEMO-2025-001", "DEMO-2026-001", "HT-2026-12-DRAFT"}
		if len(nos) != len(want) {
			t.Fatalf("ledger signed_month=bad contract numbers = %v, want %v", nos, want)
		}
		for i := range want {
			if nos[i] != want[i] {
				t.Fatalf("ledger signed_month=bad contract numbers = %v, want %v", nos, want)
			}
		}
	})

	t.Run("year 与 signed_month 无交集导出仅表头", func(t *testing.T) {
		nos := ledgerContractNumbers(t, f, "/app/api/v1/excel/ledger?year=2026&signed_month=2025-01")
		if len(nos) != 0 {
			t.Fatalf("ledger year=2026&signed_month=2025-01 contract numbers = %v, want none", nos)
		}
	})
}
