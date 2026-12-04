package service

// 资产占用校验（S2.5 / LIFE-2）：合同改为生效时，逐资产检查租期与同一
// 资产的其他生效合同是否重叠。进入 S2 后合同可关联多件资产，校验逐件
// 进行，任一冲突即拦截并写明资产名称与冲突合同编号；草稿只提示；缺少
// 完整租期的历史合同不参与硬校验（只提示）；续签来源合同在本次保存中会
// 被联动终止，不参与冲突判断。

import (
	"context"
	"fmt"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// validateAssetOccupancy checks every linked asset of the next contract
// version and returns non-blocking warnings. A lease_conflict business error
// blocks the save when an effective contract overlaps another effective one.
func (s *Service) validateAssetOccupancy(ctx context.Context, contract *model.Contract, existing *model.Contract, renewalSource *model.Contract, linkRenewal bool, pricing contractPricingState) ([]string, error) {
	if len(pricing.links) == 0 {
		return nil, nil
	}
	warnings := []string{}
	conflicts := []string{}
	for _, link := range pricing.links {
		label := link.AssetID
		if asset := pricing.archives[link.AssetID]; asset != nil {
			label = asset.Name
		}
		exclude := ""
		if existing != nil {
			exclude = existing.ID
		}
		others, err := s.rd.ContractsForAsset(ctx, link.AssetID, exclude)
		if err != nil {
			return nil, err
		}
		active := []string{}
		overlaps := []string{}
		legacy := []string{}
		for _, other := range others {
			if linkRenewal && renewalSource != nil && other.ID == renewalSource.ID {
				continue
			}
			if other.Status != model.ContractActive {
				continue
			}
			if other.LeaseStart == "" || other.LeaseEnd == "" {
				legacy = append(legacy, other.ContractNo)
				continue
			}
			active = append(active, other.ContractNo)
			if leasePeriodsOverlap(*contract, other) {
				overlaps = append(overlaps, other.ContractNo)
			}
		}
		if contract.Status == model.ContractActive {
			if len(overlaps) > 0 {
				conflicts = append(conflicts, fmt.Sprintf(
					"资产「%s」的租期与生效合同（编号 %s）重叠", label, strings.Join(overlaps, "、")))
			} else if len(active) > 0 {
				warnings = append(warnings, fmt.Sprintf(
					"资产「%s」当前有生效中的合同（编号 %s），请确认不是同一租期内的重复录入",
					label, strings.Join(active, "、")))
			}
		} else if len(overlaps) > 0 {
			warnings = append(warnings, fmt.Sprintf(
				"资产「%s」的租期与生效合同（编号 %s）重叠；合同改为「生效」时将被拦截",
				label, strings.Join(overlaps, "、")))
		}
		if len(legacy) > 0 {
			warnings = append(warnings, fmt.Sprintf(
				"资产「%s」的合同（编号 %s）缺少完整租赁日期，未参与租期重叠校验",
				label, strings.Join(legacy, "、")))
		}
	}
	if contract.Status == model.ContractActive && (contract.LeaseStart == "" || contract.LeaseEnd == "") {
		warnings = append(warnings, "本合同未填写完整租期（起租日/到期日），未做租期重叠硬校验；请补全后再改为生效")
	}
	if len(conflicts) > 0 {
		return nil, business("lease_conflict",
			"%s，不能保存；请先终止冲突合同或调整租期", strings.Join(conflicts, "；"))
	}
	return warnings, nil
}
