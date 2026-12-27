package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// ContractInput is the editable payload for a contract. Core fields are typed
// because they are first-class columns; Data carries dynamic field values by
// field key. Source is only used for audit summaries ("excel" during import).
type ContractInput struct {
	ID         string `json:"id"`
	ContractNo string `json:"contract_no"`
	Year       int    `json:"year"`
	Title      string `json:"title"`
	PartyAID   string `json:"party_a_id"`
	PartyBID   string `json:"party_b_id"`
	PartyB     string `json:"party_b"`
	// AssetID links the contract to one property archive (v0.2 three-party
	// model). Empty is allowed for historical contracts; an update that omits
	// it keeps the existing link.
	AssetID string `json:"asset_id"`
	// Assets is the write-side contract→asset link list (S2): nil keeps the
	// stored links, an empty slice clears them, a non-empty list replaces them
	// in order. Only asset ids are accepted; rents are snapshotted server-side.
	// 未声明 pricing_mode 时，新建非空 assets 自动切换为按资产自动计价。
	Assets []ContractAssetInput `json:"assets"`
	// PricingMode 声明新建合同的计价口径（manual / assets）。仅新建生效：
	// 新建续签省略时继承来源合同口径；其余省略时沿用旧推断（非空 assets →
	// assets）；更新忽略该字段并保持已存口径。
	PricingMode string `json:"pricing_mode,omitempty"`
	// Deposit is the free-form deposit amount (REQ-004); 0 by default. It is
	// not part of the contract amount, receivable or arrears.
	Deposit    float64 `json:"deposit"`
	Status     string  `json:"status"`
	SignedOn   string  `json:"signed_on"`
	LeaseStart string  `json:"lease_start"`
	LeaseEnd   string  `json:"lease_end"`
	// TerminatedOn / TerminationReason / TerminationNote are required (date
	// and reason) while Status is "已终止": 提前退租 / 作废 / 其他, plus 续签
	// written by the renewal linkage. They are cleared when the contract leaves
	// the terminated state.
	TerminatedOn      string  `json:"terminated_on"`
	TerminationReason string  `json:"termination_reason"`
	TerminationNote   string  `json:"termination_note"`
	Amount            float64 `json:"amount"`
	TemplateID        string  `json:"template_id"`
	// SourceContractID records the contract a new contract is renewed from
	// (B7 provenance). It is only honored when creating; updates ignore it.
	SourceContractID string `json:"source_contract_id,omitempty"`
	// RenewalTerminationConfirm acknowledges ending the renewal source earlier
	// than its lease end: the source is then terminated the day before the new
	// lease starts instead of on the source lease end date.
	RenewalTerminationConfirm bool           `json:"renewal_termination_confirm,omitempty"`
	Data                      map[string]any `json:"data"`
	Source                    string         `json:"-"`
	CreateParty               *bool          `json:"create_party,omitempty"`
}

