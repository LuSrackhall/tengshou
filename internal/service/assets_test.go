package service_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func TestAssetLifecycle(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()

	asset, warnings, err := svc.SaveAsset(ctx, service.AssetInput{
		Name: "幸福里 3 号院 2 单元 501",
		Data: map[string]any{
			"address": "幸福路 3 号", "room_no": "2-501",
			"area_sqm": 89.5, "note": "临近地铁",
		},
	})
	if err != nil {
		t.Fatalf("save asset: %v", err)
	}
	if asset.AssetType != model.AssetTypeHouse {
		t.Fatalf("asset_type = %q, want house", asset.AssetType)
	}
	if !asset.Enabled {
		t.Fatal("new asset should be enabled by default")
	}
	if asset.LeaseStatus != model.LeaseStatusVacant {
		t.Fatalf("lease_status = %q, want vacant", asset.LeaseStatus)
	}
	if asset.Data["area_sqm"] != 89.5 {
		t.Fatalf("area_sqm = %#v, want 89.5", asset.Data["area_sqm"])
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}

	stored, err := rd.GetAsset(ctx, asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != asset.Name || stored.Data["room_no"] != "2-501" {
		t.Fatalf("stored asset mismatch: %#v", stored)
	}

	// 关键词搜索仍覆盖名称 / 地址 / 房号（地址与房号已改为普通字段）。
	for _, query := range []string{"幸福里 3 号院", "幸福路 3 号", "2-501"} {
		found, err := svc.ListAssets(ctx, model.ListFilter{Query: query})
		if err != nil {
			t.Fatalf("list by %q: %v", query, err)
		}
		if found.Total != 1 || found.Items[0].ID != asset.ID {
			t.Fatalf("search %q = %+v, want the asset", query, found)
		}
	}

	// 同名档案只给出非阻断提示。
	_, warnings, err = svc.SaveAsset(ctx, service.AssetInput{Name: asset.Name})
	if err != nil {
		t.Fatalf("save duplicate name: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "同名房产") {
		t.Fatalf("warnings = %v, want duplicate-name hint", warnings)
	}

	// 更新：显式空值清除该字段；未提交 enabled 时保持启用。
	updated, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name,
		Data: map[string]any{"address": "幸福路 3 号（北门）", "area_sqm": ""},
	})
	if err != nil {
		t.Fatalf("update asset: %v", err)
	}
	if _, ok := updated.Data["area_sqm"]; ok {
		t.Fatalf("area should be cleared: %#v", updated.Data)
	}
	if !updated.Enabled {
		t.Fatal("enabled should be preserved when not submitted")
	}
	if updated.Data["address"] != "幸福路 3 号（北门）" {
		t.Fatalf("address = %#v", updated.Data["address"])
	}
	if updated.Data["room_no"] != "2-501" {
		t.Fatalf("room_no lost by partial update: %#v", updated.Data)
	}

	// 停用与启用都走 update，并在变更记录里给出可读摘要。
	disabled := false
	updated, _, err = svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name, Enabled: &disabled,
	})
	if err != nil {
		t.Fatalf("disable asset: %v", err)
	}
	if updated.Enabled {
		t.Fatal("asset should be disabled")
	}
	disabledList, err := svc.ListAssets(ctx, model.ListFilter{Status: "disabled"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range disabledList.Items {
		if item.ID == asset.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("disabled filter missed asset: %#v", disabledList.Items)
	}
	enabledList, err := svc.ListAssets(ctx, model.ListFilter{Status: "enabled"})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range enabledList.Items {
		if item.ID == asset.ID {
			t.Fatal("disabled asset must not appear in enabled filter")
		}
	}

	logs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{Entity: model.ChangeEntityAsset, EntityID: asset.ID})
	if err != nil {
		t.Fatal(err)
	}
	var summaries []string
	for _, entry := range logs.Items {
		summaries = append(summaries, entry.Summary)
	}
	joined := strings.Join(summaries, "\n")
	for _, want := range []string{"新建资产档案", "修改资产档案", "停用资产档案"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("change log missing %q: %s", want, joined)
		}
	}

	// 删除后不可再读取，并留下删除审计。
	if err := svc.DeleteAsset(ctx, asset.ID); err != nil {
		t.Fatalf("delete asset: %v", err)
	}
	if _, err := rd.GetAsset(ctx, asset.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get deleted asset err = %v, want ErrNotFound", err)
	}
	if err := svc.DeleteAsset(ctx, asset.ID); err == nil {
		t.Fatal("deleting a missing asset should fail")
	}
	logs, err = rd.ListChangeLogs(ctx, store.ChangeFilter{Entity: model.ChangeEntityAsset, EntityID: asset.ID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if logs.Items[0].Action != model.ChangeActionDelete {
		t.Fatalf("latest action = %q, want delete", logs.Items[0].Action)
	}
}

func TestAssetValidation(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()

	_, _, err := svc.SaveAsset(ctx, service.AssetInput{Name: "   "})
	var validation *service.ValidationErrors
	if !errors.As(err, &validation) {
		t.Fatalf("empty name err = %v, want ValidationErrors", err)
	}
	if len(validation.Items) != 1 || validation.Items[0].Field != "name" {
		t.Fatalf("validation = %#v", validation.Items)
	}

	// 面积是普通数字字段：非数字被字段类型校验拦截。
	_, _, err = svc.SaveAsset(ctx, service.AssetInput{
		Name: "坏面积", Data: map[string]any{"area_sqm": "很大"},
	})
	if !errors.As(err, &validation) || validation.Items[0].Field != "area_sqm" ||
		!strings.Contains(validation.Items[0].Message, "必须是数字") {
		t.Fatalf("non-number area err = %v", err)
	}

	_, _, err = svc.SaveAsset(ctx, service.AssetInput{Name: "车位", AssetType: "parking"})
	if !errors.As(err, &validation) || validation.Items[0].Field != "asset_type" {
		t.Fatalf("unsupported type err = %v", err)
	}

	_, _, err = svc.SaveAsset(ctx, service.AssetInput{ID: "ast_missing", Name: "不存在"})
	var businessErr *service.Error
	if !errors.As(err, &businessErr) || businessErr.Code != "not_found" {
		t.Fatalf("update missing err = %v, want not_found", err)
	}
}

// TestAssetRentSchemes covers the S1 rent contract (REQ-001 ASSET-1/2/4):
// the three monthly-rent schemes with a natural-month default, two-decimal
// non-negative amounts, amounts kept across scheme switches and partial
// updates, and change-log rows carrying the rent summary.
func TestAssetRentSchemes(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	strPtr := func(v string) *string { return &v }
	floatPtr := func(v float64) *float64 { return &v }

	// 新建不传租金：默认标准月租 0（旧资产口径一致）。
	asset, _, err := svc.SaveAsset(ctx, service.AssetInput{Name: "默认租金房产"})
	if err != nil {
		t.Fatalf("save default asset: %v", err)
	}
	if asset.RentScheme != model.RentSchemeNaturalMonth ||
		asset.MonthlyRent != 0 || asset.DailyRent != 0 || asset.AnnualRent != 0 {
		t.Fatalf("default rent = %#v", asset)
	}
	stored, err := rd.GetAsset(ctx, asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.RentScheme != model.RentSchemeNaturalMonth {
		t.Fatalf("stored scheme = %q, want natural_month", stored.RentScheme)
	}

	// 三种方案都能保存；金额四舍五入到两位小数。
	updated, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name,
		RentScheme: strPtr(model.RentSchemeDailyToMonth),
		DailyRent:  floatPtr(150.456),
	})
	if err != nil {
		t.Fatalf("save daily scheme: %v", err)
	}
	if updated.RentScheme != model.RentSchemeDailyToMonth || updated.DailyRent != 150.46 {
		t.Fatalf("daily scheme = %#v", updated)
	}
	updated, _, err = svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name,
		RentScheme: strPtr(model.RentSchemeAnnualAverage),
		AnnualRent: floatPtr(36000),
		DailyRent:  floatPtr(150),
	})
	if err != nil {
		t.Fatalf("save annual scheme: %v", err)
	}
	if updated.RentScheme != model.RentSchemeAnnualAverage ||
		updated.AnnualRent != 36000 || updated.DailyRent != 150 {
		t.Fatalf("annual scheme = %#v", updated)
	}

	// 切换方案只改当前方案金额，其余已填金额保留。
	updated, _, err = svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name,
		RentScheme:  strPtr(model.RentSchemeNaturalMonth),
		MonthlyRent: floatPtr(3000),
	})
	if err != nil {
		t.Fatalf("switch back to natural month: %v", err)
	}
	if updated.MonthlyRent != 3000 || updated.DailyRent != 150 || updated.AnnualRent != 36000 {
		t.Fatalf("scheme switch lost amounts: %#v", updated)
	}

	// 旧客户端/停用启用这类部分更新不带租金字段：保持原值。
	renamed, _, err := svc.SaveAsset(ctx, service.AssetInput{ID: asset.ID, Name: "改名房产"})
	if err != nil {
		t.Fatalf("partial update: %v", err)
	}
	if renamed.RentScheme != model.RentSchemeNaturalMonth ||
		renamed.MonthlyRent != 3000 || renamed.DailyRent != 150 || renamed.AnnualRent != 36000 {
		t.Fatalf("partial update lost rent: %#v", renamed)
	}

	// 非法方案被拒。
	_, _, err = svc.SaveAsset(ctx, service.AssetInput{Name: "坏方案", RentScheme: strPtr("weekly")})
	var validation *service.ValidationErrors
	if !errors.As(err, &validation) || validation.Items[0].Field != "rent_scheme" {
		t.Fatalf("invalid scheme err = %v", err)
	}

	// 负金额与 NaN 被拒。
	for _, amount := range []float64{-1, math.NaN()} {
		_, _, err = svc.SaveAsset(ctx, service.AssetInput{
			Name: "坏金额", MonthlyRent: floatPtr(amount),
		})
		if !errors.As(err, &validation) || validation.Items[0].Field != "monthly_rent" ||
			!strings.Contains(validation.Items[0].Message, "非负") {
			t.Fatalf("amount %v err = %v", amount, err)
		}
	}

	// 变更记录包含租金方案与金额的展示值。
	logs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{
		Entity: model.ChangeEntityAsset, EntityID: asset.ID, Limit: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	var rentRows []model.FieldChange
	for _, entry := range logs.Items {
		for _, change := range entry.Changes {
			if change.Field == "rent" {
				rentRows = append(rentRows, change)
			}
		}
	}
	if len(rentRows) == 0 {
		t.Fatalf("change log has no rent rows: %+v", logs.Items)
	}
	joined := ""
	for _, row := range rentRows {
		if row.Label != "租金方案与金额" {
			t.Fatalf("rent row label = %q", row.Label)
		}
		joined += row.Old + "→" + row.New + "\n"
	}
	for _, want := range []string{"日租折月 150.46 元/天", "年租平摊 36,000.00 元/年 + 150.00 元/天", "标准月租 3,000.00 元"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rent change rows missing %q: %s", want, joined)
		}
	}
}

