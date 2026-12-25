package service

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// TerminationInput is the payload of an explicit termination action. It is
// separate from ContractInput so the ledger can end a lease without
// resubmitting the whole contract form.
type TerminationInput struct {
	TerminatedOn string `json:"terminated_on"`
	Reason       string `json:"reason"`
	Note         string `json:"note"`
}

// TerminateContract ends an active contract before its natural lease expiry.
// The row stays in the ledger with status terminated and releases the asset;
// date and reason are mandatory. Expiry itself never calls this (te-l0hh0 D4).
func (s *Service) TerminateContract(ctx context.Context, id string, in TerminationInput) (model.Contract, error) {
	unlock := s.writeLock()
	defer unlock()

	contract, err := s.rd.GetContract(ctx, strings.TrimSpace(id))
	if err != nil {
		if isNotFound(err) {
			return model.Contract{}, business("not_found", "合同不存在")
		}
		return model.Contract{}, err
	}
	switch contract.Status {
	case model.ContractActive:
	case model.ContractTerminated:
		return model.Contract{}, business("conflict", "合同已终止，无需重复操作")
	default:
		return model.Contract{}, business("conflict",
			"只有生效中的合同可以终止（当前状态：%s）", StatusLabel(contract.Status))
	}
	date, ok := normalizeDate(in.TerminatedOn)
	if !ok || date == "" {
		return model.Contract{}, business("invalid_termination", "终止日期不能为空，格式应为 YYYY-MM-DD")
	}
	reason, ok := normalizeTerminationReason(in.Reason)
	if !ok {
		return model.Contract{}, business("invalid_termination", "终止原因请选择 提前退租 / 作废 / 其他")
	}
	if contract.LeaseStart != "" && date < contract.LeaseStart {
		return model.Contract{}, business("invalid_termination", "终止日期不能早于租赁起租日")
	}

	before := contract
	contract.Status = model.ContractTerminated
	contract.TerminatedOn = date
	contract.TerminationReason = reason
	contract.TerminationNote = truncateRunes(strings.TrimSpace(in.Note), 500)
	// 终止结算（S2.6）：自动计价合同按已存快照重新核算截至终止日的应收；
	// 手工合同与历史合同沿用合同金额。终止晚于到期日时 settlementEndInclusive
	// 收敛到到期日，即全额。
	receivable, err := settlementReceivable(&contract, date)
	if err != nil {
		return model.Contract{}, err
	}
	contract.TerminationReceivable = &receivable
	summary := fmt.Sprintf("终止合同 %s「%s」（%s：%s）", contract.ContractNo,
		contract.Title, TerminationReasonLabel(reason), date)
	if contract.TerminationNote != "" {
		summary += "；备注：" + contract.TerminationNote
	}
	if contract.PricingMode == model.PricingModeAssets {
		summary += fmt.Sprintf("；结算应收 %s 元", formatMoneyValue(receivable))
	}
	diff := s.diffContract(ctx, &before, &contract)
	// 合同终止落库、变更记录与退租末期账单在同一事务内提交：若已配置有效计费
	// 规则（rate_cents > 0）且末期账单生成失败，终止整体回滚，不半成功提交。
	// 未配置有效单价的历史合同保持原有终止流程不变（REQ-018 回归基线）。
	_, err = s.txExec(ctx, func(conn *sql.Conn) (any, error) {
		if err := updateContractRowTx(ctx, conn, &contract); err != nil {
			return nil, err
		}
		if err := appendChangeLogTx(ctx, conn, s.newChangeLog(ctx,
			model.ChangeEntityContract, contract.ID, model.ChangeActionUpdate,
			summary, diff)); err != nil {
			return nil, err
		}
		if _, err := s.generateTerminationBillTx(ctx, conn, contract); err != nil {
			return nil, fmt.Errorf("生成退租末期账单失败: %w", err)
		}
		return nil, nil
	})
	if err != nil {
		return model.Contract{}, err
	}
	contract.UpdatedAt = model.Now().UTC()
	stored, err := s.rd.GetContract(ctx, contract.ID)
	if err == nil {
		return stored, nil
	}
	return contract, nil
}

