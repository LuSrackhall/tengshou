package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// AssetInput is the editable payload for a property (asset) archive. The
// kernel keeps only the identity (name) and the type switch; every other
// field — address, room number, area, note and user-defined fields — travels
// through Data by field key, exactly like contract and party ordinary fields.
// Enabled nil keeps the current switch (disable/enable is an explicit action,
// not an implicit form default).
type AssetInput struct {
	ID        string         `json:"id"`
	AssetType string         `json:"asset_type"`
	Name      string         `json:"name"`
	Data      map[string]any `json:"data"`
	Enabled   *bool          `json:"enabled"`
	// 租金方案与三种方案的金额（S1 / REQ-001）。指针区分「未提交」与
	// 「显式 0」：旧客户端、停用/启用这类部分更新不带租金字段，服务端保持
	// 原值；表单总是提交全部四项，切换方案不丢已填金额。
	RentScheme  *string  `json:"rent_scheme"`
	MonthlyRent *float64 `json:"monthly_rent"`
	DailyRent   *float64 `json:"daily_rent"`
	AnnualRent  *float64 `json:"annual_rent"`
}

// assetFieldLabels 是资产档案变更记录的字段中文名：内核列由固定映射提供，
// 其余字段（含默认的地址 / 房号 / 面积 / 备注）的标签从字段定义补充。
func (s *Service) assetFieldLabels(ctx context.Context) map[string]string {
	labels := map[string]string{
		"asset_type": "资产类型",
		"name":       "名称",
		"enabled":    "启用状态",
		// 变更记录里租金方案与金额合并成一条「租金方案与金额」展示值。
		"rent":         "租金方案与金额",
		"rent_scheme":  "租金方案",
		"monthly_rent": "月租金",
		"daily_rent":   "日租金",
		"annual_rent":  "年租金",
	}
	for key, label := range s.fieldLabels(ctx, model.FieldEntityAsset) {
		labels[key] = label
	}
	return labels
}

// ListAssets returns property archives matching f.
func (s *Service) ListAssets(ctx context.Context, f model.ListFilter) (model.List[model.Asset], error) {
	return s.rd.ListAssets(ctx, f)
}

// SaveAsset creates or updates a property archive. It returns non-blocking
// warnings such as a duplicated archive name.
func (s *Service) SaveAsset(ctx context.Context, in AssetInput) (model.Asset, []string, error) {
	var existing *model.Asset
	if id := strings.TrimSpace(in.ID); id != "" {
		a, err := s.rd.GetAsset(ctx, id)
		if err != nil {
			if isNotFound(err) {
				return model.Asset{}, nil, business("not_found", "资产档案不存在")
			}
			return model.Asset{}, nil, err
		}
		existing = &a
	}
	asset, warnings, err := s.buildAsset(ctx, in, existing)
	if err != nil {
		return model.Asset{}, nil, err
	}
	if err := s.st.PutAsset(ctx, &asset); err != nil {
		return model.Asset{}, nil, err
	}
	// 重读持久化行：派生字段（如 lease_status）只在读取路径计算，保存响应
	// 与后续变更记录必须基于同一份数据，避免两条派生规则漂移。
	persisted, err := s.rd.GetAsset(ctx, asset.ID)
	if err != nil {
		return model.Asset{}, nil, fmt.Errorf("读取保存后的资产档案: %w", err)
	}
	asset = persisted
	action := model.ChangeActionCreate
	summary := fmt.Sprintf("新建资产档案「%s」", asset.Name)
	var changes []model.FieldChange
	if existing != nil {
		action = model.ChangeActionUpdate
		summary = fmt.Sprintf("修改资产档案「%s」", asset.Name)
		if existing.Enabled != asset.Enabled {
			if asset.Enabled {
				summary = fmt.Sprintf("启用资产档案「%s」", asset.Name)
			} else {
				summary = fmt.Sprintf("停用资产档案「%s」", asset.Name)
			}
		}
		changes = diffValueMaps(s.assetValues(ctx, existing), s.assetValues(ctx, &asset),
			s.assetFieldLabels(ctx))
	} else {
		changes = changesFromValues(s.assetValues(ctx, &asset), s.assetFieldLabels(ctx))
	}
	s.logChange(ctx, model.ChangeEntityAsset, asset.ID, action, summary, changes)
	return asset, warnings, nil
}

