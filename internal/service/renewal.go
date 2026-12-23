package service

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// shiftLeaseYear moves a stored lease date by N years (leap days clamp to the
// month end); empty or malformed dates return "" so the caller falls back to
// the default window.
func shiftLeaseYear(date string, years int) string {
	date = strings.TrimSpace(date)
	if date == "" {
		return ""
	}
	parsed, err := time.Parse(billingDateLayout, date)
	if err != nil {
		return ""
	}
	return addYearsClamped(parsed, years).Format(billingDateLayout)
}

// RenewalSource identifies the contract a renewal draft was built from.
type RenewalSource struct {
	ID         string `json:"id"`
	ContractNo string `json:"contract_no"`
	Title      string `json:"title"`
	Year       int    `json:"year"`
	// Status lets the form run the earlier-termination confirmation only
	// while the source can still be ended by the linkage: the server links
	// only an active source (buildContract).
	Status string `json:"status"`
	// LeaseStart / LeaseEnd let the form ask for the earlier-termination
	// confirmation before submitting; the server still validates it.
	LeaseStart string `json:"lease_start,omitempty"`
	LeaseEnd   string `json:"lease_end,omitempty"`
}

// RenewalDraft is the prefilled new-contract payload for B7 repeat signing.
// Input is an editable ContractInput; Reused lists the carried-over field keys
// so the UI can show what the archive contributed. Nothing is persisted by
// the draft itself: the user reviews and saves a normal draft contract, and
// the new contract must collect its own signatures before PDF generation.
type RenewalDraft struct {
	Source RenewalSource `json:"source"`
	Input  ContractInput `json:"input"`
	Reused []string      `json:"reused"`
}

// RenewalDraft returns a prefilled contract input based on an existing
// contract (B7 layer one and two: counterparty archive reuse plus generating
// a new contract draft from a previous one).
//
// Prefill rules (S2.6 / LIFE-3):
//   - copied: title, party A/B, the whole asset list, template, deposit and
//     every dynamic data value (including the ordinary contract-type field);
//   - dates: lease start/end shift one year from the source (clamped to the
//     real month length); a missing/invalid source date falls back to today /
//     today + 1 year - 1 day; signed_on defaults to today; everything stays
//     editable;
//   - cleared: contract number (auto-allocated on save) and the status (back
//     to draft);
//   - recorded: source_contract_id, so the saved contract keeps provenance.
//
// Signatures, seals and output documents are never copied. The third D3 layer
// (signing directly with a retained signature) is intentionally not offered.
func (s *Service) RenewalDraft(ctx context.Context, contractID string) (RenewalDraft, error) {
	contractID = strings.TrimSpace(contractID)
	if contractID == "" {
		return RenewalDraft{}, business("not_found", "合同不存在")
	}
	source, err := s.rd.GetContract(ctx, contractID)
	if err != nil {
		if isNotFound(err) {
			return RenewalDraft{}, business("not_found", "合同不存在")
		}
		return RenewalDraft{}, err
	}

	today := model.BusinessDate(s.now())
	year, err := strconv.Atoi(today[:4])
	if err != nil {
		return RenewalDraft{}, fmt.Errorf("解析续签年份: %w", err)
	}
	leaseStart := shiftLeaseYear(source.LeaseStart, 1)
	if leaseStart == "" {
		leaseStart = today
	}
	leaseEnd := shiftLeaseYear(source.LeaseEnd, 1)
	if leaseEnd == "" {
		if start, err := time.Parse(billingDateLayout, leaseStart); err == nil {
			leaseEnd = addYearsClamped(start, 1).AddDate(0, 0, -1).Format(billingDateLayout)
		}
	}
	assets := toContractAssetInputs(source.Assets)
	firstAssetID := ""
	if len(assets) > 0 {
		firstAssetID = assets[0].AssetID
	}
	// 自动计价合同的金额由新日期与当前租金重算，不沿用原金额；纯手工
	// 合同（无资产）保留原金额供用户修改。
	amount := source.Amount
	if len(assets) > 0 {
		amount = 0
	}

	input := ContractInput{
		Year:             year,
		Title:            source.Title,
		PartyAID:         source.PartyAID,
		PartyBID:         source.PartyBID,
		PartyB:           s.partyName(ctx, source.PartyBID),
		AssetID:          firstAssetID,
		Assets:           assets,
		Deposit:          source.Deposit,
		Status:           model.ContractDraft,
		SignedOn:         today,
		LeaseStart:       leaseStart,
		LeaseEnd:         leaseEnd,
		Amount:           amount,
		TemplateID:       source.TemplateID,
		SourceContractID: source.ID,
		Data:             copyData(source.Data),
	}

	reused := make([]string, 0, 8+len(input.Data))
	for _, item := range []struct {
		key   string
		value string
	}{
		{model.FieldTitle, input.Title},
		{"party_a_id", input.PartyAID},
		{"party_b_id", input.PartyBID},
		{model.FieldAssetID, input.AssetID},
		{"template_id", input.TemplateID},
	} {
		if strings.TrimSpace(item.value) != "" {
			reused = append(reused, item.key)
		}
	}
	if len(input.Assets) > 0 {
		reused = append(reused, "assets")
	}
	if input.Deposit != 0 {
		reused = append(reused, "deposit")
	}
	if input.Amount != 0 {
		reused = append(reused, model.FieldAmount)
	}
	keys := make([]string, 0, len(input.Data))
	for key := range input.Data {
		// 金额大写覆盖随 data 原样带出（te-7c5v1），但它不是用户字段，
		// 不计入「已带出 N 项信息」的字段清单。
		if _, reserved := moneyWordsFieldKey(key); reserved {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	reused = append(reused, keys...)

	return RenewalDraft{
		Source: RenewalSource{
			ID: source.ID, ContractNo: source.ContractNo,
			Title: source.Title, Year: source.Year,
			Status:     source.Status,
			LeaseStart: source.LeaseStart, LeaseEnd: source.LeaseEnd,
		},
		Input:  input,
		Reused: reused,
	}, nil
}
