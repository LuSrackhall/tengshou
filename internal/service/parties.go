package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// PartyDocumentInput is one typed identity document in a party save payload.
type PartyDocumentInput struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Number  string `json:"number"`
	Primary bool   `json:"primary"`
}

// PartyInput is the editable payload for a counterparty record. Kernel fields
// are typed; Data carries the entity's dynamic field values by field key.
type PartyInput struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	IDNumber string `json:"id_number"`
	// Documents is the typed document list. When the caller omits it (nil),
	// the legacy IDNumber single-value path applies: a non-empty IDNumber
	// becomes one primary document of the kind's default type.
	Documents []PartyDocumentInput `json:"documents"`
	// RepPartyID points at the person archive serving as the organization's
	// legal representative. Empty clears the link.
	RepPartyID string `json:"rep_party_id"`
	// IsSelf marks our own side (landlord / 我方主体). The archive surface sends
	// the checkbox value; bulk paths leave it false so counterparties stay false.
	IsSelf bool           `json:"is_self"`
	Data   map[string]any `json:"data"`
	// RequireIDNumber enforces the v0.2 rule "new archives must have an ID
	// number". The archive HTTP surface sets it when creating; bulk paths
	// (Excel import, contracts auto-creating a placeholder archive) leave it
	// off so old workflows keep working and the ID can be backfilled later.
	RequireIDNumber bool `json:"-"`
	// Source overrides the audit summary for special creation channels such as
	// the LAN self-enrollment page.
	Source string `json:"-"`
}

// SaveParty creates or updates a counterparty. It returns non-blocking
// warnings such as a duplicated archive name.
func (s *Service) SaveParty(ctx context.Context, in PartyInput) (model.Party, []string, error) {
	var existing *model.Party
	if id := strings.TrimSpace(in.ID); id != "" {
		p, err := s.rd.GetParty(ctx, id)
		if err != nil {
			if isNotFound(err) {
				return model.Party{}, nil, business("not_found", "相对方不存在")
			}
			return model.Party{}, nil, err
		}
		existing = &p
	}
	party, warnings, err := s.buildParty(ctx, in, existing)
	if err != nil {
		return model.Party{}, nil, err
	}
	if err := s.st.PutParty(ctx, &party); err != nil {
		return model.Party{}, nil, err
	}
	action := model.ChangeActionCreate
	summary := fmt.Sprintf("新建档案「%s」", party.Name)
	if existing == nil && in.Source == "self_enroll" {
		summary = fmt.Sprintf("租户自助建档「%s」（证件号 %s）", party.Name, MaskIDNumber(party.IDNumber))
	}
	var changes []model.FieldChange
	if existing != nil {
		action = model.ChangeActionUpdate
		summary = fmt.Sprintf("修改档案「%s」", party.Name)
		changes = s.diffParty(ctx, existing, &party)
	} else {
		changes = s.partyChanges(ctx, &party)
	}
	s.logChange(ctx, model.ChangeEntityParty, party.ID, action, summary, changes)
	return party, warnings, nil
}

