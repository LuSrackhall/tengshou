package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// handleAppDashboardContracts is the performance-dashboard query surface (S5 /
// REQ-009). Filters: year, q, lease_states=a,b, payment_states=a,b,
// actions=a,b, threshold (1～3650 days, default 30), limit, offset. Unknown
// state values and out-of-range thresholds are rejected with 400 so a typo
// never silently renders an empty board.
func (s *Server) handleAppDashboardContracts(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := model.PerformanceFilter{
		Year:          intParam(r, "year", 0),
		Query:         strings.TrimSpace(q.Get("q")),
		LeaseStates:   splitListParam(q.Get("lease_states")),
		PaymentStates: splitListParam(q.Get("payment_states")),
		Actions:       splitListParam(q.Get("actions")),
		ThresholdDays: model.DefaultDashboardThresholdDays,
		Limit:         intParam(r, "limit", 50),
		Offset:        intParam(r, "offset", 0),
	}
	if f.Year < 0 {
		f.Year = 0
	}
	if raw := strings.TrimSpace(q.Get("threshold")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > model.MaxDashboardThresholdDays {
			writeError(w, http.StatusBadRequest, "invalid_threshold",
				"threshold 必须是 1～3650 之间的天数")
			return
		}
		f.ThresholdDays = n
	}
	list, err := svc.DashboardContracts(r.Context(), f)
	if err != nil {
		s.writeServiceError(w, "dashboard contracts", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// splitListParam splits a comma-separated multi-select query value, dropping
// empty segments ("lease_states=expired,terminated").
func splitListParam(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}
