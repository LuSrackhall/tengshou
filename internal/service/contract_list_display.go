package service

// 合同台账只读展示明细（issue #158 / IR-1）：app 合同列表为每件关联资产
// 附带名称与计价明细（asset_name/months/partial_days/formula），供前端
// 「自动」角标说明来源。只读展示：不写库、不改 contract.Amount；算法复用
// billing.go 的 BillAssetsDetailed。

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// attachContractAssetDisplay fills the read-only asset display fields on the
// app contract list items. A batch query failure aborts the list with a
// wrapped error; a per-contract billing breakdown failure (e.g. a snapshot
// whose rent is invalid) only logs a warning and keeps the asset names, so
// the ledger never breaks on legacy data. Drafts without a complete lease term
// skip the billing step silently.
func (s *Service) attachContractAssetDisplay(ctx context.Context, items []model.Contract) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	for i := range items {
		if id := strings.TrimSpace(items[i].ID); id != "" {
			ids = append(ids, id)
		}
	}
	linksByContract, err := s.rd.ListContractAssetsWithNames(ctx, ids)
	if err != nil {
		return fmt.Errorf("读取合同资产快照: %w", err)
	}
	for i := range items {
		links := linksByContract[items[i].ID]
		if len(links) == 0 {
			continue
		}
		items[i].Assets = links
		if items[i].PricingMode != model.PricingModeAssets ||
			items[i].LeaseStart == "" || items[i].LeaseEnd == "" {
			continue
		}
		details, err := BillAssetsDetailed(snapshotBillingAssets(links), items[i].LeaseStart, items[i].LeaseEnd)
		if err != nil {
			slog.Warn("合同台账自动金额来源明细无法计算", "contract_id", items[i].ID, "error", err)
			continue
		}
		for j := range links {
			if j >= len(details) {
				break
			}
			links[j].Months = details[j].Months
			links[j].PartialDays = details[j].PartialDays
			links[j].Formula = details[j].Formula
		}
	}
	return nil
}
