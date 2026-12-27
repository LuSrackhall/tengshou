package service

// 合同计价接线（S2.4 / requirements REQ-002~REQ-004）：把写入面的资产 id
// 列表解析成合同关联快照，按计价引擎计算每件资产的全额应收；签约后沿用
// 已存快照，草稿保存时按资产档案当前租金重新取快照。计价算法只在
// billing.go 实现，本文件只做服务层编排；金额一律以服务端计算结果为准。
//
// 写入面的 assets 是 [{asset_id}]，读取面的 contract.assets 是完整快照
// （含方案/租金/应收），两者同名不同形；租金快照由服务端从资产档案读取，
// 客户端无法伪造。

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// ContractAssetInput is one write-side asset link. Only the asset id is
// accepted; the rent snapshot is loaded from the archive server-side.
type ContractAssetInput struct {
	AssetID string `json:"asset_id"`
}

// toContractAssetInputs converts stored snapshots back to write-side inputs
// (Excel round-trips and renewal drafts reuse them to keep the links). A nil
// input stays nil so "not provided / keep stored links" stays distinguishable
// from an explicit empty list.
func toContractAssetInputs(links []model.ContractAsset) []ContractAssetInput {
	if links == nil {
		return nil
	}
	out := make([]ContractAssetInput, 0, len(links))
	for _, link := range links {
		out = append(out, ContractAssetInput{AssetID: link.AssetID})
	}
	return out
}

// contractPricingState is the resolved asset-link state for one save.
type contractPricingState struct {
	pricingMode string
	// links is the ordered link list (rent fields may still be zero during
	// occupancy validation; materializeContractPricing fills the snapshot).
	links []model.ContractAsset
	// archives maps asset id to the loaded archive (missing ids are absent).
	archives map[string]*model.Asset
	// fromInput marks ids that came from the request payload; only those are
	// validated for existence (stored links of historic rows are kept as-is).
	fromInput map[string]bool
}

// resolveContractAssetLinks validates the write-side asset payload and decides
// which links the next contract version carries. Asset existence errors are
// collected into validation; duplicate/illegal combinations return business
// errors directly.
func (s *Service) resolveContractAssetLinks(ctx context.Context, in ContractInput, existing *model.Contract, validation *ValidationErrors) (contractPricingState, error) {
	state := contractPricingState{
		pricingMode: model.PricingModeManual,
		archives:    map[string]*model.Asset{},
		fromInput:   map[string]bool{},
	}
	if existing != nil && existing.PricingMode != "" {
		state.pricingMode = existing.PricingMode
	}
	// 新建合同可显式声明计价口径；更新忽略该字段并保持已存口径。
	requestedMode := strings.TrimSpace(in.PricingMode)
	if existing == nil {
		switch requestedMode {
		case "":
		case model.PricingModeManual, model.PricingModeAssets:
			state.pricingMode = requestedMode
		default:
			validation.add("pricing_mode", "计价方式", "只能是 manual 或 assets")
		}
	}

	var ids []string
	switch {
	case in.Assets != nil:
		seen := map[string]bool{}
		for _, item := range in.Assets {
			id := strings.TrimSpace(item.AssetID)
			if id == "" {
				continue
			}
			if seen[id] {
				return state, business("duplicate_asset", "同一资产不能重复选择")
			}
			seen[id] = true
			ids = append(ids, id)
			state.fromInput[id] = true
		}
		if existing == nil && len(ids) > 0 && requestedMode == "" {
			// 未声明口径时，新建合同携带资产 → 自动计价（S2.4）；空数组/缺省保持手工金额。
			state.pricingMode = model.PricingModeAssets
		}
	case existing == nil:
		if id := strings.TrimSpace(in.AssetID); id != "" {
			ids = append(ids, id)
			state.fromInput[id] = true
		}
	default:
		// Assets 缺省 = 保持原关联。旧客户端仍可用 asset_id 单值改挂接；
		// 自动计价合同忽略它（asset_id 只是第一件资产的兼容镜像）。
		if state.pricingMode == model.PricingModeManual {
			if id := strings.TrimSpace(in.AssetID); id != "" && id != existing.AssetID {
				ids = append(ids, id)
				state.fromInput[id] = true
			}
		}
		if len(ids) == 0 {
			for _, link := range existing.Assets {
				ids = append(ids, link.AssetID)
			}
		}
	}
	if in.Assets != nil || existing == nil {
		if state.pricingMode == model.PricingModeAssets && len(ids) == 0 {
			return state, business("invalid_assets", "自动计价合同至少选择一件资产")
		}
		if state.pricingMode == model.PricingModeManual && len(ids) > 1 {
			return state, business("invalid_assets", "多资产合同必须按资产自动计价")
		}
	}

	for _, id := range ids {
		asset, err := s.rd.GetAsset(ctx, id)
		if err != nil {
			if !isNotFound(err) {
				return state, err
			}
			if state.fromInput[id] {
				field, label := "assets", "租赁资产"
				if existing == nil && in.Assets == nil {
					// 单资产历史写法报在「房产」字段，保持旧前端定位。
					field, label = model.FieldAssetID, "房产"
				}
				validation.add(field, label, "档案不存在")
			}
			continue
		}
		loaded := asset
		state.archives[id] = &loaded
	}

	state.links = make([]model.ContractAsset, 0, len(ids))
	for i, id := range ids {
		state.links = append(state.links, model.ContractAsset{AssetID: id, Position: i})
	}
	return state, nil
}

