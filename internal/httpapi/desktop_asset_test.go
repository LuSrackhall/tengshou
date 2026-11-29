package httpapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/httpapi"
)

// TestDesktopAssetHandlerNormalizesWebviewRequest pins the in-process asset
// channel contract: the downstream handler sees a loopback RemoteAddr even
// though Wails fakes a TEST-NET address, and only origins the cross-site guard
// would reject are dropped.
func TestDesktopAssetHandlerNormalizesWebviewRequest(t *testing.T) {
	type seen struct {
		remote string
		origin string
		path   string
	}
	var got seen
	h := httpapi.DesktopAssetHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = seen{remote: r.RemoteAddr, origin: r.Header.Get("Origin"), path: r.URL.Path}
		w.WriteHeader(http.StatusNoContent)
	}))

	request := func(origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/app/api/v1/fields", strings.NewReader(`{}`))
		req.RemoteAddr = "192.0.2.1:1234"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// WebKit serializes the wails:// document origin as "null"; the opaque
	// value must not survive into the guard.
	rec := request("null")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	if got.remote != "127.0.0.1:0" {
		t.Fatalf("downstream RemoteAddr = %q", got.remote)
	}
	if got.origin != "" {
		t.Fatalf("downstream Origin = %q, want dropped", got.origin)
	}
	if got.path != "/app/api/v1/fields" {
		t.Fatalf("path = %q", got.path)
	}

	// Origins the guard already accepts stay untouched.
	rec = request("wails://localhost")
	if rec.Code != http.StatusNoContent || got.origin != "wails://localhost" {
		t.Fatalf("allowed origin: status=%d origin=%q", rec.Code, got.origin)
	}
}

// TestDesktopAssetHandlerUnblocksAppSurface exercises the wrapper in front of
// the real middleware stack: the desktop bootstrap GET and a mutating POST
// that Wails would mark with RemoteAddr 192.0.2.1:1234 and Origin "null" both
// pass, while the same requests on the TCP handler are still rejected.
func TestDesktopAssetHandlerUnblocksAppSurface(t *testing.T) {
	f := newFixture(t)
	desktop := httpapi.DesktopAssetHandler(f.handler)

	call := func(h http.Handler, method, path, body, appHeader, origin string) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if appHeader != "" {
			req.Header.Set("X-Tengshou-App", appHeader)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.RemoteAddr = "192.0.2.1:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := call(desktop, http.MethodGet, "/app/api/v1/bootstrap", "", "", "null"); rec.Code != http.StatusOK {
		t.Fatalf("desktop bootstrap: %d %s", rec.Code, rec.Body.String())
	}
	fieldBody := `{"entity":"contract","key":"desktop_probe","label":"桌面探针","type":"text","required":false,"in_ledger":true,"in_template":true}`
	if rec := call(desktop, http.MethodPost, "/app/api/v1/fields", fieldBody, "1", "null"); rec.Code != http.StatusCreated {
		t.Fatalf("desktop write: %d %s", rec.Code, rec.Body.String())
	}

	// The network path keeps the original guard semantics.
	if rec := call(f.handler, http.MethodGet, "/app/api/v1/bootstrap", "", "", ""); rec.Code != http.StatusForbidden ||
		!strings.Contains(rec.Body.String(), "loopback_required") {
		t.Fatalf("tcp non-loopback: %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodPost, "/app/api/v1/fields", strings.NewReader(fieldBody))
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tengshou-App", "1")
	req.Header.Set("Origin", "null")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "origin_rejected") {
		t.Fatalf("tcp opaque origin: %d %s", rec.Code, rec.Body.String())
	}
}