func (s *Service) buildAsset(ctx context.Context, in AssetInput, existing *model.Asset) (model.Asset, []string, error) {
	fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityAsset, false)
	if err != nil {
		return model.Asset{}, nil, err
	}
	validation := &ValidationErrors{}
	asset := model.Asset{AssetType: model.AssetTypeHouse, Enabled: true, Data: map[string]any{}}
	if existing != nil {
		asset = *existing
		asset.Data = copyData(existing.Data)
	}
	if assetType, ok := normalizeAssetType(in.AssetType); ok {
		asset.AssetType = assetType
	} else {
		validation.add("asset_type", "资产类型", "目前只支持 房产")
	}
	asset.Name = strings.TrimSpace(in.Name)
	if asset.Name == "" {
		validation.add("name", "名称", "不能为空")
	} else {
		asset.Name = truncateRunes(asset.Name, 120)
	}
	if in.Enabled != nil {
		asset.Enabled = *in.Enabled
	}
	applyAssetRent(in, &asset, validation)
	// 动态字段：仅校验与当前资产类型匹配的定义；未知键拒绝，类型/必填与
	// 合同、相对方同口径。名称是唯一的内核字段（系统必填锁定），其余字段
	// （含默认的地址 / 房号 / 面积 / 备注）的必填由用户在字段页配置。
	applicable := applicableAssetFields(fields, asset.AssetType)
	applyDynamicFieldInput(applicable, asset.Data, in.Data, existing == nil, validation)
	if err := validation.errOrNil(); err != nil {
		return model.Asset{}, nil, err
	}
	warnings := []string{}
	if asset.Name != "" {
		matches, err := s.rd.FindAssetsByName(ctx, asset.Name)
		if err != nil {
			return model.Asset{}, nil, err
		}
		for _, m := range matches {
			if existing != nil && m.ID == existing.ID {
				continue
			}
			warnings = append(warnings,
				fmt.Sprintf("档案中已存在同名房产「%s」（%s）；如非同一套，请在名称中区分",
					asset.Name, m.ID))
		}
	}
	return asset, warnings, nil
}

// applicableAssetFields keeps the definitions that apply to one asset type:
// an empty AppliesTo means every type, a concrete value restricts the field to
// that type. Only house exists today; the filter keeps later types additive.
func applicableAssetFields(fields []model.FieldDefinition, assetType string) []model.FieldDefinition {
	out := make([]model.FieldDefinition, 0, len(fields))
	for _, field := range fields {
		if field.AppliesTo != "" && field.AppliesTo != assetType {
			continue
		}
		out = append(out, field)
	}
	return out
}

// DeleteAsset removes a property archive that no contract references.
// Referenced archives stay for history and can be disabled instead.
func (s *Service) DeleteAsset(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	asset, err := s.rd.GetAsset(ctx, id)
	if err != nil {
		if isNotFound(err) {
			return business("not_found", "资产档案不存在")
		}
		return err
	}
	count, err := s.rd.CountContractsByAsset(ctx, id)
	if err != nil {
		return err
	}
	if count > 0 {
		return business("in_use", "该房产被 %d 份合同引用，不能删除；如需停用请使用「停用」", count)
	}
	if err := s.st.DeleteAsset(ctx, id); err != nil {
		return err
	}
	s.logChange(ctx, model.ChangeEntityAsset, id, model.ChangeActionDelete,
		fmt.Sprintf("删除资产档案「%s」", asset.Name), nil)
	return nil
}

// normalizeAssetType accepts house (the only v0.2 kind) and its empty default.
func normalizeAssetType(kind string) (string, bool) {
	switch strings.TrimSpace(kind) {
	case "", model.AssetTypeHouse:
		return model.AssetTypeHouse, true
	}
	return "", false
}

// normalizeRentScheme accepts the three monthly-rent schemes (S1) and the
// empty default (标准月租).
func normalizeRentScheme(scheme string) (string, bool) {
	switch strings.TrimSpace(scheme) {
	case "", model.RentSchemeNaturalMonth:
		return model.RentSchemeNaturalMonth, true
	case model.RentSchemeDailyToMonth:
		return model.RentSchemeDailyToMonth, true
	case model.RentSchemeAnnualAverage:
		return model.RentSchemeAnnualAverage, true
	}
	return "", false
}

