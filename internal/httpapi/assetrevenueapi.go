package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/service"
)

// handleAppListAssetRevenue serves the read-only asset revenue detail view.
// Raw query values are passed to the service for validation so an invalid
// year is rejected with a Chinese 400 instead of being collapsed to zero.
func (s *Server) handleAppListAssetRevenue(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	values := r.URL.Query()
	in := service.AssetRevenueInput{
		AssetID:     values.Get("asset_id"),
		Query:       values.Get("q"),
		Year:        values.Get("year"),
		LeaseStart:  values.Get("lease_start"),
		LeaseEnd:    values.Get("lease_end"),
		Status:      values.Get("status"),
		LeaseStatus: values.Get("lease_status"),
	}
	if raw := strings.TrimSpace(values.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit 必须是整数")
			return
		}
		in.Limit = n
	}
	if raw := strings.TrimSpace(values.Get("offset")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "invalid_offset", "offset 必须是非负整数")
			return
		}
		in.Offset = n
	}
	if raw := strings.TrimSpace(values.Get("ranking_limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_ranking_limit", "ranking_limit 必须是整数")
			return
		}
		in.RankingLimit = n
	}
	res, err := svc.ListAssetRevenue(r.Context(), in)
	if err != nil {
		var ve *service.AssetRevenueValidationError
		if errors.As(err, &ve) {
			writeError(w, http.StatusBadRequest, ve.Code, ve.Message)
			return
		}
		s.internalError(w, "list asset revenue", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