// SaveContract creates or updates a contract. Contract numbers are allocated
// inside a write lock and are immutable after creation.
func (s *Service) SaveContract(ctx context.Context, in ContractInput) (model.Contract, []string, error) {
	unlock := s.writeLock()
	defer unlock()

	var existing *model.Contract
	if id := strings.TrimSpace(in.ID); id != "" {
		c, err := s.rd.GetContract(ctx, id)
		if err != nil {
			if isNotFound(err) {
				return model.Contract{}, nil, business("not_found", "合同不存在")
			}
			return model.Contract{}, nil, err
		}
		existing = &c
	}

	var contract model.Contract
	var sourceNo string
	var warnings []string
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		contract, sourceNo, warnings, err = s.buildContract(ctx, in, existing, false)
		if err != nil {
			return model.Contract{}, nil, err
		}
		if existing != nil && len(s.diffContract(ctx, existing, &contract)) == 0 &&
			dataFingerprint(existing.Data) == dataFingerprint(contract.Data) {
			// 无字段差异（含金额大写等保留键）：跳过写入与变更记录，updated_at 不再作为变更指示器。
			slog.Debug("contract save skipped: no changes", "contract_id", existing.ID)
			return contract, warnings, nil
		}
		err = s.st.PutContract(ctx, &contract)
		if err == nil {
			if existing == nil {
				// The number is now stored, so lift the sequence high water mark
				// before any later step can fail: deleting this contract must
				// never recycle its number.
				s.raiseContractNoHighWater(ctx, contract.ContractNo)
			}
			break
		}
		if errors.Is(err, store.ErrDuplicateContractNo) && existing == nil && strings.TrimSpace(in.ContractNo) == "" {
			continue
		}
		return model.Contract{}, nil, err
	}
	if err != nil {
		return model.Contract{}, nil, err
	}
	// Renewal linkage (te-x54oj): an active renewal contract terminates its
	// source contract. buildContract already rejected the save when the earlier
	// start date needs confirmation, so this call never prompts; it is
	// idempotent, so retrying a save after a partial failure converges.
	if err := s.linkRenewalTermination(ctx, &contract, in.RenewalTerminationConfirm); err != nil {
		return model.Contract{}, nil, err
	}

	action := model.ChangeActionCreate
	prefix := ""
	if in.Source == "excel" {
		prefix = "Excel 导入："
	}
	summary := fmt.Sprintf("%s新建合同 %s「%s」", prefix, contract.ContractNo, contract.Title)
	var changes []model.FieldChange
	if existing != nil {
		action = model.ChangeActionUpdate
		summary = fmt.Sprintf("%s修改合同 %s「%s」", prefix, contract.ContractNo, contract.Title)
		changes = s.diffContract(ctx, existing, &contract)
	} else {
		changes = s.contractChanges(ctx, &contract)
		if sourceNo != "" {
			// B7: the audit entry names the source contract number so the
			// reuse (who, when, from which contract) stays traceable. The
			// number comes from buildContract's validation read, so this path
			// cannot silently fall back to a plain create summary.
			summary = fmt.Sprintf("续签（来源 %s）：新建合同 %s「%s」",
				sourceNo, contract.ContractNo, contract.Title)
		}
	}
	s.logChange(ctx, model.ChangeEntityContract, contract.ID, action, summary, changes)
	return contract, warnings, nil
}