func (s *Service) buildParty(ctx context.Context, in PartyInput, existing *model.Party) (model.Party, []string, error) {
	fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityParty, false)
	if err != nil {
		return model.Party{}, nil, err
	}
	validation := &ValidationErrors{}
	party := model.Party{}
	if existing != nil {
		party = *existing
		party.Data = copyData(existing.Data)
	} else {
		party.Kind = model.PartyPerson
		party.Data = map[string]any{}
	}
	party.Name = strings.TrimSpace(in.Name)
	if party.Name == "" {
		validation.add(model.FieldPartyName, "名称", "不能为空")
	} else {
		party.Name = truncateRunes(party.Name, 120)
	}
	if kind, ok := normalizeKind(in.Kind); ok {
		party.Kind = kind
	} else {
		validation.add(model.FieldPartyKind, "类型", "只能是 个人 / 单位")
	}
	documents := buildPartyDocumentInputs(in, party.Kind, existing, validation)
	repID, err := s.validatePartyRepresentative(ctx, in.RepPartyID, existing, validation)
	if err != nil {
		return model.Party{}, nil, err
	}
	party.IsSelf = in.IsSelf
	party.RepPartyID = repID

	applyDynamicFieldInput(fields, party.Data, in.Data, existing == nil, validation)
	if err := validation.errOrNil(); err != nil {
		return model.Party{}, nil, err
	}
	party.Documents = documents
	party.IDNumber = primaryDocumentNumber(documents)

	// Type-aware duplicate check: the same (doc_type, doc_number) pair must not
	// exist on another archive. A blank number never duplicates.
	for _, doc := range documents {
		matches, err := s.rd.FindPartiesByDocument(ctx, doc.Type, doc.Number)
		if err != nil {
			return model.Party{}, nil, err
		}
		for _, m := range matches {
			if existing != nil && m.ID == existing.ID {
				continue
			}
			return model.Party{}, nil, business("duplicate_document",
				"%s %s 已有档案（%s）；判重以证件类型与号码为准，不能重复建档",
				model.PartyDocTypeLabel(doc.Type), MaskIDNumber(doc.Number), m.Name)
		}
	}
	warnings := []string{}
	if party.Name != "" {
		matches, err := s.rd.FindPartiesByName(ctx, party.Name)
		if err != nil {
			return model.Party{}, nil, err
		}
		for _, m := range matches {
			if existing != nil && m.ID == existing.ID {
				continue
			}
			warnings = append(warnings,
				fmt.Sprintf("档案中已存在同名相对方「%s」（%s）；如非同一对象，请在名称中区分",
					party.Name, m.ID))
		}
	}
	return party, warnings, nil
}

// buildPartyDocumentInputs normalizes the document payload. When Documents is
// omitted (nil) the legacy id_number single value is used, becoming one primary
// document of the kind's default type. Validation errors are field-attributed
// to the documents editor.
func buildPartyDocumentInputs(in PartyInput, kind string, existing *model.Party, validation *ValidationErrors) []model.PartyDocument {
	raw := in.Documents
	if raw == nil {
		if number := strings.TrimSpace(in.IDNumber); number != "" {
			raw = []PartyDocumentInput{{
				Type: model.DefaultPartyDocType(kind), Number: number, Primary: true,
			}}
		} else {
			raw = []PartyDocumentInput{}
		}
	}
	docs := make([]model.PartyDocument, 0, len(raw))
	primaryCount := 0
	for _, item := range raw {
		docType := strings.TrimSpace(item.Type)
		if docType == "" {
			docType = model.DefaultPartyDocType(kind)
		}
		if !model.IsPartyDocType(docType) {
			validation.add("documents", "证件", fmt.Sprintf("证件类型「%s」不在内置枚举内", item.Type))
			continue
		}
		number := truncateRunes(strings.TrimSpace(item.Number), 120)
		if number == "" {
			validation.add("documents", "证件", "证件号码不能为空")
			continue
		}
		if item.Primary {
			primaryCount++
		}
		docs = append(docs, model.PartyDocument{
			ID: strings.TrimSpace(item.ID), Type: docType, Number: number, Primary: item.Primary,
		})
	}
	switch {
	case primaryCount > 1:
		validation.add("documents", "证件", "只能指定一条主证件")
	case len(docs) > 0 && primaryCount == 0:
		validation.add("documents", "证件", "请指定一条主证件")
	case len(docs) == 0 && existing == nil && in.RequireIDNumber:
		validation.add(model.FieldPartyIDNo, "证件号", "新建档案必须填写证件号")
	}
	return docs
}

// validatePartyRepresentative checks the optional organization representative
// link: it must point at an existing person archive and never at the archive
// itself. An empty value clears the link.
func (s *Service) validatePartyRepresentative(ctx context.Context, raw string, existing *model.Party, validation *ValidationErrors) (string, error) {
	repID := strings.TrimSpace(raw)
	if repID == "" {
		return "", nil
	}
	if existing != nil && repID == existing.ID {
		validation.add("rep_party_id", "负责人", "负责人不能指向档案自身")
		return "", nil
	}
	rep, err := s.rd.GetParty(ctx, repID)
	if err != nil {
		if isNotFound(err) {
			validation.add("rep_party_id", "负责人", "负责人档案不存在")
			return "", nil
		}
		return "", err
	}
	if rep.Kind != model.PartyPerson {
		validation.add("rep_party_id", "负责人", "负责人必须是个人档案")
		return "", nil
	}
	return rep.ID, nil
}

