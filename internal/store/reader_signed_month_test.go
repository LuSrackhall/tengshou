package store_test

import (
	"context"
	"sort"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// signedMonthFixture 固定 10 条合同夹具：C1–C7 为标准 YYYY-MM-DD，B1–B3 为
// 非标准 signed_on 自由文本（缺日、斜杠、空串），全部经 PutContract 直接落库
// （绕过 service 日期规范化）。
type signedMonthFixture struct {
	p1     model.Party
	p2     model.Party
	total  int
	allNos []string
}

func seedSignedMonthContracts(t *testing.T, st *store.Store) signedMonthFixture {
	t.Helper()
	ctx := context.Background()
	p1 := model.Party{Kind: model.PartyPerson, Name: "甲方租户"}
	p2 := model.Party{Kind: model.PartyPerson, Name: "乙方租户"}
	if err := st.PutParty(ctx, &p1); err != nil {
		t.Fatalf("put party p1: %v", err)
	}
	if err := st.PutParty(ctx, &p2); err != nil {
		t.Fatalf("put party p2: %v", err)
	}
	rows := []model.Contract{
		{ContractNo: "SM-2026-11-A", Title: "十一月月初合同", Year: 2026, Status: model.ContractActive, SignedOn: "2026-11-01", PartyBID: p1.ID},
		{ContractNo: "SM-2026-11-B", Title: "十一月末尾合同", Year: 2026, Status: model.ContractDraft, SignedOn: "2026-11-30", PartyBID: p2.ID},
		{ContractNo: "SM-2026-12-A", Title: "十二月月初合同", Year: 2026, Status: model.ContractActive, SignedOn: "2026-12-01", PartyBID: p1.ID},
		{ContractNo: "SM-2026-10-A", Title: "十月月末合同", Year: 2026, Status: model.ContractActive, SignedOn: "2026-10-31", PartyBID: p1.ID},
		{ContractNo: "SM-2025-11-A", Title: "去年十一月合同", Year: 2025, Status: model.ContractActive, SignedOn: "2025-11-15", PartyBID: p1.ID},
		{ContractNo: "SM-2025-01-A", Title: "去年一月合同", Year: 2025, Status: model.ContractActive, SignedOn: "2025-01-05", PartyBID: p1.ID},
		{ContractNo: "SM-2027-01-A", Title: "跨年次月合同", Year: 2027, Status: model.ContractActive, SignedOn: "2027-01-01", PartyBID: p1.ID},
		// 非标准 signed_on 自由文本行：区间比较不得命中它们。
		{ContractNo: "SM-2026-11-MISSINGDAY", Title: "缺日自由文本合同", Year: 2026, Status: model.ContractActive, SignedOn: "2026-11", PartyBID: p1.ID},
		{ContractNo: "SM-2026-11-SLASH", Title: "斜杠日期合同", Year: 2026, Status: model.ContractActive, SignedOn: "2026/11/22", PartyBID: p1.ID},
		{ContractNo: "SM-2026-11-EMPTY", Title: "空日期合同", Year: 2026, Status: model.ContractActive, SignedOn: "", PartyBID: p1.ID},
	}
	allNos := make([]string, 0, len(rows))
	for i := range rows {
		if err := st.PutContract(ctx, &rows[i]); err != nil {
			t.Fatalf("put contract %s: %v", rows[i].ContractNo, err)
		}
		allNos = append(allNos, rows[i].ContractNo)
	}
	sort.Strings(allNos)
	return signedMonthFixture{p1: p1, p2: p2, total: len(rows), allNos: allNos}
}

func contractNumbers(items []model.Contract) []string {
	nos := make([]string, 0, len(items))
	for _, item := range items {
		nos = append(nos, item.ContractNo)
	}
	sort.Strings(nos)
	return nos
}

func assertContractNumbers(t *testing.T, label string, got []model.Contract, want ...string) {
	t.Helper()
	sorted := append([]string(nil), want...)
	sort.Strings(sorted)
	nos := contractNumbers(got)
	if len(nos) != len(sorted) {
		t.Fatalf("%s: contract numbers = %v, want %v", label, nos, sorted)
	}
	for i := range sorted {
		if nos[i] != sorted[i] {
			t.Fatalf("%s: contract numbers = %v, want %v", label, nos, sorted)
		}
	}
}

func listContracts(t *testing.T, rd *store.Reader, f model.ListFilter) model.List[model.Contract] {
	t.Helper()
	page, err := rd.ListContracts(context.Background(), f)
	if err != nil {
		t.Fatalf("ListContracts(%+v): %v", f, err)
	}
	return page
}

func TestListContractsSignedMonthFilter(t *testing.T) {
	st, _ := openStore(t)
	fixture := seedSignedMonthContracts(t, st)
	rd := mustReader(t, st)

	t.Run("单月区间只命中标准日期且不含非标准 signed_on", func(t *testing.T) {
		page := listContracts(t, rd, model.ListFilter{Limit: 50, SignedMonth: "2026-11"})
		if page.Total != 2 {
			t.Fatalf("total = %d, want 2", page.Total)
		}
		assertContractNumbers(t, "2026-11", page.Items, "SM-2026-11-A", "SM-2026-11-B")
	})

	t.Run("跨 12 月上界不跨入次年 1 月", func(t *testing.T) {
		page := listContracts(t, rd, model.ListFilter{Limit: 50, SignedMonth: "2026-12"})
		if page.Total != 1 {
			t.Fatalf("total = %d, want 1", page.Total)
		}
		assertContractNumbers(t, "2026-12", page.Items, "SM-2026-12-A")
	})

	t.Run("与 Year 组合", func(t *testing.T) {
		page := listContracts(t, rd, model.ListFilter{Limit: 50, Year: 2026, SignedMonth: "2026-11"})
		if page.Total != 2 {
			t.Fatalf("year 2026 + month 2026-11 total = %d, want 2", page.Total)
		}
		assertContractNumbers(t, "year=2026+month=2026-11", page.Items, "SM-2026-11-A", "SM-2026-11-B")
		empty := listContracts(t, rd, model.ListFilter{Limit: 50, Year: 2025, SignedMonth: "2026-11"})
		if empty.Total != 0 || len(empty.Items) != 0 {
			t.Fatalf("year 2025 + month 2026-11 = %d items, want 0", empty.Total)
		}
	})

	t.Run("与 Status 组合", func(t *testing.T) {
		page := listContracts(t, rd, model.ListFilter{Limit: 50, Status: model.ContractActive, SignedMonth: "2026-11"})
		if page.Total != 1 {
			t.Fatalf("active + 2026-11 total = %d, want 1", page.Total)
		}
		assertContractNumbers(t, "active+2026-11", page.Items, "SM-2026-11-A")
	})

	t.Run("与 PartyID 组合", func(t *testing.T) {
		page := listContracts(t, rd, model.ListFilter{Limit: 50, PartyID: fixture.p2.ID, SignedMonth: "2026-11"})
		if page.Total != 1 {
			t.Fatalf("party p2 + 2026-11 total = %d, want 1", page.Total)
		}
		assertContractNumbers(t, "party p2+2026-11", page.Items, "SM-2026-11-B")
	})

	t.Run("与 Query 组合", func(t *testing.T) {
		page := listContracts(t, rd, model.ListFilter{Limit: 50, Query: "十一月末尾", SignedMonth: "2026-11"})
		if page.Total != 1 {
			t.Fatalf("q + 2026-11 total = %d, want 1", page.Total)
		}
		assertContractNumbers(t, "q+2026-11", page.Items, "SM-2026-11-B")
		empty := listContracts(t, rd, model.ListFilter{Limit: 50, Query: "不存在关键词", SignedMonth: "2026-11"})
		if empty.Total != 0 || len(empty.Items) != 0 {
			t.Fatalf("missing q + 2026-11 = %d items, want 0", empty.Total)
		}
	})

	t.Run("分页 Total 与排序不变", func(t *testing.T) {
		first := listContracts(t, rd, model.ListFilter{Limit: 1, Offset: 0, SignedMonth: "2026-11"})
		if first.Total != 2 || len(first.Items) != 1 || first.Items[0].ContractNo != "SM-2026-11-A" {
			t.Fatalf("first page = total %d items %v, want total 2 first SM-2026-11-A", first.Total, contractNumbers(first.Items))
		}
		second := listContracts(t, rd, model.ListFilter{Limit: 1, Offset: 1, SignedMonth: "2026-11"})
		if second.Total != 2 || len(second.Items) != 1 || second.Items[0].ContractNo != "SM-2026-11-B" {
			t.Fatalf("second page = total %d items %v, want total 2 second SM-2026-11-B", second.Total, contractNumbers(second.Items))
		}
	})

	t.Run("空值返回全量", func(t *testing.T) {
		page := listContracts(t, rd, model.ListFilter{Limit: 50})
		if page.Total != fixture.total {
			t.Fatalf("total = %d, want %d", page.Total, fixture.total)
		}
		explicitEmpty := listContracts(t, rd, model.ListFilter{Limit: 50, SignedMonth: ""})
		if explicitEmpty.Total != fixture.total {
			t.Fatalf("empty month total = %d, want %d", explicitEmpty.Total, fixture.total)
		}
		assertContractNumbers(t, "empty month", explicitEmpty.Items, fixture.allNos...)
	})

	t.Run("store 层直传非法 SignedMonth 按未设置处理", func(t *testing.T) {
		for _, month := range []string{"2026-13", "2026-1", "2026-1a", "2026-11-22"} {
			page := listContracts(t, rd, model.ListFilter{Limit: 50, SignedMonth: month})
			if page.Total != fixture.total {
				t.Fatalf("SignedMonth %q total = %d, want %d (unset)", month, page.Total, fixture.total)
			}
			assertContractNumbers(t, "invalid month "+month, page.Items, fixture.allNos...)
		}
	})
}

// TestListContractsQueryDoesNotMatchSignedOn 用独立 store 锁定 q 不匹配
// signed_on：编号、标题与相对方名均不含 "2026-11"，仅 signed_on 含该前缀。
func TestListContractsQueryDoesNotMatchSignedOn(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	party := model.Party{Kind: model.PartyPerson, Name: "纯日期验证相对方"}
	if err := st.PutParty(ctx, &party); err != nil {
		t.Fatalf("put party: %v", err)
	}
	contract := model.Contract{
		ContractNo: "HT-NODATE-1",
		Title:      "纯日期验证合同",
		Year:       2026,
		Status:     model.ContractActive,
		SignedOn:   "2026-11-22",
		PartyBID:   party.ID,
	}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatalf("put contract: %v", err)
	}
	rd := mustReader(t, st)

	page := listContracts(t, rd, model.ListFilter{Limit: 50, Query: "2026-11"})
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("q=2026-11 total = %d items = %v, want 0 (q must not match signed_on)", page.Total, contractNumbers(page.Items))
	}
	sanity := listContracts(t, rd, model.ListFilter{Limit: 50, SignedMonth: "2026-11"})
	if sanity.Total != 1 {
		t.Fatalf("signed_month=2026-11 total = %d, want 1", sanity.Total)
	}
}