// materializeContractPricing fills the snapshot rents, per-asset amounts,
// contract amount/deposit and the asset_id compatibility mirror on contract.
// Draft saves (and creates) re-snapshot from the archives; signed contracts
// keep their stored snapshots untouched.
func materializeContractPricing(contract *model.Contract, in ContractInput, existing *model.Contract, state contractPricingState, warnings *[]string) error {
	contract.PricingMode = state.pricingMode
	contract.Deposit = math.Round(in.Deposit*100) / 100

	reSnapshot := existing == nil || existing.Status == model.ContractDraft
	next := make([]model.ContractAsset, 0, len(state.links))
	if !reSnapshot {
		// 已签约：沿用已存快照与顺序；资产清单的变更在内容锁处拦截。
		stored := make(map[string]model.ContractAsset, len(existing.Assets))
		for _, link := range existing.Assets {
			stored[link.AssetID] = link
		}
		for i, link := range state.links {
			snap, ok := stored[link.AssetID]
			if !ok {
				return business("immutable_content", immutableContentMessage)
			}
			snap.Position = i
			snap.Asset = nil
			next = append(next, snap)
		}
	} else {
		stored := map[string]model.ContractAsset{}
		if existing != nil {
			for _, link := range existing.Assets {
				stored[link.AssetID] = link
			}
		}
		for i, link := range state.links {
			asset := state.archives[link.AssetID]
			if asset == nil {
				// 档案缺失：保留已存快照（历史数据），不重新快照。
				if snap, ok := stored[link.AssetID]; ok {
					snap.Position = i
					snap.Asset = nil
					next = append(next, snap)
				}
				continue
			}
			scheme := asset.RentScheme
			if scheme == "" {
				scheme = model.RentSchemeNaturalMonth
			}
			next = append(next, model.ContractAsset{
				AssetID: link.AssetID, Position: i, RentScheme: scheme,
				MonthlyRent: asset.MonthlyRent, DailyRent: asset.DailyRent,
				AnnualRent: asset.AnnualRent,
			})
			if !asset.Enabled {
				*warnings = append(*warnings, fmt.Sprintf("资产「%s」已停用，签约请留意", asset.Name))
			}
		}
	}

	contract.Assets = next
	if len(next) > 0 {
		contract.AssetID = next[0].AssetID
	} else {
		contract.AssetID = ""
	}
	if contract.PricingMode != model.PricingModeAssets {
		// 手工金额合同不参与自动重算；金额来自输入。
		return nil
	}
	if !reSnapshot {
		// 已签约的自动计价合同金额已锁定，重算只会重复同一结果。
		contract.Amount = existing.Amount
		return nil
	}
	for i := range next {
		if err := checkAssetRentForBilling(next[i], state.archives[next[i].AssetID]); err != nil {
			return err
		}
	}
	if contract.LeaseStart == "" || contract.LeaseEnd == "" {
		if contract.Status == model.ContractActive {
			return business("invalid_lease_period",
				"自动计价合同生效前必须补全租期（起租日/到期日），并按资产租金计算金额")
		}
		for i := range next {
			next[i].Amount = 0
		}
		contract.Amount = 0
		*warnings = append(*warnings, "待补全租期后计算，金额暂按 0 保存；补全租期后自动重算")
		return nil
	}
	billings, err := BillAssets(snapshotBillingAssets(next), contract.LeaseStart, contract.LeaseEnd)
	if err != nil {
		return err
	}
	total := int64(0)
	for i := range billings {
		next[i].Amount = billings[i].Amount
		total += billings[i].AmountCents
	}
	contract.Amount = CentsToMoney(total)
	return nil
}

