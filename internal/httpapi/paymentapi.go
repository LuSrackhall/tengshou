package httpapi

import (
	"net/http"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

// handleAppListPayments is the collection-tab query surface (S4). Filters:
// contract_id, category (rent|deposit|other), direction (in|out), date_from /
// date_to on the payment date, q (receipt no / contract no / tenant name),
// include_voided=1, limit, offset.
func (s *Server) handleAppListPayments(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := model.PaymentFilter{
		ContractID:    strings.TrimSpace(q.Get("contract_id")),
		Category:      strings.TrimSpace(q.Get("category")),
		Direction:     strings.TrimSpace(q.Get("direction")),
		DateFrom:      strings.TrimSpace(q.Get("date_from")),
		DateTo:        strings.TrimSpace(q.Get("date_to")),
		Query:         strings.TrimSpace(q.Get("q")),
		IncludeVoided: q.Get("include_voided") == "1" || strings.EqualFold(q.Get("include_voided"), "true"),
		Limit:         intParam(r, "limit", 50),
		Offset:        intParam(r, "offset", 0),
	}
	f.Normalize()
	list, err := svc.ListPayments(r.Context(), f)
	if err != nil {
		s.writeServiceError(w, "list payments", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleAppSavePayment records one payment or refund. The receipt number is
// assigned by the server; it is never accepted from the client.
func (s *Server) handleAppSavePayment(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	var in service.PaymentInput
	if !s.readAppJSON(w, r, &in) {
		return
	}
	payment, err := svc.SavePayment(r.Context(), in)
	if err != nil {
		s.writeServiceError(w, "save payment", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": payment})
}

// handleAppGetPayment returns one receipt with the contract and party names
// the receipt print needs.
func (s *Server) handleAppGetPayment(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	payment, err := svc.GetPayment(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeServiceError(w, "get payment", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": payment})
}

// handleAppVoidPayment voids one receipt; the number is retained.
func (s *Server) handleAppVoidPayment(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !s.readAppJSON(w, r, &in) {
		return
	}
	payment, err := svc.VoidPayment(r.Context(), r.PathValue("id"), in.Note)
	if err != nil {
		s.writeServiceError(w, "void payment", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": payment})
}

// handleAppContractSettlement is the settle-up preview used by the terminate
// dialog (PAY-7). It reuses the exact receivable computation the terminate
// action stores, and adds the current collection position.
func (s *Server) handleAppContractSettlement(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	preview, err := svc.SettlementPreview(r.Context(), r.PathValue("id"),
		strings.TrimSpace(r.URL.Query().Get("terminated_on")))
	if err != nil {
		s.writeServiceError(w, "settlement preview", err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}