// buildContract validates and materializes a contract. dryRun skips contract
// number allocation and party creation so Excel previews have no side effects.
// sourceNo is the contract number of the verified renewal source (empty for
// plain creates and updates) so callers can build the audit summary from the
// same read instead of fetching the source row twice.
func (s *Service) buildContract(ctx context.Context, in ContractInput, existing *model.Contract, dryRun bool) (model.Contract, string, []string, error) {
	fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityContract, false)
	if err != nil {
		return model.Contract{}, "", nil, err
	}
	validation := &ValidationErrors{}
	warnings := []string{}
	contract := model.Contract{}
	if existing != nil {
		contract = *existing
		contract.Data = copyData(existing.Data)
	} else {
		contract.Data = map[string]any{}
	}

	// B7: a renewal source must exist when creating. The link is create-only
	// and never copies signatures, seals or documents from the source; a new
	// contract must collect its own signatures before generation.
	sourceNo := ""
	var renewalSource *model.Contract
	if existing == nil {
		if sourceID := strings.TrimSpace(in.SourceContractID); sourceID != "" {
			source, err := s.rd.GetContract(ctx, sourceID)
			if err != nil {
				if isNotFound(err) {
					return model.Contract{}, "", nil, business("not_found", "续签来源合同不存在")
				}
				return model.Contract{}, "", nil, err
			}
			contract.SourceContractID = sourceID
			sourceNo = source.ContractNo
			renewalSource = &source
		}
	} else if existing.SourceContractID != "" {
		// Updates keep the create-only link; the row is read once here so the
		// renewal confirmation and overlap check can reason about it.
		source, err := s.rd.GetContract(ctx, existing.SourceContractID)
		if err == nil {
			renewalSource = &source
		} else if !isNotFound(err) {
			return model.Contract{}, "", nil, err
		}
	}
	// 新建续签未显式声明口径时继承来源合同口径（来源空值归一为 manual），
	// 避免手工金额合同续签时被「非空 assets → assets」的旧推断静默切换。
	if existing == nil && renewalSource != nil && strings.TrimSpace(in.PricingMode) == "" {
		mode := renewalSource.PricingMode
		if mode == "" {
			mode = model.PricingModeManual
		}
		in.PricingMode = mode
	}

	// Year first: auto numbers are scoped to a year.
	year := in.Year
	if year == 0 && existing != nil {
		year = existing.Year
	}
	if year == 0 {
		if signed, ok := normalizeDate(in.SignedOn); ok && signed != "" {
			if n, err := strconv.Atoi(signed[:4]); err == nil {
				year = n
			}
		}
	}
	if year == 0 {
		year = s.now().Year()
	}
	if year < 1900 || year > 2200 {
		validation.add(model.FieldYear, "年度", "应在 1900～2200 之间")
	}
	contract.Year = year

	requestedNo := strings.TrimSpace(in.ContractNo)
	switch {
	case existing != nil:
		if requestedNo != "" && requestedNo != existing.ContractNo {
			return model.Contract{}, "", nil, business("immutable",
				"合同编号创建后不可修改（当前编号 %s）", existing.ContractNo)
		}
		contract.ContractNo = existing.ContractNo
	case requestedNo != "":
		if err := validateContractNo(requestedNo); err != nil {
			validation.addErr(model.FieldContractNo, "合同编号", err)
		} else if other, err := s.rd.GetContractByNo(ctx, requestedNo); err == nil {
			return model.Contract{}, "", nil, business("conflict",
				"合同编号「%s」已存在（合同 %s）", requestedNo, other.Title)
		} else if !isNotFound(err) {
			return model.Contract{}, "", nil, err
		}
		contract.ContractNo = requestedNo
	case dryRun:
		contract.ContractNo = ""
	default:
		no, err := s.nextContractNo(ctx, year)
		if err != nil {
			return model.Contract{}, "", nil, err
		}
		contract.ContractNo = no
	}

	contract.Title = truncateRunes(strings.TrimSpace(in.Title), 200)
	if contract.Title == "" {
		validation.add(model.FieldTitle, "合同名称", "不能为空")
	}

	if strings.TrimSpace(in.Status) == "" && existing != nil {
		// Keep the existing status when a partial caller omits it.
	} else if status, ok := normalizeStatus(in.Status); ok {
		contract.Status = status
	} else {
		validation.add(model.FieldStatus, "状态", "只能是 草稿 / 生效 / 已终止 / 归档")
	}
	if contract.Status == "" {
		contract.Status = model.ContractDraft
	}
	// 生命周期只能前进（LIFE-5）：非草稿不能改回草稿，已终止/归档不能复效。
	if existing != nil && contractStatusRank[contract.Status] < contractStatusRank[existing.Status] {
		return model.Contract{}, "", nil, business("invalid_status",
			"合同状态不能回退/复效；需要重来请终止后重新签订")
	}
	// 进入已终止只能走专用终止动作（TerminateContract）：编辑保存、新建与 Excel
	// 导入把状态设为已终止一律拒绝，避免绕过结算预览与退租末期账单的原子生成
	// （docs/billing.md:101）。已终止合同的再次保存/归档不受影响。
	if contract.Status == model.ContractTerminated &&
		(existing == nil || existing.Status != model.ContractTerminated) {
		return model.Contract{}, "", nil, business("invalid_status", "%s", terminatedTransitionMessage(existing))
	}

	for _, item := range []struct {
		field string
		label string
		raw   string
		dst   *string
	}{
		{model.FieldSignedOn, "签订日期", in.SignedOn, &contract.SignedOn},
		{model.FieldLeaseStart, "租赁起租日", in.LeaseStart, &contract.LeaseStart},
		{model.FieldLeaseEnd, "租赁到期日", in.LeaseEnd, &contract.LeaseEnd},
	} {
		value, ok := normalizeDate(item.raw)
		if !ok {
			validation.add(item.field, item.label, "日期格式应为 YYYY-MM-DD")
			continue
		}
		*item.dst = value
	}
	if contract.LeaseStart != "" && contract.LeaseEnd != "" &&
		contract.LeaseEnd < contract.LeaseStart {
		validation.add(model.FieldLeaseEnd, "租赁到期日", "不能早于租赁起租日")
	}

	// Termination is explicit and complete: the date and reason are mandatory
	// while the status is terminated, and cleared for every other status.
	if contract.Status == model.ContractTerminated {
		rawTerminatedOn := strings.TrimSpace(in.TerminatedOn)
		if rawTerminatedOn == "" && existing != nil {
			rawTerminatedOn = existing.TerminatedOn
		}
		terminatedOn, ok := normalizeDate(rawTerminatedOn)
		if !ok {
			validation.add("terminated_on", "终止日期", "日期格式应为 YYYY-MM-DD")
		} else if terminatedOn == "" {
			validation.add("terminated_on", "终止日期", "状态为已终止时不能为空")
		} else if contract.LeaseStart != "" && terminatedOn < contract.LeaseStart {
			validation.add("terminated_on", "终止日期", "不能早于租赁起租日")
		}
		contract.TerminatedOn = terminatedOn

		rawReason := strings.TrimSpace(in.TerminationReason)
		if rawReason == "" && existing != nil {
			rawReason = existing.TerminationReason
		}
		reason, ok := normalizeTerminationReason(rawReason)
		if !ok {
			validation.add("termination_reason", "终止原因", "请选择 提前退租 / 作废 / 其他")
		} else {
			contract.TerminationReason = reason
		}
		// The form always submits the note, so an empty value is an explicit
		// clear; only create/partial callers omit it (zero value).
		contract.TerminationNote = truncateRunes(strings.TrimSpace(in.TerminationNote), 500)
	} else {
		contract.TerminatedOn = ""
		contract.TerminationReason = ""
		contract.TerminationNote = ""
	}

	if math.IsNaN(in.Amount) || math.IsInf(in.Amount, 0) || in.Amount < 0 {
		validation.add(model.FieldAmount, "金额", "必须是非负数字")
	} else {
		contract.Amount = math.Round(in.Amount*100) / 100
	}
	// 押金（REQ-004）：单一自由填写金额，非负、2 位小数；不进入合同金额与应收。
	if math.IsNaN(in.Deposit) || math.IsInf(in.Deposit, 0) || in.Deposit < 0 {
		validation.add("deposit", "押金", "必须是非负数字")
	}

	if id := strings.TrimSpace(in.PartyAID); id != "" {
		if _, err := s.rd.GetParty(ctx, id); err != nil {
			if isNotFound(err) {
				validation.add("party_a_id", "甲方", "档案不存在")
			} else {
				return model.Contract{}, "", nil, err
			}
		} else {
			contract.PartyAID = id
		}
	}
	// 资产关联与计价模式（S2.4）：先解析关联目标与存在性（字段校验的一部分），
	// 快照与金额在占用校验之后统一物化（校验顺序：字段 → 续签来源 → 占用 → 计价）。
	pricing, err := s.resolveContractAssetLinks(ctx, in, existing, validation)
	if err != nil {
		return model.Contract{}, "", nil, err
	}
	if id := strings.TrimSpace(in.TemplateID); id != "" {
		if _, err := s.rd.GetTemplate(ctx, id); err != nil {
			if isNotFound(err) {
				validation.add("template_id", "模板", "不存在")
			} else {
				return model.Contract{}, "", nil, err
			}
		} else {
			contract.TemplateID = id
		}
	}

	switch {
	case strings.TrimSpace(in.PartyBID) != "":
		party, err := s.rd.GetParty(ctx, strings.TrimSpace(in.PartyBID))
		if err != nil {
			if isNotFound(err) {
				validation.add(model.FieldPartyB, "相对方", "档案不存在")
			} else {
				return model.Contract{}, "", nil, err
			}
		} else {
			contract.PartyBID = party.ID
		}
	case strings.TrimSpace(in.PartyB) != "":
		name := strings.TrimSpace(in.PartyB)
		matches, err := s.rd.FindPartiesByName(ctx, name)
		if err != nil {
			return model.Contract{}, "", nil, err
		}
		switch len(matches) {
		case 1:
			contract.PartyBID = matches[0].ID
		case 0:
			if in.CreateParty == nil || *in.CreateParty {
				if dryRun {
					warnings = append(warnings, fmt.Sprintf("将新建档案「%s」", name))
				} else {
					party, err := s.createParty(ctx, name)
					if err != nil {
						return model.Contract{}, "", nil, err
					}
					contract.PartyBID = party.ID
					warnings = append(warnings, fmt.Sprintf("已新建档案「%s」，可在档案页补充信息", name))
				}
			} else {
				validation.add(model.FieldPartyB, "相对方", fmt.Sprintf("档案中不存在「%s」", name))
			}
		default:
			return model.Contract{}, "", nil, business("ambiguous_party",
				"存在 %d 个同名相对方「%s」，请从档案中选择具体记录", len(matches), name)
		}
	case existing != nil && existing.PartyBID != "":
		contract.PartyBID = existing.PartyBID
	default:
		validation.add(model.FieldPartyB, "相对方", "不能为空")
	}

	// 金额大写覆盖（te-7c5v1）先于动态字段处理：保留键不是字段定义，空值表示
	// 清除覆盖、恢复自动大写；其余输入键照旧由 applyDynamicFieldInput 校验。
	applyDynamicFieldInput(fields, contract.Data, applyMoneyWordsInput(fields, contract.Data, in.Data, validation), existing == nil, validation)
	if contract.ContractNo == "" && !dryRun {
		validation.add(model.FieldContractNo, "合同编号", "不能为空")
	}
	if err := validation.errOrNil(); err != nil {
		return contract, sourceNo, warnings, err
	}

	if contract.PartyBID != "" && contract.Year > 0 && contract.Title != "" {
		exclude := ""
		if existing != nil {
			exclude = existing.ID
		}
		similar, err := s.rd.FindSimilarContracts(ctx, contract.PartyBID, contract.Year, contract.Title, exclude)
		if err != nil {
			return model.Contract{}, "", nil, err
		}
		for _, other := range similar {
			warnings = append(warnings, fmt.Sprintf(
				"已存在相同年度、相对方和名称的合同（编号 %s），请确认不是重复录入", other.ContractNo))
		}
	}
	// Renewal linkage (te-x54oj): an effective renewal contract ends its
	// still-active source. The termination date defaults to the source lease
	// end. When the new lease starts before that date the user must confirm
	// the earlier end; the confirmed date is the day before the new start.
	linkRenewal := false
	if contract.Status == model.ContractActive && contract.SourceContractID != "" &&
		renewalSource != nil && renewalSource.ID != contract.ID &&
		renewalSource.Status == model.ContractActive {
		date, needsConfirm, err := s.renewalTerminationDate(*renewalSource, contract, in.RenewalTerminationConfirm)
		if err != nil {
			return model.Contract{}, "", nil, err
		}
		if needsConfirm {
			return model.Contract{}, "", nil, business("renewal_termination_confirm",
				"续签合同起租日 %s 早于原合同 %s 的租赁到期日 %s。确认后原合同将于 %s 终止（新租期起租日前一天），请确认后重新保存",
				contract.LeaseStart, renewalSource.ContractNo, renewalSource.LeaseEnd, date)
		}
		linkRenewal = true
	}

	// 资产占用（S2.5）：逐资产校验租期重叠。生效合同硬拦、草稿只提示；
	// 缺少完整租期的历史合同不参与；续签来源排除（本次保存会联动终止它）。
	occupancyWarnings, err := s.validateAssetOccupancy(ctx, &contract, existing, renewalSource, linkRenewal, pricing)
	if err != nil {
		return model.Contract{}, "", nil, err
	}
	warnings = append(warnings, occupancyWarnings...)

	// 计价与快照（S2.4）：草稿按资产档案当前租金重新取快照并计算金额；已签约
	// 沿用已存签约快照。金额由服务端计算，客户端提交的金额被忽略（PRICE-1）。
	if err := materializeContractPricing(&contract, in, existing, pricing, &warnings); err != nil {
		return model.Contract{}, "", nil, err
	}

	// 内容锁（LIFE-5）：合同签订后内容全部锁定，只有模板可以更换；状态只能
	// 按生命周期前进，终止日期/原因/备注属于生命周期记录，不参与内容比对。
	if existing != nil && existing.Status != model.ContractDraft {
		if changes := contractContentDiff(existing, &contract); len(changes) > 0 {
			return model.Contract{}, "", nil, business("immutable_content", immutableContentMessage)
		}
	}
	return contract, sourceNo, warnings, nil
}

