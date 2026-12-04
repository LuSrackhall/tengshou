package service

import (
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// 白盒：合同正文占位符对租期与房产字段的取值（te-thrth）。v0.5 起房产
// 地址 / 房号 / 面积是普通字段，占位符从资产 data 读取，定义删除后回退到
// 原始值。
func TestTemplateAssetAndLeasePlaceholderValues(t *testing.T) {
	rc := &templateRenderContext{
		contract: model.Contract{LeaseStart: "2026-02-01", LeaseEnd: "2027-01-31"},
		asset: &model.Asset{
			AssetType: model.AssetTypeHouse, Name: "幸福里 501",
			Data: map[string]any{
				"address": "幸福路 1 号", "room_no": "2 单元 501", "area_sqm": 88.5,
			},
		},
		assetFields: map[string]model.FieldDefinition{
			"area_sqm": {Entity: model.FieldEntityAsset, Key: "area_sqm", Type: model.FieldTypeNumber},
		},
	}
	cases := map[string]string{
		"contract.lease_start":   "2026年2月1日",
		"contract.lease_end":     "2027年1月31日",
		"contract.asset_name":    "幸福里 501",
		"contract.asset_address": "幸福路 1 号",
		"contract.asset_room_no": "2 单元 501",
		"contract.asset_area":    "88.5",
	}
	for key, want := range cases {
		if got := rc.textValue(key); got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}
	// 字段定义被删除后占位符仍可读原始值。
	rc.assetFields = map[string]model.FieldDefinition{}
	if got := rc.textValue("contract.asset_area"); got != "88.5" {
		t.Fatalf("asset_area without definition = %q", got)
	}
	// 未选房产时占位符返回空串，不 panic。
	rc.asset = nil
	for _, key := range []string{
		"contract.asset_name", "contract.asset_address",
		"contract.asset_room_no", "contract.asset_area",
	} {
		if got := rc.textValue(key); got != "" {
			t.Fatalf("%s without asset = %q", key, got)
		}
	}
}

func TestValidateBindingAcceptsAssetBuiltins(t *testing.T) {
	contractFields := map[string]model.FieldDefinition{}
	partyFields := map[string]model.FieldDefinition{}
	for _, key := range []string{
		"contract.lease_start", "contract.lease_end", "contract.asset_name",
		"contract.asset_address", "contract.asset_room_no", "contract.asset_area",
		"contract.assets", "contract.deposit",
	} {
		if err := validateBinding(key, contractFields, partyFields); err != nil {
			t.Fatalf("%s rejected: %v", key, err)
		}
	}
}

// 白盒：S2.10 资产清单（多行）与押金绑定。资产清单按 position 顺序，每行
// 含档案位置与签约租金/全额应收；押金为 0 时返回空串（与金额绑定一致）。
func TestTemplateAssetListAndDepositValues(t *testing.T) {
	rc := &templateRenderContext{
		contract: model.Contract{
			PricingMode: model.PricingModeAssets,
			Deposit:     3000,
			Assets: []model.ContractAsset{
				{
					AssetID: "a1", Position: 0, RentScheme: model.RentSchemeNaturalMonth,
					MonthlyRent: 3000, Amount: 36000,
					Asset: &model.Asset{Name: "幸福里 501", Data: map[string]any{
						"address": "幸福路 1 号", "room_no": "501", "area_sqm": 88.5,
					}},
				},
				{
					AssetID: "a2", Position: 1, RentScheme: model.RentSchemeDailyToMonth,
					DailyRent: 150, Amount: 2700,
					Asset: &model.Asset{Name: "幸福里 502", Data: map[string]any{"address": "幸福路 1 号"}},
				},
				{
					AssetID: "a3", Position: 2, RentScheme: model.RentSchemeAnnualAverage,
					AnnualRent: 36000, DailyRent: 150, Amount: 36000,
				},
			},
		},
		assetFields: map[string]model.FieldDefinition{},
	}
	got := rc.textValue("contract.assets")
	want := "1. 幸福里 501（幸福路 1 号，房号 501，面积 88.5 ㎡）：月租 3,000.00 元，本期应收 36,000.00 元\n" +
		"2. 幸福里 502（幸福路 1 号）：日租 150.00 元/天，本期应收 2,700.00 元\n" +
		"3. a3：年租 36,000.00 元，本期应收 36,000.00 元"
	if got != want {
		t.Fatalf("contract.assets = %q, want %q", got, want)
	}
	if got := rc.textValue("contract.deposit"); got != "3,000.00" {
		t.Fatalf("contract.deposit = %q", got)
	}
	rc.contract.Deposit = 0
	if got := rc.textValue("contract.deposit"); got != "" {
		t.Fatalf("zero deposit = %q, want empty", got)
	}
	rc.contract.Assets = nil
	if got := rc.textValue("contract.assets"); got != "" {
		t.Fatalf("no assets = %q, want empty", got)
	}
}