// linkRenewalTermination applies the renewal rule: when an active renewal
// contract is saved, its still-active source is terminated with reason renewal
// and the asset it held is released. The termination date comes from
// renewalTerminationDate; confirm acknowledges an earlier end than the source
// lease end. Idempotent: a source that is already terminated or archived is
// left untouched, so retrying the save converges.
func (s *Service) linkRenewalTermination(ctx context.Context, contract *model.Contract, confirm bool) error {
	if contract == nil || contract.Status != model.ContractActive || contract.SourceContractID == "" {
		return nil
	}
	source, err := s.rd.GetContract(ctx, contract.SourceContractID)
	if err != nil {
		if isNotFound(err) {
			// The provenance link outlives the source row; nothing to end.
			return nil
		}
		return err
	}
	if source.ID == contract.ID || source.Status != model.ContractActive {
		return nil
	}
	date, needsConfirm, err := s.renewalTerminationDate(source, *contract, confirm)
	if err != nil {
		return err
	}
	if needsConfirm {
		// buildContract rejects this before persisting; reaching here means the
		// data changed underneath the save, so fail closed instead of ending the
		// source with an unconfirmed date.
		return business("renewal_termination_confirm",
			"续签合同起租日 %s 早于原合同 %s 的租赁到期日 %s，需要确认后才能终止原合同",
			contract.LeaseStart, source.ContractNo, source.LeaseEnd)
	}

	before := source
	source.Status = model.ContractTerminated
	source.TerminatedOn = date
	source.TerminationReason = model.TerminationReasonRenewal
	source.TerminationNote = fmt.Sprintf("续签联动：新合同 %s 于 %s 起租",
		contract.ContractNo, contract.LeaseStart)
	// 续签联动同样是进入 terminated 的路径，结算口径与专用终止动作一致。
	receivable, err := settlementReceivable(&source, date)
	if err != nil {
		return fmt.Errorf("续签联动终止原合同 %s: %w", source.ContractNo, err)
	}
	source.TerminationReceivable = &receivable
	if err := s.st.PutContract(ctx, &source); err != nil {
		return fmt.Errorf("续签联动终止原合同 %s: %w", source.ContractNo, err)
	}
	s.logChange(ctx, model.ChangeEntityContract, source.ID, model.ChangeActionUpdate,
		fmt.Sprintf("续签联动：新合同 %s 生效，自动终止本合同（终止日期 %s）",
			contract.ContractNo, date),
		s.diffContract(ctx, &before, &source))
	return nil
}

// renewalTerminationDate computes when an active renewal source ends.
//
//   - default: the source lease end;
//   - source without a lease end: the day before the new lease start, else today;
//   - new lease starts strictly before the source lease end: the day before the
//     new start, returned with needsConfirm=true until the caller confirms.
func (s *Service) renewalTerminationDate(source, renewal model.Contract, confirm bool) (date string, needsConfirm bool, err error) {
	if renewal.LeaseStart != "" && source.LeaseEnd != "" && renewal.LeaseStart < source.LeaseEnd {
		suggested, err := shiftDate(renewal.LeaseStart, -1)
		if err != nil {
			return "", false, err
		}
		return suggested, !confirm, nil
	}
	if source.LeaseEnd != "" {
		return source.LeaseEnd, false, nil
	}
	if renewal.LeaseStart != "" {
		day, err := shiftDate(renewal.LeaseStart, -1)
		if err != nil {
			return "", false, err
		}
		return day, false, nil
	}
	return model.BusinessDate(s.now()), false, nil
}