// terminatedTransitionMessage 是进入已终止被拒时的中文原因：新建、草稿与其余
// 状态分别提示，均指向专用「终止合同」动作。
func terminatedTransitionMessage(existing *model.Contract) string {
	switch {
	case existing == nil:
		return "新建合同不能直接设为已终止；请先保存为草稿或生效，待合同生效后使用「终止合同」动作"
	case existing.Status == model.ContractDraft:
		return "草稿合同不能直接设为已终止；请先转为生效，再使用「终止合同」动作"
	default:
		return "合同不能通过编辑保存改为已终止，请使用「终止合同」动作（终止日期、原因与结算将在终止对话框中确认）"
	}
}

// leasePeriodsOverlap reports whether two lease periods intersect. Contracts
// without a complete lease period (historical rows) never count.
func leasePeriodsOverlap(a, b model.Contract) bool {
	if a.LeaseStart == "" || a.LeaseEnd == "" || b.LeaseStart == "" || b.LeaseEnd == "" {
		return false
	}
	return a.LeaseStart <= b.LeaseEnd && b.LeaseStart <= a.LeaseEnd
}

func (s *Service) assetName(ctx context.Context, id string) string {
	if strings.TrimSpace(id) == "" {
		return ""
	}
	asset, err := s.rd.GetAsset(ctx, id)
	if err != nil {
		return ""
	}
	return asset.Name
}

