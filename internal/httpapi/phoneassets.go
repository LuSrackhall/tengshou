package httpapi

import "net/http"

// isPhoneAssetPath reports the shared assets the phone pages load. They are
// served without authentication like the pages themselves, but stay LAN-only
// so the phone surface never becomes a public file host.
func isPhoneAssetPath(path string) bool {
	switch path {
	case "/assets/sign-pad.js", "/assets/sign-pad.css":
		return true
	default:
		return false
	}
}

// handlePhoneAsset serves one shared phone asset from the embedded FS. The
// names are fixed, so responses are revalidated instead of cache-busted.
func (s *Server) handlePhoneAsset(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := webFS.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}
