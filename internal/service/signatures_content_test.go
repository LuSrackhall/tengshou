package service_test

// S2 内容摘要兼容测试（requirements 7/REQ-010）：存量 manual 合同的摘要必须
// 与升级前逐字节一致；assets 合同把资产快照与押金纳入摘要，且摘要与读取
// 路径无关（列表读不带 Asset 档案、详情读带档案，二者一致）。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

// legacyContractPayload mirrors the pre-S2 ContentSHA256 payload byte-for-byte.
type legacyContractPayload struct {
	ID         string         `json:"id"`
	ContractNo string         `json:"contract_no"`
	Year       int            `json:"year"`
	Title      string         `json:"title"`
	PartyAID   string         `json:"party_a_id"`
	PartyBID   string         `json:"party_b_id"`
	Status     string         `json:"status"`
	SignedOn   string         `json:"signed_on"`
	LeaseStart string         `json:"lease_start,omitempty"`
	LeaseEnd   string         `json:"lease_end,omitempty"`
	AssetID    string         `json:"asset_id,omitempty"`
	Amount     float64        `json:"amount"`
	Data       map[string]any `json:"data"`
}

func legacyDigest(t *testing.T, c model.Contract) string {
	t.Helper()
	data := c.Data
	if data == nil {
		data = map[string]any{}
	}
	raw, err := json.Marshal(legacyContractPayload{
		ID: c.ID, ContractNo: c.ContractNo, Year: c.Year, Title: c.Title,
		PartyAID: c.PartyAID, PartyBID: c.PartyBID, Status: c.Status, SignedOn: c.SignedOn,
		LeaseStart: c.LeaseStart, LeaseEnd: c.LeaseEnd, AssetID: c.AssetID,
		Amount: c.Amount, Data: data,
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func legacyManualContract() model.Contract {
	return model.Contract{
		ID: "ctr_legacy", ContractNo: "HT-2026-0001", Year: 2026, Title: "2026 房屋租赁合同",
		PartyAID: "pty_a", PartyBID: "pty_b", Status: model.ContractActive,
		SignedOn: "2026-01-02", LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		AssetID: "ast_1", Amount: 12000,
		Data: map[string]any{"type": "租赁", "rent": 1000.0},
	}
}

func TestContentSHA256LegacyDigestUnchanged(t *testing.T) {
	c := legacyManualContract()
	c.PricingMode = model.PricingModeManual
	// 迁移会把旧 asset_id 回填成一条快照关联；GetContract 也会补一条。
	// 对 manual 合同来说这条快照不能进入摘要，否则旧签名全部失效。
	c.Assets = []model.ContractAsset{{
		AssetID: "ast_1", Position: 0, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000,
	}}

	got, err := service.ContentSHA256(c)
	if err != nil {
		t.Fatal(err)
	}
	if want := legacyDigest(t, c); got != want {
		t.Fatalf("manual digest drifted from pre-S2 algorithm:\n got %s\nwant %s", got, want)
	}

	// 旧合同（PricingMode 为空、无关联）同样保持旧摘要。
	legacy := legacyManualContract()
	got, err = service.ContentSHA256(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if want := legacyDigest(t, legacy); got != want {
		t.Fatalf("pre-S2 digest drifted:\n got %s\nwant %s", got, want)
	}
}

func TestContentSHA256AssetsContract(t *testing.T) {
	base := legacyManualContract()
	base.PricingMode = model.PricingModeAssets
	base.Assets = []model.ContractAsset{
		{AssetID: "ast_1", Position: 0, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000, Amount: 12000},
		{AssetID: "ast_2", Position: 1, RentScheme: model.RentSchemeDailyToMonth, DailyRent: 150, Amount: 54750},
	}
	base.Deposit = 2000
	digest, err := service.ContentSHA256(base)
	if err != nil {
		t.Fatal(err)
	}
	if digest == legacyDigest(t, base) {
		t.Fatal("assets contract must hash more than the legacy payload")
	}

	// 详情读会给快照填完整 Asset 档案（名称/地址/派生状态）；摘要必须与
	// 列表读（Asset 为 nil）一致，否则同一合同经不同读取路径摘要漂移。
	withDetail := base
	withDetail.Assets = append([]model.ContractAsset(nil), base.Assets...)
	withDetail.Assets[0].Asset = &model.Asset{ID: "ast_1", Name: "幸福里 501", RentScheme: model.RentSchemeNaturalMonth}
	detailDigest, err := service.ContentSHA256(withDetail)
	if err != nil {
		t.Fatal(err)
	}
	if detailDigest != digest {
		t.Fatalf("digest depends on read path: %s vs %s", detailDigest, digest)
	}

	// 快照金额或押金变化必须改变摘要（签约内容锁定依赖它）。
	changed := base
	changed.Assets = append([]model.ContractAsset(nil), base.Assets...)
	changed.Assets[1].Amount = 54000
	changedDigest, err := service.ContentSHA256(changed)
	if err != nil {
		t.Fatal(err)
	}
	if changedDigest == digest {
		t.Fatal("snapshot amount change did not change the digest")
	}

	depositChanged := base
	depositChanged.Deposit = 3000
	depositDigest, err := service.ContentSHA256(depositChanged)
	if err != nil {
		t.Fatal(err)
	}
	if depositDigest == digest {
		t.Fatal("deposit change did not change the digest")
	}
}

func TestContentSHA256ManualIgnoresAssetsButHashesDeposit(t *testing.T) {
	c := legacyManualContract()
	c.PricingMode = model.PricingModeManual
	withoutAssets, err := service.ContentSHA256(c)
	if err != nil {
		t.Fatal(err)
	}
	withAssets := c
	withAssets.Assets = []model.ContractAsset{{AssetID: "ast_1", RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000}}
	withAssetsDigest, err := service.ContentSHA256(withAssets)
	if err != nil {
		t.Fatal(err)
	}
	if withAssetsDigest != withoutAssets {
		t.Fatal("manual contract digest must ignore asset snapshots")
	}

	// 押金为签约内容的一部分：非零押金进入摘要（旧合同的押金恒为 0，
	// 摘要不受影响）。
	withDeposit := c
	withDeposit.Deposit = 500
	depositDigest, err := service.ContentSHA256(withDeposit)
	if err != nil {
		t.Fatal(err)
	}
	if depositDigest == withoutAssets {
		t.Fatal("non-zero deposit must be part of the content digest")
	}
}
