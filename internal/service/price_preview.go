package service

// 计价预览（S2.9 / PRICE-1）：合同表单实时显示每件资产的方案 / 租金 /
// 小计与合计。快照口径与保存逻辑完全一致——草稿（或未提供合同 id）按资产
// 档案当前租金计算；已签约合同沿用已存签约快照。算法只在 billing.go 实现，
// 本接口只读、不写库，前端不复制计费规则。

import (
	"context"
	"fmt"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// PricePreviewInput is the POST /app/api/v1/contracts/price-preview payload.
type PricePreviewInput struct {
	// ContractID 为空表示新建；对应合同为草稿时按档案当前租金，已签约时
	// 沿用已存快照。
	ContractID   string               `json:"contract_id"`
	LeaseStart   string               `json:"lease_start"`
	LeaseEnd     string               `json:"lease_end"`
	TerminatedOn string               `json:"terminated_on"`
	Assets       []ContractAssetInput `json:"assets"`
}

// PricePreviewAsset is one asset's preview line: rent snapshot, billed months
// and partial days, subtotal and a readable formula (display only).
type PricePreviewAsset struct {
	AssetID     string  `json:"asset_id"`
	AssetName   string  `json:"asset_name"`
	RentScheme  string  `json:"rent_scheme"`
	MonthlyRent float64 `json:"monthly_rent,omitempty"`
	DailyRent   float64 `json:"daily_rent,omitempty"`
	AnnualRent  float64 `json:"annual_rent,omitempty"`
	Months      int     `json:"months"`
	PartialDays int     `json:"partial_days"`
	Amount      float64 `json:"amount"`
	Formula     string  `json:"formula,omitempty"`
}

// PricePreview is the preview response: per-asset lines, the total amount and
// non-blocking warnings (e.g. disabled assets, incomplete lease term).
type PricePreview struct {
	Items    []PricePreviewAsset `json:"items"`
	Amount   float64             `json:"amount"`
	Warnings []string            `json:"warnings"`
}

// PreviewContractPrice computes the receivable preview without writing.
// Missing rent for a scheme is a business error naming the asset; a missing
// lease term returns amount 0 plus the 「待补全租期后计算」 warning (drafts may
// complete the term later).
func (s *Service) PreviewContractPrice(ctx context.Context, in PricePreviewInput) (PricePreview, error) {
	preview := PricePreview{Items: []PricePreviewAsset{}, Warnings: []string{}}
	leaseStart := strings.TrimSpace(in.LeaseStart)
	leaseEnd := strings.TrimSpace(in.LeaseEnd)

	var existing *model.Contract
	if id := strings.TrimSpace(in.ContractID); id != "" {
		contract, err := s.rd.GetContract(ctx, id)
		if err != nil {
			if isNotFound(err) {
				return preview, business("not_found", "合同不存在")
			}
			return preview, err
		}
		existing = &contract
	}

	archives := map[string]*model.Asset{}
	links := []model.ContractAsset{}
	if existing != nil && existing.Status != model.ContractDraft {
		if existing.PricingMode != model.PricingModeAssets {
			// 手工金额合同不参与自动计价，也没有可预览的计算。
			return preview, nil
		}
		leaseStart, leaseEnd = existing.LeaseStart, existing.LeaseEnd
		links = append(links, existing.Assets...)
	} else {
		// 草稿合同：请求未带租期时回退到合同已存的租期。
		if existing != nil {
			if leaseStart == "" {
				leaseStart = existing.LeaseStart
			}
			if leaseEnd == "" {
				leaseEnd = existing.LeaseEnd
			}
		}
		ids := make([]string, 0, len(in.Assets))
		seen := map[string]bool{}
		for _, item := range in.Assets {
			id := strings.TrimSpace(item.AssetID)
			if id == "" {
				continue
			}
			if seen[id] {
				return preview, business("duplicate_asset", "同一资产不能重复选择")
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			return preview, nil
		}
		for _, id := range ids {
			asset, err := s.rd.GetAsset(ctx, id)
			if err != nil {
				if isNotFound(err) {
					return preview, business("invalid_assets", "资产档案不存在（%s）", id)
				}
				return preview, err
			}
			scheme := asset.RentScheme
			if scheme == "" {
				scheme = model.RentSchemeNaturalMonth
			}
			loaded := asset
			archives[id] = &loaded
			if !asset.Enabled {
				preview.Warnings = append(preview.Warnings, fmt.Sprintf("资产「%s」已停用，签约请留意", asset.Name))
			}
			links = append(links, model.ContractAsset{
				AssetID: id, RentScheme: scheme,
				MonthlyRent: asset.MonthlyRent, DailyRent: asset.DailyRent, AnnualRent: asset.AnnualRent,
			})
		}
		// 草稿/新建：方案所需金额必须 > 0，错误要指明是哪件资产。
		for _, link := range links {
			if err := checkAssetRentForBilling(link, archives[link.AssetID]); err != nil {
				return preview, err
			}
		}
	}
	if len(links) == 0 {
		return preview, nil
	}

	items := make([]PricePreviewAsset, len(links))
	for i, link := range links {
		name := link.AssetID
		if asset := archives[link.AssetID]; asset != nil {
			name = asset.Name
		} else if asset, err := s.rd.GetAsset(ctx, link.AssetID); err == nil {
			name = asset.Name
		}
		items[i] = PricePreviewAsset{
			AssetID: link.AssetID, AssetName: name, RentScheme: link.RentScheme,
			MonthlyRent: link.MonthlyRent, DailyRent: link.DailyRent, AnnualRent: link.AnnualRent,
		}
	}
	preview.Items = items
	if leaseStart == "" || leaseEnd == "" {
		preview.Warnings = append(preview.Warnings, "待补全租期后计算")
		return preview, nil
	}
	end := leaseEnd
	if terminatedOn := strings.TrimSpace(in.TerminatedOn); terminatedOn != "" {
		settled, err := settlementEndInclusive(leaseEnd, terminatedOn)
		if err != nil {
			return preview, err
		}
		end = settled
	}
	details, err := BillAssetsDetailed(snapshotBillingAssets(links), leaseStart, end)
	if err != nil {
		return preview, err
	}
	total := int64(0)
	for i, detail := range details {
		items[i].Months = detail.Months
		items[i].PartialDays = detail.PartialDays
		items[i].Amount = detail.Amount
		items[i].Formula = detail.Formula
		total += detail.AmountCents
	}
	preview.Amount = CentsToMoney(total)
	return preview, nil
}
