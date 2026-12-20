package httpapi_test

// S5 履约看板 HTTP 测试（implementation-plan S5.2）：路由、三组筛选参数解析、
// threshold 边界与非法值 400、summary 与 items 一致、归档合同默认不出现。

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func utcDay(offset int) string {
	return time.Now().UTC().AddDate(0, 0, offset).Format("2006-01-02")
}

func createDashboardContract(t *testing.T, f *fixture, payload map[string]any) map[string]any {
	t.Helper()
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/contracts", payload, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create dashboard contract: %d %s", resp.StatusCode, body)
	}
	return decodeAppItem(t, body)
}

type dashboardResponse struct {
	Items []struct {
		Contract       map[string]any `json:"contract"`
		TenantName     string         `json:"tenant_name"`
		AssetNames     []string       `json:"asset_names"`
		LeaseState     string         `json:"lease_state"`
		PaymentState   string         `json:"payment_state"`
		ActionState    string         `json:"action_state"`
		PaymentSummary map[string]any `json:"payment_summary"`
	} `json:"items"`
	Total   int `json:"total"`
	Limit   int `json:"limit"`
	Offset  int `json:"offset"`
	Summary struct {
		LeaseCounts   map[string]int `json:"lease_counts"`
		PaymentCounts map[string]int `json:"payment_counts"`
		ActionCounts  map[string]int `json:"action_counts"`
		Amounts       struct {
			Receivable        float64 `json:"receivable"`
			DueReceivable     float64 `json:"due_receivable"`
			Received          float64 `json:"received"`
			MonthReceived     float64 `json:"month_received"`
			Outstanding       float64 `json:"outstanding"`
			Prepaid           float64 `json:"prepaid"`
			DepositReceived   float64 `json:"deposit_received"`
			RentedMonthlyRent float64 `json:"rented_monthly_rent"`
		} `json:"amounts"`
	} `json:"summary"`
}

func getDashboard(t *testing.T, f *fixture, query string) dashboardResponse {
	t.Helper()
	resp, body := f.get(t, "/app/api/v1/dashboard/contracts"+query, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dashboard %s: %d %s", query, resp.StatusCode, body)
	}
	var out dashboardResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode dashboard: %v %s", err, body)
	}
	return out
}