// createParty creates a stub archive record for a counterparty typed during
// contract entry. Required party fields are intentionally not enforced here:
// the archive can be completed later without blocking the contract.
func (s *Service) createParty(ctx context.Context, name string) (model.Party, error) {
	party := model.Party{
		Name: truncateRunes(strings.TrimSpace(name), 120),
		Kind: model.PartyPerson,
		Data: map[string]any{},
	}
	if fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityParty, false); err == nil {
		for _, field := range fields {
			if field.BuiltIn || field.DefaultValue == "" {
				continue
			}
			if value, err := coerceFieldValue(field, field.DefaultValue); err == nil && value != nil {
				party.Data[field.Key] = value
			}
		}
	}
	if err := s.st.PutParty(ctx, &party); err != nil {
		return model.Party{}, err
	}
	s.logChange(ctx, model.ChangeEntityParty, party.ID, model.ChangeActionCreate,
		fmt.Sprintf("新建档案「%s」（合同录入时自动建立）", party.Name),
		[]model.FieldChange{{Field: model.FieldPartyName, Label: "名称", Old: "", New: party.Name}})
	return party, nil
}

// contractNoSeqKeyPrefix prefixes the app_meta keys that hold the per-year
// contract number high water mark (for example contract_no_seq:HT-2026-).
// The mark only moves up, so deleting the highest-numbered contract can never
// let its number be issued again.
const contractNoSeqKeyPrefix = "contract_no_seq:"

