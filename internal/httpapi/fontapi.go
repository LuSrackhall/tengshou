package httpapi

import "net/http"

// handleAppFontStatus reports the read-only CJK font state for the settings
// page. Font unavailability is a 200 payload (available=false), never a 5xx:
// the settings page must keep working when no font is installed.
func (s *Server) handleAppFontStatus(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, svc.PDFFontStatus())
}
