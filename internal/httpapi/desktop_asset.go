package httpapi

import "net/http"

// DesktopAssetHandler adapts the application handler for the Wails in-process
// asset channel (application.AssetOptions.Handler). The channel is reachable
// only by the desktop webview's own document; it is never bound to a TCP
// socket, so requests arriving here are by construction local.
//
// Wails v3 drops the webview socket address and fabricates RemoteAddr
// 192.0.2.1:1234 (RFC 5737 TEST-NET) for such requests. WebKit also
// serializes the wails:// document origin as the opaque "null", which
// originAllowed intentionally rejects. Without normalization every /app/api/
// call would fail with loopback_required/origin_rejected in the desktop
// window even though no network request is involved. The wrapper therefore
// pins RemoteAddr to a loopback address and drops only the Origin values the
// cross-site guard would reject.
//
// This does not weaken the TCP surface: LAN and browser clients still reach
// the server through the real listener, where withAppGuard and isLoopbackRemote
// keep rejecting non-loopback writes and cross-site origins unchanged.
func DesktopAssetHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Clone so the asset server's request is not mutated while downstream
		// middleware and handlers inspect it.
		r = r.Clone(r.Context())
		r.RemoteAddr = "127.0.0.1:0"
		if origin := r.Header.Get("Origin"); origin != "" && !originAllowed(origin, r.Host) {
			r.Header.Del("Origin")
		}
		next.ServeHTTP(w, r)
	})
}
