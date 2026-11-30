package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func floatPtr(v float64) *float64 { return &v }

func TestAssetLifecycle(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()

	asset, warnings, err := svc.SaveAsset(ctx, service.AssetInput{
		Name: "幸福里 3 号院 2 单元 501", Address: "幸福路 3 号", RoomNo: "2-501",
		AreaSqm: floatPtr(89.5), Note: "临近地铁",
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
	if asset.AreaSqm == nil || *asset.AreaSqm != 89.5 {
		t.Fatalf("area_sqm = %v, want 89.5", asset.AreaSqm)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}

	stored, err := rd.GetAsset(ctx, asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != asset.Name || stored.RoomNo != "2-501" {
		t.Fatalf("stored asset mismatch: %#v", stored)
	}

	// 同名档案只给出非阻断提示。
	_, warnings, err = svc.SaveAsset(ctx, service.AssetInput{Name: asset.Name})
	if err != nil {
		t.Fatalf("save duplicate name: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "同名房产") {
		t.Fatalf("warnings = %v, want duplicate-name hint", warnings)
	}

	// 更新：留空面积即清除；未提交 enabled 时保持启用。
	updated, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name, Address: "幸福路 3 号（北门）", RoomNo: "2-501",
	})
	if err != nil {
		t.Fatalf("update asset: %v", err)
	}
	if updated.AreaSqm != nil {
		t.Fatalf("area should be cleared, got %v", *updated.AreaSqm)
	}
	if !updated.Enabled {
		t.Fatal("enabled should be preserved when not submitted")
	}
	if updated.Address != "幸福路 3 号（北门）" {
		t.Fatalf("address = %q", updated.Address)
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

	_, _, err = svc.SaveAsset(ctx, service.AssetInput{Name: "负面积", AreaSqm: floatPtr(-1)})
	if !errors.As(err, &validation) || validation.Items[0].Field != "area_sqm" {
		t.Fatalf("negative area err = %v", err)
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

// TestAssetDynamicFields covers the asset field architecture: built-in fields
// keep their columns while user-defined fields live in Data; applicability,
// required enforcement (locked name + user-configurable built-ins), unknown
// keys and clearing behave like party fields.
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

	// 未知键与内置键都不允许出现在 data 中。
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
		Name: "幸福里 1-101", Address: "幸福路 1 号",
		Data: map[string]any{"orientation": "朝南", "decor": "精装"},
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

	// 省略 data 的更新保留自定义值；显式空值清除该键。
	updated, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name, Address: "幸福路 1 号（北门）",
	})
	if err != nil {
		t.Fatalf("update without data: %v", err)
	}
	if updated.Data["orientation"] != "朝南" || updated.Data["decor"] != "精装" {
		t.Fatalf("data lost by partial update: %#v", updated.Data)
	}
	updated, _, err = svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name, Address: "幸福路 1 号（北门）",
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

	// 内置字段的必填由用户配置：地址设为必填后缺省被拦截。
	addressField := builtInField(t, rd, model.FieldEntityAsset, model.FieldAssetAddress)
	if _, err := svc.UpdateField(ctx, addressField.ID, service.FieldInput{Required: &required}); err != nil {
		t.Fatalf("require built-in address: %v", err)
	}
	_, _, err = svc.SaveAsset(ctx, service.AssetInput{ID: asset.ID, Name: asset.Name})
	var validation *service.ValidationErrors
	if !errors.As(err, &validation) || len(validation.Items) != 1 ||
		validation.Items[0].Field != model.FieldAssetAddress {
		t.Fatalf("required built-in address err = %v", err)
	}

	// 名称是系统必填，不可取消。
	nameField := builtInField(t, rd, model.FieldEntityAsset, model.FieldAssetName)
	_, err = svc.UpdateField(ctx, nameField.ID, service.FieldInput{Required: boolPtr(false)})
	requireFieldError(t, err, "invalid", "内置字段「名称」必须保持必填")

	// 归档必填的自定义字段后不再拦截，已录数据保留。
	if _, err := svc.ArchiveField(ctx, orientation.ID); err != nil {
		t.Fatalf("archive orientation: %v", err)
	}
	archived, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name, Address: "幸福路 1 号（北门）",
	})
	if err != nil {
		t.Fatalf("save after archiving required field: %v", err)
	}
	if archived.Data["orientation"] != "朝南" {
		t.Fatalf("archived field value lost: %#v", archived.Data)
	}
}