// TestAssetDynamicFields covers the asset field architecture: only the name is
// a kernel field, every other field (the default address / room number / area /
// note included) is an ordinary field in Data; applicability, required
// enforcement, unknown keys and clearing behave like party fields.
func TestAssetDynamicFields(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()

	badScope := "parking"
	_, err := svc.CreateField(ctx, service.FieldInput{
		Entity: model.FieldEntityAsset, Key: "bad_scope", Label: "坏范围",
		Type: model.FieldTypeText, AppliesTo: &badScope,
	})
	requireFieldError(t, err, "invalid", "适用资产类型只能是")

	required := true
	orientation, err := svc.CreateField(ctx, service.FieldInput{
		Entity: model.FieldEntityAsset, Key: "orientation", Label: "朝向",
		Type: model.FieldTypeText, Required: &required,
	})
	if err != nil {
		t.Fatalf("create orientation field: %v", err)
	}
	if orientation.AppliesTo != "" {
		t.Fatalf("default scope = %q, want empty (all types)", orientation.AppliesTo)
	}
	houseScope := model.AssetTypeHouse
	decor, err := svc.CreateField(ctx, service.FieldInput{
		Entity: model.FieldEntityAsset, Key: "decor", Label: "装修",
		Type: model.FieldTypeSelect, Options: []string{"精装", "简装"}, AppliesTo: &houseScope,
	})
	if err != nil {
		t.Fatalf("create decor field: %v", err)
	}
	if decor.AppliesTo != model.AssetTypeHouse {
		t.Fatalf("decor scope = %q, want house", decor.AppliesTo)
	}
	// 适用类型可改回全部类型；非法值仍被拒绝。
	allTypes := ""
	if _, err := svc.UpdateField(ctx, decor.ID, service.FieldInput{AppliesTo: &allTypes}); err != nil {
		t.Fatalf("clear asset scope: %v", err)
	}
	reloaded, err := rd.GetFieldDefinition(ctx, decor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.AppliesTo != "" {
		t.Fatalf("cleared scope = %q, want empty", reloaded.AppliesTo)
	}
	if _, err := svc.UpdateField(ctx, decor.ID, service.FieldInput{AppliesTo: &badScope}); err == nil ||
		!strings.Contains(err.Error(), "适用资产类型只能是") {
		t.Fatalf("invalid scope update err = %v", err)
	}
	defaultFacing := "南"
	if _, err := svc.CreateField(ctx, service.FieldInput{
		Entity: model.FieldEntityAsset, Key: "facing_default", Label: "默认朝向",
		Type: model.FieldTypeText, DefaultValue: &defaultFacing,
	}); err != nil {
		t.Fatalf("create default field: %v", err)
	}

	// 未知键与内核键都不允许出现在 data 中。
	for _, data := range []map[string]any{
		{"unknown": "x"},
		{model.FieldAssetName: "名称"},
	} {
		_, _, err := svc.SaveAsset(ctx, service.AssetInput{Name: "字段校验房产", Data: data})
		if err == nil || !strings.Contains(err.Error(), "字段未定义") {
			t.Fatalf("data %v should be rejected, got %v", data, err)
		}
	}
	// 必填的自定义字段在创建时拦截。
	_, _, err = svc.SaveAsset(ctx, service.AssetInput{Name: "缺朝向房产"})
	if err == nil || !strings.Contains(err.Error(), "朝向：必填") {
		t.Fatalf("required custom field err = %v", err)
	}

	asset, _, err := svc.SaveAsset(ctx, service.AssetInput{
		Name: "幸福里 1-101",
		Data: map[string]any{
			"address": "幸福路 1 号", "orientation": "朝南", "decor": "精装",
		},
	})
	if err != nil {
		t.Fatalf("save asset with data: %v", err)
	}
	if asset.Data["orientation"] != "朝南" || asset.Data["decor"] != "精装" {
		t.Fatalf("asset data = %#v", asset.Data)
	}
	if asset.Data["facing_default"] != "南" {
		t.Fatalf("default value not applied: %#v", asset.Data)
	}
	stored, err := rd.GetAsset(ctx, asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Data["orientation"] != "朝南" {
		t.Fatalf("stored data = %#v", stored.Data)
	}

	// 省略 data 的更新保留其余字段值；显式空值清除该键。
	updated, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name,
		Data: map[string]any{"address": "幸福路 1 号（北门）"},
	})
	if err != nil {
		t.Fatalf("update without data: %v", err)
	}
	if updated.Data["orientation"] != "朝南" || updated.Data["decor"] != "精装" {
		t.Fatalf("data lost by partial update: %#v", updated.Data)
	}
	updated, _, err = svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name,
		Data: map[string]any{"decor": ""},
	})
	if err != nil {
		t.Fatalf("clear decor: %v", err)
	}
	if _, ok := updated.Data["decor"]; ok {
		t.Fatalf("decor should be cleared: %#v", updated.Data)
	}
	if updated.Data["orientation"] != "朝南" {
		t.Fatalf("orientation lost while clearing decor: %#v", updated.Data)
	}

	// 默认地址字段是普通字段：必填由用户配置，缺省被拦截。
	addressField, err := rd.GetFieldByKey(ctx, model.FieldEntityAsset, "address")
	if err != nil {
		t.Fatal(err)
	}
	if addressField.BuiltIn || addressField.AppliesTo != model.AssetTypeHouse {
		t.Fatalf("address field = %+v, want ordinary house-scoped field", addressField)
	}
	if _, err := svc.UpdateField(ctx, addressField.ID, service.FieldInput{Required: &required}); err != nil {
		t.Fatalf("require address field: %v", err)
	}
	_, _, err = svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name, Data: map[string]any{"address": ""},
	})
	var validation *service.ValidationErrors
	if !errors.As(err, &validation) || len(validation.Items) != 1 ||
		validation.Items[0].Field != "address" {
		t.Fatalf("required address err = %v", err)
	}

	// 名称是系统必填，不可取消。
	nameField := builtInField(t, rd, model.FieldEntityAsset, model.FieldAssetName)
	_, err = svc.UpdateField(ctx, nameField.ID, service.FieldInput{Required: boolPtr(false)})
	requireFieldError(t, err, "invalid", "内置字段「名称」必须保持必填")

	// 归档必填的普通字段后不再拦截，已录数据保留。
	if _, err := svc.ArchiveField(ctx, addressField.ID); err != nil {
		t.Fatalf("archive address field: %v", err)
	}
	archived, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name,
	})
	if err != nil {
		t.Fatalf("save after archiving required field: %v", err)
	}
	if archived.Data["address"] != "幸福路 1 号（北门）" {
		t.Fatalf("archived field value lost: %#v", archived.Data)
	}
}