// autoContractNoPattern matches the auto-assigned HT-YYYY-NNNN shape
// case-insensitively, so a manually typed lowercase number raises the same
// sequence and the next auto number never differs only by case.
var autoContractNoPattern = regexp.MustCompile(`(?i)^HT-(\d{4})-(\d+)$`)

// nextContractNo allocates HT-YYYY-NNNN from
// max(high water mark, highest stored suffix) + 1, skipping numbers already in
// use. The high water mark is what keeps deleted numbers from being recycled.
func (s *Service) nextContractNo(ctx context.Context, year int) (string, error) {
	prefix := fmt.Sprintf("HT-%d-", year)
	maxSuffix, err := s.rd.MaxContractNumberSuffix(ctx, prefix)
	if err != nil {
		return "", err
	}
	highWater, err := s.readContractNoSeq(ctx, contractNoSeqKeyPrefix+prefix)
	if err != nil {
		return "", err
	}
	if highWater > maxSuffix {
		maxSuffix = highWater
	}
	for i := maxSuffix + 1; i < maxSuffix+10000; i++ {
		candidate := fmt.Sprintf("%s%04d", prefix, i)
		_, err := s.rd.GetContractByNo(ctx, candidate)
		if errors.Is(err, store.ErrNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("无法分配合同编号：%s 段已用尽", prefix)
}

// readContractNoSeq reads one stored sequence mark; an absent value reads as
// zero (normal first allocation) and a malformed value also reads as zero so a
// bad row degrades to the max-suffix scan, but the bad value is logged.
func (s *Service) readContractNoSeq(ctx context.Context, key string) (int, error) {
	raw, err := s.rd.GetMeta(ctx, key)
	if err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		slog.Warn("合同编号高水位值无法解析", "key", key, "value", raw)
		return 0, nil
	}
	return n, nil
}

// raiseContractNoHighWater lifts the sequence mark to the suffix of a contract
// number that was just created. Manual numbers in the HT-YYYY-NNNN shape
// participate case-insensitively. A failed read/write is only logged: the save
// already succeeded, and a stale mark still cannot issue a duplicate because
// the max-suffix scan is the backstop.
func (s *Service) raiseContractNoHighWater(ctx context.Context, contractNo string) {
	match := autoContractNoPattern.FindStringSubmatch(strings.TrimSpace(contractNo))
	if match == nil {
		return
	}
	suffix, err := strconv.Atoi(match[2])
	if err != nil {
		return
	}
	key := contractNoSeqKeyPrefix + "HT-" + match[1] + "-"
	current, err := s.readContractNoSeq(ctx, key)
	if err != nil {
		slog.Warn("读取合同编号高水位失败", "key", key, "error", err)
		return
	}
	if current >= suffix {
		return
	}
	if err := s.st.SetMeta(ctx, key, strconv.Itoa(suffix)); err != nil {
		slog.Warn("写入合同编号高水位失败", "key", key, "error", err)
	}
}

func validateContractNo(s string) error {
	if s == "" {
		return fmt.Errorf("不能为空")
	}
	if len([]rune(s)) > 64 {
		return fmt.Errorf("不能超过 64 个字符")
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return fmt.Errorf("不能包含控制字符")
		}
	}
	return nil
}