// applyAssetRent normalizes the rent scheme and validates the three amounts
// (S1): finite, non-negative and rounded to two decimals. Amounts may stay 0
// (legacy / self-use assets); auto-priced contracts require > 0 per scheme
// when signing (S2). Unsubmitted (nil) fields keep the existing values so old
// clients and partial updates never wipe rent.
func applyAssetRent(in AssetInput, asset *model.Asset, validation *ValidationErrors) {
	if in.RentScheme != nil {
		scheme, ok := normalizeRentScheme(*in.RentScheme)
		if !ok {
			validation.add("rent_scheme", "租金方案", "请选择 标准月租 / 日租折月 / 年租平摊")
		} else {
			asset.RentScheme = scheme
		}
	}
	if asset.RentScheme == "" {
		asset.RentScheme = model.RentSchemeNaturalMonth
	}
	applyRentAmount(in.MonthlyRent, "monthly_rent", "月租金", &asset.MonthlyRent, validation)
	applyRentAmount(in.DailyRent, "daily_rent", "日租金", &asset.DailyRent, validation)
	applyRentAmount(in.AnnualRent, "annual_rent", "年租金", &asset.AnnualRent, validation)
}

func applyRentAmount(in *float64, field, label string, dst *float64, validation *ValidationErrors) {
	if in == nil {
		return
	}
	if math.IsNaN(*in) || math.IsInf(*in, 0) || *in < 0 {
		validation.add(field, label, "必须是非负数字")
		return
	}
	*dst = math.Round(*in*100) / 100
}

// rentSchemeLabel renders a scheme's Chinese label for change-log summaries.
func rentSchemeLabel(scheme string) string {
	switch scheme {
	case model.RentSchemeDailyToMonth:
		return "日租折月"
	case model.RentSchemeAnnualAverage:
		return "年租平摊"
	default:
		return "标准月租"
	}
}

// rentDisplayValue renders the active scheme with its amounts as one change-log
// value, e.g. 标准月租 3,000.00 元 / 日租折月 150.00 元/天 /
// 年租平摊 36,000.00 元/年 + 150.00 元/天.
func rentDisplayValue(asset *model.Asset) string {
	scheme := asset.RentScheme
	if scheme == "" {
		scheme = model.RentSchemeNaturalMonth
	}
	switch scheme {
	case model.RentSchemeDailyToMonth:
		return fmt.Sprintf("%s %s 元/天", rentSchemeLabel(scheme), formatMoneyValue(asset.DailyRent))
	case model.RentSchemeAnnualAverage:
		return fmt.Sprintf("%s %s 元/年 + %s 元/天", rentSchemeLabel(scheme),
			formatMoneyValue(asset.AnnualRent), formatMoneyValue(asset.DailyRent))
	default:
		return fmt.Sprintf("%s %s 元", rentSchemeLabel(scheme), formatMoneyValue(asset.MonthlyRent))
	}
}

func assetTypeLabel(kind string) string {
	if kind == model.AssetTypeHouse {
		return "房产"
	}
	return kind
}

func (s *Service) assetValues(ctx context.Context, asset *model.Asset) map[string]string {
	enabled := "否"
	if asset.Enabled {
		enabled = "是"
	}
	values := map[string]string{
		"asset_type": assetTypeLabel(asset.AssetType),
		"name":       asset.Name,
		"enabled":    enabled,
		// 方案与金额合成一条展示值进入变更记录（见 assetFieldLabels）。
		"rent": rentDisplayValue(asset),
	}
	fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityAsset, true)
	if err != nil {
		return values
	}
	for _, field := range fields {
		if field.BuiltIn {
			continue
		}
		values[field.Key] = displayValue(asset.Data[field.Key])
	}
	return values
}

// changesFromValues lists non-empty values in key order; used for create
// entries so the audit log shows what the new record started with.
func changesFromValues(values, labels map[string]string) []model.FieldChange {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	changes := []model.FieldChange{}
	for _, key := range keys {
		if values[key] == "" {
			continue
		}
		changes = append(changes, model.FieldChange{
			Field: key, Label: labels[key], Old: "", New: values[key],
		})
	}
	return changes
}
