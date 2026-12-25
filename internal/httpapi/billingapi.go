package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/service"
)

var billingRuleFields = map[string]bool{
	"unit": true, "month_basis": true, "prorate_denominator": true,
	"boundary": true, "day_to_month": true, "day_to_month_enabled": true,
	"month_days": true, "termination_prorate": true, "rate_cents": true,
}

func validateBillingRuleMap(raw map[string]any) error {
	for k, v := range raw {
		if billingRuleFields[k] {
			continue
		}
		if k == "rules" || k == "rule_overrides" || k == "override" {
			if sub, ok := v.(map[string]any); ok {
				if err := validateBillingRuleMap(sub); err != nil {
					return err
				}
				continue
			}
		}
		return errors.New("计费规则包含无效或不支持的字段 " + k)
	}
	return nil
}

// readBillingRuleBody reads a JSON object body for rule override endpoints.
// Unknown rule keys are rejected so typos never silently fall back to defaults.
func (s *Server) readBillingRuleBody(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	var raw map[string]any
	if !s.readAppJSON(w, r, &raw) {
		return nil, false
	}
	if err := validateBillingRuleMap(raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_billing_rules", err.Error())
		return nil, false
	}
	return raw, true
}

func (s *Server) handleAppGetBillingRules(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	view, err := svc.GetBillingRules(r.Context())
	if err != nil {
		s.writeServiceError(w, "get billing rules", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAppUpdateBillingRules(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	in, ok := s.readBillingRuleBody(w, r)
	if !ok {
		return
	}
	if len(in) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_billing_rules", "请求体至少需要一项计费规则字段")
		return
	}
	view, err := svc.UpdateBillingRules(r.Context(), in)
	if err != nil {
		s.writeBillingError(w, "update billing rules", err, false)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAppGetContractBilling(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	view, err := svc.GetContractBilling(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeServiceError(w, "get contract billing", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAppUpdateContractBilling(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	in, ok := s.readBillingRuleBody(w, r)
	if !ok {
		return
	}
	if len(in) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_billing_rules", "请求体至少需要一项计费规则字段")
		return
	}
	view, err := svc.UpdateContractBilling(r.Context(), r.PathValue("id"), in)
	if err != nil {
		s.writeBillingError(w, "update contract billing", err, false)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAppListContractBills(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	includeVoided := true
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("include_voided"))) {
	case "0", "false":
		includeVoided = false
	case "1", "true", "":
	default:
		writeError(w, http.StatusBadRequest, "invalid_query", "include_voided 只能是 1/0 或 true/false")
		return
	}
	list, err := svc.ListContractBills(r.Context(), r.PathValue("id"), includeVoided)
	if err != nil {
		s.writeServiceError(w, "list contract bills", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleAppGenerateContractBills generates bills for one contract. Amounts are
// never read from the body: client-supplied amount/bill_no fields are rejected.
func (s *Server) handleAppGenerateContractBills(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	var raw map[string]json.RawMessage
	if !s.readAppJSON(w, r, &raw) {
		return
	}
	for _, forbidden := range []string{"amount", "amount_cents", "total", "total_cents", "bill_no"} {
		if _, present := raw[forbidden]; present {
			writeError(w, http.StatusBadRequest, "amount_not_editable",
				"账单金额由计费规则与明细计算得出，不可手工传入或修改（不接受 "+forbidden+"）")
			return
		}
	}
	if rawRules, present := raw["rules"]; present && !jsonObjectOrNull(rawRules) {
		writeError(w, http.StatusBadRequest, "invalid_billing_rules", "rules 必须为对象")
		return
	}
	if rawOverrides, present := raw["rule_overrides"]; present && !jsonObjectOrNull(rawOverrides) {
		writeError(w, http.StatusBadRequest, "invalid_billing_rules", "rule_overrides 必须为对象")
		return
	}
	for _, key := range []string{"rules", "rule_overrides"} {
		if sub, present := raw[key]; present {
			var m map[string]any
			if err := json.Unmarshal(sub, &m); err == nil && m != nil {
				if err := validateBillingRuleMap(m); err != nil {
					writeError(w, http.StatusBadRequest, "invalid_billing_rules", err.Error())
					return
				}
			}
		}
	}
	payload, err := json.Marshal(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是有效的 JSON")
		return
	}
	var in service.GenerateBillsInput
	if err := json.Unmarshal(payload, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "账单生成参数格式无效："+err.Error())
		return
	}
	in.ContractID = r.PathValue("id")
	if strings.TrimSpace(in.ContractID) == "" {
		writeError(w, http.StatusBadRequest, "invalid_billing_period", "缺少合同 ID")
		return
	}
	bills, err := svc.GenerateBills(r.Context(), in)
	if err != nil {
		s.writeBillingError(w, "generate bills", err, true)
		return
	}
	if bills == nil {
		bills = []service.BillView{}
	}
	writeJSON(w, http.StatusOK, service.BillList{Items: bills, Total: len(bills)})
}

func (s *Server) handleAppGetBill(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	bill, err := svc.GetBill(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeServiceError(w, "get bill", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": bill})
}

func (s *Server) handleAppVoidBill(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAppBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "读取请求体失败："+err.Error())
		return
	}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是有效的 JSON："+err.Error())
			return
		}
	}
	bill, err := svc.VoidBill(r.Context(), r.PathValue("id"), in.Note)
	if err != nil {
		s.writeServiceError(w, "void bill", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": bill})
}

func jsonObjectOrNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || trimmed[0] == '{' || bytes.Equal(trimmed, []byte("null"))
}

// writeBillingError maps service errors for billing writes. Generation
// parameter/period errors map to 422, rule override payloads to 400, duplicate
// period to 409, and non-business errors go through internalError logging.
func (s *Server) writeBillingError(w http.ResponseWriter, msg string, err error, onGenerate bool) {
	var be *service.Error
	if !errors.As(err, &be) {
		s.writeServiceError(w, msg, err)
		return
	}
	switch be.Code {
	case "not_found":
		writeError(w, http.StatusNotFound, be.Code, be.Message)
	case "duplicate", "conflict":
		writeError(w, http.StatusConflict, be.Code, be.Message)
	case "invalid_billing_rules", "invalid_billing_mode":
		writeError(w, http.StatusBadRequest, be.Code, be.Message)
	case "invalid_lease_period", "invalid_billing_period":
		status := http.StatusBadRequest
		if onGenerate {
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, be.Code, be.Message)
	default:
		s.writeServiceError(w, msg, err)
	}
}