// DeleteContract removes a contract record and records the deletion.
func (s *Service) DeleteContract(ctx context.Context, id string) error {
	return s.deleteContract(ctx, id, "")
}

// deleteContract removes a contract record and records the deletion. source
// "excel" marks import-driven deletes in the audit summary. A contract with
// any payment/refund record cannot be deleted (PAY-9: receipts are financial
// records; terminate or archive instead); the payments table's ON DELETE
// RESTRICT is the database-level backstop.
func (s *Service) deleteContract(ctx context.Context, id, source string) error {
	unlock := s.writeLock()
	defer unlock()

	contract, err := s.rd.GetContract(ctx, strings.TrimSpace(id))
	if err != nil {
		if isNotFound(err) {
			return business("not_found", "合同不存在")
		}
		return err
	}
	payments, err := s.rd.CountPaymentsByContract(ctx, contract.ID)
	if err != nil {
		return fmt.Errorf("检查合同收款记录: %w", err)
	}
	if payments > 0 {
		return business("in_use",
			"该合同有 %d 笔收款/退款记录，不能删除；请终止或归档", payments)
	}
	if err := s.st.DeleteContract(ctx, contract.ID); err != nil {
		if isNotFound(err) {
			return business("not_found", "合同不存在")
		}
		return err
	}
	prefix := ""
	if source == "excel" {
		prefix = "Excel 导入："
	}
	s.logChange(ctx, model.ChangeEntityContract, contract.ID, model.ChangeActionDelete,
		fmt.Sprintf("%s删除合同 %s「%s」", prefix, contract.ContractNo, contract.Title), nil)
	return nil
}

// ListContracts is the read surface used by the app API and exports. The app
// list additionally carries read-only asset display fields (issue #158).
func (s *Service) ListContracts(ctx context.Context, f model.ListFilter) (model.List[model.Contract], error) {
	list, err := s.rd.ListContracts(ctx, f)
	if err != nil {
		return list, err
	}
	if err := s.attachContractAssetDisplay(ctx, list.Items); err != nil {
		return model.List[model.Contract]{}, err
	}
	return list, nil
}

// ContractYears returns per-year counts for the year switcher.
func (s *Service) ContractYears(ctx context.Context) ([]model.YearCount, error) {
	return s.rd.ContractYears(ctx)
}

// ListParties is the read surface used by the app API and exports.
func (s *Service) ListParties(ctx context.Context, f model.ListFilter) (model.List[model.Party], error) {
	return s.rd.ListParties(ctx, f)
}

func (s *Service) diffContract(ctx context.Context, before, after *model.Contract) []model.FieldChange {
	oldName := s.partyName(ctx, before.PartyBID)
	newName := s.partyName(ctx, after.PartyBID)
	labels := s.fieldLabels(ctx, model.FieldEntityContract)
	labels[model.FieldAssetID] = "房产"
	labels["assets"] = "租赁资产"
	labels["deposit"] = "押金"
	labels["terminated_on"] = "终止日期"
	labels["termination_reason"] = "终止原因"
	labels["termination_note"] = "终止备注"
	return diffValueMaps(
		s.contractValues(ctx, before, oldName),
		s.contractValues(ctx, after, newName),
		labels,
	)
}

func (s *Service) contractChanges(ctx context.Context, contract *model.Contract) []model.FieldChange {
	values := s.contractValues(ctx, contract, s.partyName(ctx, contract.PartyBID))
	fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityContract, true)
	if err != nil {
		return nil
	}
	changes := []model.FieldChange{}
	for _, field := range fields {
		value := values[field.Key]
		if value == "" {
			continue
		}
		changes = append(changes, model.FieldChange{Field: field.Key, Label: field.Label, Old: "", New: value})
	}
	for _, item := range []struct {
		key   string
		label string
	}{
		{model.FieldAssetID, "房产"},
		{"assets", "租赁资产"},
		{"deposit", "押金"},
	} {
		if value := values[item.key]; value != "" {
			changes = append(changes, model.FieldChange{
				Field: item.key, Label: item.label, Old: "", New: value,
			})
		}
	}
	return changes
}