// TerminationSettlement is the settle-up preview for ending a contract on a
// given day (S2.6 / S4 PAY-7). S4's terminate dialog reuses the same
// computation as the terminate action itself, so the preview and the stored
// figure can never disagree; the collection figures come from the same cents
// aggregation as the contract payment summary.
type TerminationSettlement struct {
	ContractID   string `json:"contract_id"`
	ContractNo   string `json:"contract_no"`
	PricingMode  string `json:"pricing_mode"`
	TerminatedOn string `json:"terminated_on"`
	// ContractAmount is the full-term contract amount; Receivable is the
	// re-billed receivable through the termination day (equal to the full
	// amount for manual contracts and terminations after the lease end).
	ContractAmount float64 `json:"contract_amount"`
	Receivable     float64 `json:"receivable"`
	// Received is the net rent collected so far; Outstanding / RefundDue split
	// the difference against Receivable (应补缴 / 应退). DepositReceived is
	// reported separately for reference: the deposit is never merged into the
	// receivable (REQ-004). Settled means nothing is owed either way.
	Received        float64 `json:"received"`
	Outstanding     float64 `json:"outstanding"`
	RefundDue       float64 `json:"refund_due"`
	DepositReceived float64 `json:"deposit_received"`
	Settled         bool    `json:"settled"`
}

// SettlementPreview computes the receivable as of terminatedOn without
// writing anything.
func (s *Service) SettlementPreview(ctx context.Context, id, terminatedOn string) (TerminationSettlement, error) {
	contract, err := s.rd.GetContract(ctx, strings.TrimSpace(id))
	if err != nil {
		if isNotFound(err) {
			return TerminationSettlement{}, business("not_found", "合同不存在")
		}
		return TerminationSettlement{}, err
	}
	date, ok := normalizeDate(terminatedOn)
	if !ok || date == "" {
		return TerminationSettlement{}, business("invalid_termination", "终止日期不能为空，格式应为 YYYY-MM-DD")
	}
	if contract.LeaseStart != "" && date < contract.LeaseStart {
		return TerminationSettlement{}, business("invalid_termination", "终止日期不能早于租赁起租日")
	}
	receivable, err := settlementReceivable(&contract, date)
	if err != nil {
		return TerminationSettlement{}, err
	}
	rentCents, depositCents, err := s.rd.PaymentTotalsForContract(ctx, contract.ID)
	if err != nil {
		return TerminationSettlement{}, fmt.Errorf("统计合同收款: %w", err)
	}
	receivableCents := int64(math.Round(receivable * 100))
	outstanding, refundDue := int64(0), int64(0)
	if receivableCents > rentCents {
		outstanding = receivableCents - rentCents
	}
	if rentCents > receivableCents {
		refundDue = rentCents - receivableCents
	}
	return TerminationSettlement{
		ContractID: contract.ID, ContractNo: contract.ContractNo,
		PricingMode: contract.PricingMode, TerminatedOn: date,
		ContractAmount: contract.Amount, Receivable: receivable,
		Received:        CentsToMoney(rentCents),
		Outstanding:     CentsToMoney(outstanding),
		RefundDue:       CentsToMoney(refundDue),
		DepositReceived: CentsToMoney(depositCents),
		Settled:         outstanding == 0 && refundDue == 0,
	}, nil
}

// settlementReceivable computes the receivable through terminatedOn: an
// assets-priced contract re-bills its signed snapshots to the termination day
// (the full term when the termination is on or after the lease end, per
// requirements 4.5); manual and legacy contracts keep their amount.
func settlementReceivable(contract *model.Contract, terminatedOn string) (float64, error) {
	if contract.PricingMode != model.PricingModeAssets || len(contract.Assets) == 0 ||
		contract.LeaseStart == "" {
		return contract.Amount, nil
	}
	end, err := settlementEndInclusive(contract.LeaseEnd, terminatedOn)
	if err != nil {
		return 0, err
	}
	billings, err := BillAssets(snapshotBillingAssets(contract.Assets), contract.LeaseStart, end)
	if err != nil {
		return 0, err
	}
	total := int64(0)
	for _, billing := range billings {
		total += billing.AmountCents
	}
	return CentsToMoney(total), nil
}

// shiftDate moves a YYYY-MM-DD date by whole days.
func shiftDate(date string, days int) (string, error) {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return "", fmt.Errorf("日期格式应为 YYYY-MM-DD：%s", date)
	}
	return parsed.AddDate(0, 0, days).Format("2006-01-02"), nil
}