// checkAssetRentForBilling rejects an asset whose active scheme lacks the
// amount the billing engine needs, naming the archive so the user knows which
// asset to complete (REQ-001 ASSET-4/5).
func checkAssetRentForBilling(link model.ContractAsset, asset *model.Asset) error {
	name := link.AssetID
	if asset != nil {
		name = asset.Name
	}
	switch link.RentScheme {
	case "", model.RentSchemeNaturalMonth:
		if link.MonthlyRent <= 0 {
			return business("invalid_pricing",
				"资产「%s」未配置月租金（标准月租方案要求月租金大于 0），请先在资产档案中补填", name)
		}
	case model.RentSchemeDailyToMonth:
		if link.DailyRent <= 0 {
			return business("invalid_pricing",
				"资产「%s」未配置日租金（日租折月方案要求日租金大于 0），请先在资产档案中补填", name)
		}
	case model.RentSchemeAnnualAverage:
		if link.AnnualRent <= 0 {
			return business("invalid_pricing",
				"资产「%s」未配置年租金（年租平摊方案要求年租金大于 0），请先在资产档案中补填", name)
		}
		if link.DailyRent <= 0 {
			return business("invalid_pricing",
				"资产「%s」未配置日租金（年租平摊方案要求日租金大于 0，用于残月折算），请先在资产档案中补填", name)
		}
	default:
		return business("invalid_pricing", "资产「%s」的租金方案 %q 无效", name, link.RentScheme)
	}
	return nil
}

// snapshotBillingAssets converts stored snapshots into billing inputs.
func snapshotBillingAssets(links []model.ContractAsset) []BillingAsset {
	out := make([]BillingAsset, 0, len(links))
	for _, link := range links {
		out = append(out, BillingAsset{
			AssetID:     link.AssetID,
			RentScheme:  link.RentScheme,
			MonthlyRent: link.MonthlyRent,
			DailyRent:   link.DailyRent,
			AnnualRent:  link.AnnualRent,
		})
	}
	return out
}

// contractAssetSummary renders the ordered asset list for change-log values:
// 名称（方案/租金）, joined by 、.
func (s *Service) contractAssetSummary(ctx context.Context, links []model.ContractAsset) string {
	if len(links) == 0 {
		return ""
	}
	parts := make([]string, 0, len(links))
	for _, link := range links {
		name := link.AssetID
		if asset, err := s.rd.GetAsset(ctx, link.AssetID); err == nil {
			name = asset.Name
		}
		parts = append(parts, fmt.Sprintf("%s（%s）", name, contractAssetRentText(link)))
	}
	return strings.Join(parts, "、")
}

// contractAssetRentText renders one snapshot's scheme and rent for summaries.
func contractAssetRentText(link model.ContractAsset) string {
	switch link.RentScheme {
	case model.RentSchemeDailyToMonth:
		return fmt.Sprintf("%s %s 元/天", rentSchemeLabel(link.RentScheme), formatMoneyValue(link.DailyRent))
	case model.RentSchemeAnnualAverage:
		return fmt.Sprintf("%s %s 元/年 + %s 元/天", rentSchemeLabel(link.RentScheme),
			formatMoneyValue(link.AnnualRent), formatMoneyValue(link.DailyRent))
	default:
		return fmt.Sprintf("%s %s 元/月", rentSchemeLabel(link.RentScheme), formatMoneyValue(link.MonthlyRent))
	}
}