func (s *Service) contractValues(ctx context.Context, contract *model.Contract, partyBName string) map[string]string {
	values := map[string]string{
		model.FieldContractNo: contract.ContractNo,
		model.FieldYear:       strconv.Itoa(contract.Year),
		model.FieldTitle:      contract.Title,
		model.FieldPartyB:     partyBName,
		model.FieldAssetID:    s.assetName(ctx, contract.AssetID),
		"assets":              s.contractAssetSummary(ctx, contract.Assets),
		"deposit":             displayValue(contract.Deposit),
		model.FieldAmount:     displayValue(contract.Amount),
		model.FieldSignedOn:   contract.SignedOn,
		model.FieldLeaseStart: contract.LeaseStart,
		model.FieldLeaseEnd:   contract.LeaseEnd,
		model.FieldStatus:     StatusLabel(contract.Status),
		// Lifecycle metadata is diffed like any other column so the change log
		// records terminations and renewal linkage field by field.
		"terminated_on":      contract.TerminatedOn,
		"termination_reason": TerminationReasonLabel(contract.TerminationReason),
		"termination_note":   contract.TerminationNote,
	}
	fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityContract, true)
	if err != nil {
		return values
	}
	for _, field := range fields {
		if field.BuiltIn {
			continue
		}
		values[field.Key] = displayValue(contract.Data[field.Key])
	}
	return values
}

func (s *Service) partyName(ctx context.Context, id string) string {
	if id == "" {
		return ""
	}
	party, err := s.rd.GetParty(ctx, id)
	if err != nil {
		return ""
	}
	return party.Name
}

// immutableContentMessage is the user-facing content-lock rejection (LIFE-5).
const immutableContentMessage = "合同已签订，内容不可修改；只有模板可以更换，改内容请终止后重新签订"

// contractStatusRank orders the lifecycle; a lower rank than the stored row
// means a rollback/resurrection attempt.
var contractStatusRank = map[string]int{
	model.ContractDraft:      0,
	model.ContractActive:     1,
	model.ContractTerminated: 2,
	model.ContractArchived:   3,
}

// contractContentDiff compares the locked content of two contract versions.
// TemplateID, status, termination fields, provenance and timestamps are
// lifecycle metadata and are deliberately excluded (LIFE-5): the template may
// be swapped for a differently formatted PDF, and the termination record is
// written by the terminate action.
func contractContentDiff(before, after *model.Contract) []model.FieldChange {
	changes := []model.FieldChange{}
	add := func(field, label, oldValue, newValue string) {
		if oldValue != newValue {
			changes = append(changes, model.FieldChange{
				Field: field, Label: label, Old: oldValue, New: newValue,
			})
		}
	}
	add(model.FieldContractNo, "合同编号", before.ContractNo, after.ContractNo)
	add(model.FieldYear, "年度", strconv.Itoa(before.Year), strconv.Itoa(after.Year))
	add(model.FieldTitle, "合同名称", before.Title, after.Title)
	add("party_a_id", "甲方", before.PartyAID, after.PartyAID)
	add(model.FieldPartyB, "相对方", before.PartyBID, after.PartyBID)
	add(model.FieldSignedOn, "签订日期", before.SignedOn, after.SignedOn)
	add(model.FieldLeaseStart, "租赁起租日", before.LeaseStart, after.LeaseStart)
	add(model.FieldLeaseEnd, "租赁到期日", before.LeaseEnd, after.LeaseEnd)
	add(model.FieldAmount, "金额", displayValue(before.Amount), displayValue(after.Amount))
	add("deposit", "押金", displayValue(before.Deposit), displayValue(after.Deposit))
	add("pricing_mode", "计价方式", before.PricingMode, after.PricingMode)
	add("assets", "租赁资产", contractAssetsFingerprint(before.Assets), contractAssetsFingerprint(after.Assets))
	add("data", "动态字段", dataFingerprint(before.Data), dataFingerprint(after.Data))
	return changes
}

// contractAssetsFingerprint serializes the ordered snapshot list canonically
// (ids, scheme, rents and the signed per-asset receivable).
func contractAssetsFingerprint(links []model.ContractAsset) string {
	if len(links) == 0 {
		return ""
	}
	var b strings.Builder
	for _, link := range links {
		fmt.Fprintf(&b, "%s|%s|%.2f|%.2f|%.2f|%.2f;",
			link.AssetID, link.RentScheme, link.MonthlyRent, link.DailyRent, link.AnnualRent, link.Amount)
	}
	return b.String()
}

// dataFingerprint canonicalizes the dynamic data object for equality
// comparison; encoding/json sorts map keys, so equal objects hash equal.
func dataFingerprint(data map[string]any) string {
	if len(data) == 0 {
		return ""
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Sprintf("%v", data)
	}
	return string(raw)
}