func TestAppDashboardContracts(t *testing.T) {
	f := newFixture(t)
	stamp := "DASH" + time.Now().UTC().Format("150405.000000")
	base := map[string]any{"year": 2026, "party_b_id": f.partyBID, "status": "active"}

	expired := createDashboardContract(t, f, mergedPayload(base, map[string]any{
		"title": "看板接口·已到期 " + stamp, "amount": 1000, "lease_end": utcDay(-10),
	}))
	expiring := createDashboardContract(t, f, mergedPayload(base, map[string]any{
		"title": "看板接口·即将到期 " + stamp, "amount": 800, "lease_end": utcDay(10),
	}))
	terminated := createDashboardContract(t, f, mergedPayload(base, map[string]any{
		"title": "看板接口·已终止 " + stamp, "amount": 600,
	}))
	archived := createDashboardContract(t, f, mergedPayload(base, map[string]any{
		"title": "看板接口·归档 " + stamp, "amount": 100, "lease_end": utcDay(10), "status": "归档",
	}))
	_ = archived
	resp, body := f.appRequest(t, http.MethodPost,
		"/app/api/v1/contracts/"+terminated["id"].(string)+"/terminate", map[string]any{
			"terminated_on": utcDay(0), "reason": "early",
		}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("terminate: %d %s", resp.StatusCode, body)
	}

	status, first := recordPayment(t, f, map[string]any{
		"contract_id": expired["id"], "paid_on": utcDay(0), "amount": 400,
	})
	if status != http.StatusOK {
		t.Fatalf("payment: %d %+v", status, first)
	}
	status, second := recordPayment(t, f, map[string]any{
		"contract_id": expiring["id"], "paid_on": utcDay(0), "amount": 800,
	})
	if status != http.StatusOK {
		t.Fatalf("payment: %d %+v", status, second)
	}

	scope := "?q=" + stamp
	board := getDashboard(t, f, scope)
	if board.Total != 3 || len(board.Items) != 3 {
		t.Fatalf("dashboard total = %d (items %d), want 3 (archived excluded)", board.Total, len(board.Items))
	}
	states := map[string]string{}
	summaries := map[string]map[string]any{}
	for _, item := range board.Items {
		states[item.Contract["title"].(string)] = item.LeaseState + "/" + item.PaymentState + "/" + item.ActionState
		summaries[item.Contract["title"].(string)] = item.PaymentSummary
		if item.TenantName != "张三" {
			t.Fatalf("tenant_name = %q", item.TenantName)
		}
		if item.AssetNames == nil {
			t.Fatalf("asset_names must be an array, got null")
		}
	}
	if states["看板接口·已到期 "+stamp] != "expired/partial/renew_and_collect" {
		t.Fatalf("expired states = %q", states["看板接口·已到期 "+stamp])
	}
	if states["看板接口·即将到期 "+stamp] != "expiring/paid/none" {
		t.Fatalf("expiring states = %q", states["看板接口·即将到期 "+stamp])
	}
	if states["看板接口·已终止 "+stamp] != "terminated/unpaid/collect" {
		t.Fatalf("terminated states = %q", states["看板接口·已终止 "+stamp])
	}
	if summaries["看板接口·已到期 "+stamp]["outstanding"] != 600.0 {
		t.Fatalf("expired outstanding = %+v", summaries["看板接口·已到期 "+stamp])
	}

	// summary 与 items 一致：三份合同、应收 2400、已收 1200、欠款 1200。
	if board.Summary.LeaseCounts["expired"] != 1 || board.Summary.LeaseCounts["expiring"] != 1 ||
		board.Summary.LeaseCounts["terminated"] != 1 || board.Summary.LeaseCounts["performing"] != 0 {
		t.Fatalf("lease counts = %+v", board.Summary.LeaseCounts)
	}
	if board.Summary.PaymentCounts["partial"] != 1 || board.Summary.PaymentCounts["paid"] != 1 ||
		board.Summary.PaymentCounts["unpaid"] != 1 || board.Summary.PaymentCounts["overpaid"] != 0 {
		t.Fatalf("payment counts = %+v", board.Summary.PaymentCounts)
	}
	amounts := board.Summary.Amounts
	if amounts.Receivable != 2400 || amounts.DueReceivable != 2400 ||
		amounts.Received != 1200 || amounts.Outstanding != 1200 || amounts.Prepaid != 0 {
		t.Fatalf("amounts = %+v", amounts)
	}
	if amounts.MonthReceived != 1200 {
		t.Fatalf("month_received = %v, want 1200 (both payments use utcDay(0))", amounts.MonthReceived)
	}

	// 三组过滤叠加（「已到期仍欠款」快捷预设）。
	preset := getDashboard(t, f, scope+
		"&lease_states=expired,terminated&payment_states=unpaid,partial")
	if preset.Total != 2 {
		t.Fatalf("preset total = %d, want 2", preset.Total)
	}
	// 选中某一维度不改变汇总卡。
	if preset.Summary.LeaseCounts["expired"] != 1 || preset.Summary.Amounts.Receivable != 2400 {
		t.Fatalf("summary moved under filters: %+v", preset.Summary)
	}

	// 待办轴窄化：合法 actions= 只留「待续签+待收款」那一条。
	actionNarrowed := getDashboard(t, f, scope+"&actions=renew_and_collect")
	if actionNarrowed.Total != 1 || len(actionNarrowed.Items) != 1 ||
		actionNarrowed.Items[0].Contract["title"].(string) != "看板接口·已到期 "+stamp {
		t.Fatalf("actions filter total = %d, want 1 (expired)", actionNarrowed.Total)
	}
	// 年度筛选：合同都在 2026，2025 查不到、2026 返回全量 3 条。
	if none := getDashboard(t, f, scope+"&year=2025"); none.Total != 0 {
		t.Fatalf("year 2025 total = %d, want 0", none.Total)
	}
	if all := getDashboard(t, f, scope+"&year=2026"); all.Total != 3 {
		t.Fatalf("year 2026 total = %d, want 3", all.Total)
	}

	// 分页语义与其它列表接口一致。
	paged := getDashboard(t, f, scope+"&limit=1&offset=1")
	if paged.Total != 3 || paged.Limit != 1 || paged.Offset != 1 || len(paged.Items) != 1 {
		t.Fatalf("paged = total %d limit %d offset %d items %d",
			paged.Total, paged.Limit, paged.Offset, len(paged.Items))
	}
}

func TestAppDashboardRejectsInvalidParams(t *testing.T) {
	f := newFixture(t)
	for _, query := range []string{
		"?lease_states=bogus",
		"?payment_states=bogus",
		"?actions=bogus",
		"?threshold=0",
		"?threshold=3651",
		"?threshold=abc",
	} {
		resp, body := f.get(t, "/app/api/v1/dashboard/contracts"+query, false)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("dashboard %s = %d %s, want 400", query, resp.StatusCode, body)
		}
	}
	// 边界合法：1 与 3650。
	for _, query := range []string{"?threshold=1", "?threshold=3650"} {
		resp, body := f.get(t, "/app/api/v1/dashboard/contracts"+query, false)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("dashboard %s = %d %s, want 200", query, resp.StatusCode, body)
		}
	}
	// 非法状态码文案可读。
	resp, body := f.get(t, "/app/api/v1/dashboard/contracts?lease_states=bogus", false)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "invalid_filter") {
		t.Fatalf("invalid state body = %d %s", resp.StatusCode, body)
	}
}

func mergedPayload(base, extra map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(extra))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range extra {
		out[key] = value
	}
	return out
}