// primaryDocumentNumber returns the primary document's number, or "" when the
// archive has no documents.
func primaryDocumentNumber(docs []model.PartyDocument) string {
	for _, doc := range docs {
		if doc.Primary {
			return doc.Number
		}
	}
	return ""
}

// MaskIDNumber keeps a short, human-recognizable prefix for audit summaries and
// logs without printing the whole identifier. It is exported because the HTTP
// layer logs the same masked form.
func MaskIDNumber(idNumber string) string {
	idNumber = strings.TrimSpace(idNumber)
	runes := []rune(idNumber)
	if len(runes) <= 6 {
		return idNumber
	}
	return string(runes[:4]) + strings.Repeat("*", len(runes)-8) + string(runes[len(runes)-4:])
}

// DeleteParty removes an unreferenced counterparty record.
func (s *Service) DeleteParty(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	party, err := s.rd.GetParty(ctx, id)
	if err != nil {
		if isNotFound(err) {
			return business("not_found", "相对方不存在")
		}
		return err
	}
	count, err := s.rd.CountContractsForParty(ctx, id)
	if err != nil {
		return err
	}
	if count > 0 {
		return business("in_use", "该相对方被 %d 份合同引用，不能删除；如需停用请改名标注", count)
	}
	if err := s.st.DeleteParty(ctx, id); err != nil {
		return err
	}
	s.logChange(ctx, model.ChangeEntityParty, id, model.ChangeActionDelete,
		fmt.Sprintf("删除档案「%s」", party.Name), nil)
	return nil
}

func (s *Service) diffParty(ctx context.Context, before, after *model.Party) []model.FieldChange {
	oldValues := s.partyValues(ctx, before)
	newValues := s.partyValues(ctx, after)
	return diffValueMaps(oldValues, newValues, s.fieldLabels(ctx, model.FieldEntityParty))
}

func (s *Service) partyChanges(ctx context.Context, party *model.Party) []model.FieldChange {
	values := s.partyValues(ctx, party)
	labels := s.fieldLabels(ctx, model.FieldEntityParty)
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
		changes = append(changes, model.FieldChange{Field: key, Label: labels[key], Old: "", New: values[key]})
	}
	return changes
}

func (s *Service) partyValues(ctx context.Context, party *model.Party) map[string]string {
	values := map[string]string{
		model.FieldPartyName: party.Name,
		model.FieldPartyKind: KindLabel(party.Kind),
		model.FieldPartyIDNo: party.IDNumber,
	}
	fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityParty, true)
	if err != nil {
		return values
	}
	for _, field := range fields {
		if field.BuiltIn {
			continue
		}
		values[field.Key] = displayValue(party.Data[field.Key])
	}
	return values
}

func copyData(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// diffValueMaps returns changed fields in display order.
func diffValueMaps(oldValues, newValues map[string]string, labels map[string]string) []model.FieldChange {
	seen := map[string]bool{}
	keys := make([]string, 0, len(oldValues)+len(newValues))
	for k := range oldValues {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for k := range newValues {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	changes := []model.FieldChange{}
	for _, key := range keys {
		if oldValues[key] == newValues[key] {
			continue
		}
		label := labels[key]
		if label == "" {
			label = key
		}
		changes = append(changes, model.FieldChange{
			Field: key, Label: label, Old: oldValues[key], New: newValues[key],
		})
	}
	return changes
}

func (s *Service) fieldLabels(ctx context.Context, entity string) map[string]string {
	labels := map[string]string{}
	fields, err := s.rd.ListFieldDefinitions(ctx, entity, true)
	if err != nil {
		return labels
	}
	for _, f := range fields {
		labels[f.Key] = f.Label
	}
	return labels
}
