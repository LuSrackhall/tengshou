package httpapi_test

// S3 HTTP 面：资产列表/详情返回在租派生字段（当前租户/合同/到期日/剩余天数/
// 在租应收），支持 lease_status 筛选（rented/vacant，非法值 400）；合同
// 列表关键词可按资产名称命中。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func leaseDay(offset int) string {
	return time.Now().UTC().AddDate(0, 0, offset).Format("2006-01-02")
}

func TestAppAssetLeaseViewAndContractAssetSearch(t *testing.T) {
	f := newFixture(t)
	assetID := createRentAssetAPI(t, f, "沿江公寓 902", model.RentSchemeNaturalMonth, 3000, 0)

	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/contracts", map[string]any{
		"year": 2026, "title": "租期倒计时合同", "party_b_id": f.partyBID,
		"lease_start": leaseDay(-5), "lease_end": leaseDay(3), "status": "active",
		"assets": []map[string]any{{"asset_id": assetID}},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save contract: %d %s", resp.StatusCode, body)
	}
	var saved struct {
		Item model.Contract `json:"item"`
	}
	if err := json.Unmarshal(body, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Item.Assets) != 1 {
		t.Fatalf("saved assets = %+v", saved.Item.Assets)
	}

	// 资产详情：在租派生字段完整——当前租户/合同/到期日/剩余天数/应收快照。
	resp, body = f.appRequest(t, http.MethodGet, "/app/api/v1/assets/"+assetID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get asset: %d %s", resp.StatusCode, body)
	}
	var asset model.Asset
	if err := json.Unmarshal(body, &asset); err != nil {
		t.Fatal(err)
	}
	if asset.LeaseStatus != model.LeaseStatusRented ||
		asset.CurrentContractNo != saved.Item.ContractNo ||
		asset.CurrentPartyBName != "张三" ||
		asset.CurrentLeaseEnd != leaseDay(3) {
		t.Fatalf("asset lease view = %+v", asset)
	}
	if asset.DaysRemaining == nil || *asset.DaysRemaining != 3 {
		t.Fatalf("asset days_remaining = %v, want 3", asset.DaysRemaining)
	}
	if asset.ActiveContractCount != 1 || asset.CurrentAssetAmount != saved.Item.Assets[0].Amount {
		t.Fatalf("asset count/amount = %d/%v", asset.ActiveContractCount, asset.CurrentAssetAmount)
	}

	// lease_status 筛选：在租命中、空置不命中；非法值 400。
	listByLease := func(value string) (int, int) {
		resp, body := f.appRequest(t, http.MethodGet,
			"/app/api/v1/assets?lease_status="+url.QueryEscape(value), nil, nil)
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, -1
		}
		var listed struct {
			Total int `json:"total"`
		}
		if err := json.Unmarshal(body, &listed); err != nil {
			t.Fatalf("decode list: %v body=%s", err, body)
		}
		return resp.StatusCode, listed.Total
	}
	if code, total := listByLease(model.LeaseStatusRented); code != http.StatusOK || total != 1 {
		t.Fatalf("rented filter = %d total=%d", code, total)
	}
	if code, total := listByLease(model.LeaseStatusVacant); code != http.StatusOK || total != 0 {
		t.Fatalf("vacant filter = %d total=%d", code, total)
	}
	if code, _ := listByLease("bogus"); code != http.StatusBadRequest {
		t.Fatalf("bogus lease_status status = %d, want 400", code)
	}

	// 合同关键词可按资产名称命中（台账搜索）。
	resp, body = f.appRequest(t, http.MethodGet,
		"/app/api/v1/contracts?q="+url.QueryEscape("沿江公寓"), nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("search contracts: %d %s", resp.StatusCode, body)
	}
	var found struct {
		Total int              `json:"total"`
		Items []model.Contract `json:"items"`
	}
	if err := json.Unmarshal(body, &found); err != nil {
		t.Fatal(err)
	}
	if found.Total != 1 || found.Items[0].ID != saved.Item.ID {
		t.Fatalf("asset-name search = %+v", found)
	}
	if found.Items[0].DaysRemaining == nil || *found.Items[0].DaysRemaining != 3 {
		t.Fatalf("listed days_remaining = %v, want 3", found.Items[0].DaysRemaining)
	}
}

// TestAppAssetVacantDays: after an early termination the asset turns vacant
// and vacant_days counts from the termination date; terminated contracts drop
// the countdown from the ledger (days_remaining omitted).
func TestAppAssetVacantDays(t *testing.T) {
	f := newFixture(t)
	assetID := createRentAssetAPI(t, f, "空置倒计时房产", model.RentSchemeNaturalMonth, 2000, 0)

	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/contracts", map[string]any{
		"year": 2026, "title": "提前退租合同", "party_b_id": f.partyBID,
		"lease_start": leaseDay(-30), "lease_end": leaseDay(30), "status": "active",
		"assets": []map[string]any{{"asset_id": assetID}},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save contract: %d %s", resp.StatusCode, body)
	}
	var saved struct {
		Item model.Contract `json:"item"`
	}
	if err := json.Unmarshal(body, &saved); err != nil {
		t.Fatal(err)
	}
	resp, body = f.appRequest(t, http.MethodPost,
		"/app/api/v1/contracts/"+saved.Item.ID+"/terminate",
		map[string]any{"terminated_on": leaseDay(-2), "reason": "early"}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("terminate: %d %s", resp.StatusCode, body)
	}
	// 重新读取（而不是看终止响应里保存前的派生值）：已终止合同不再带倒计时。
	resp, body = f.appRequest(t, http.MethodGet,
		"/app/api/v1/contracts/"+saved.Item.ID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get terminated contract: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), `"days_remaining"`) {
		t.Fatalf("terminated contract must not carry days_remaining: %s", body)
	}

	resp, body = f.appRequest(t, http.MethodGet, "/app/api/v1/assets/"+assetID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get asset: %d %s", resp.StatusCode, body)
	}
	var asset model.Asset
	if err := json.Unmarshal(body, &asset); err != nil {
		t.Fatal(err)
	}
	if asset.LeaseStatus != model.LeaseStatusVacant {
		t.Fatalf("lease_status = %q, want vacant", asset.LeaseStatus)
	}
	if asset.VacantDays == nil || *asset.VacantDays != 2 {
		t.Fatalf("vacant_days = %v, want 2", asset.VacantDays)
	}
	if asset.CurrentContractNo != "" || asset.DaysRemaining != nil {
		t.Fatalf("vacant asset still carries current contract fields: %+v", asset)
	}
	if fmt.Sprint(asset.CurrentAssetAmount) != "0" {
		t.Fatalf("vacant asset amount = %v", asset.CurrentAssetAmount)
	}
}
