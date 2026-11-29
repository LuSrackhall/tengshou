package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/config"
	"github.com/LuSrackhall/tengshou/internal/doctopdf"
)

// converterPayload mirrors the GET /converters and /settings/converter body.
type converterPayload struct {
	Items []struct {
		Name      string `json:"name"`
		Label     string `json:"label"`
		Available bool   `json:"available"`
		Detail    string `json:"detail"`
	} `json:"items"`
	Available []string `json:"available"`
	Default   struct {
		Kind   string `json:"kind"`
		Name   string `json:"name"`
		Detail string `json:"detail"`
	} `json:"default_app"`
	Configured        string `json:"configured"`
	Effective         string `json:"effective"`
	EffectiveLabel    string `json:"effective_label"`
	Source            string `json:"source"`
	SelectionRequired bool   `json:"selection_required"`
	Message           string `json:"message"`
}

func decodeConverterPayload(t *testing.T, body []byte) converterPayload {
	t.Helper()
	var payload converterPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode converter payload: %v (%s)", err, body)
	}
	return payload
}

func TestAppConvertersReportsSelection(t *testing.T) {
	f := newFixtureWithOptions(t, fixtureOptions{empty: true})
	resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/converters", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("converters status=%d body=%s", resp.StatusCode, body)
	}
	payload := decodeConverterPayload(t, body)
	if len(payload.Items) != 3 {
		t.Fatalf("items = %+v, want word/wps/libreoffice", payload.Items)
	}
	for _, name := range []string{"word", "wps", "libreoffice"} {
		found := false
		for _, item := range payload.Items {
			if item.Name == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("converter %q missing from %+v", name, payload.Items)
		}
	}
	if payload.Configured != "auto" {
		t.Fatalf("configured = %q, want auto", payload.Configured)
	}
	// available[] is exactly the usable subset of items[].
	usable := map[string]bool{}
	for _, item := range payload.Items {
		if item.Available {
			usable[item.Name] = true
		}
	}
	if len(payload.Available) != len(usable) {
		t.Fatalf("available = %v, usable items = %v", payload.Available, usable)
	}
	for _, name := range payload.Available {
		if !usable[name] {
			t.Fatalf("available lists %q which is not usable", name)
		}
	}
	if payload.SelectionRequired && payload.Effective != "" {
		t.Fatalf("selection_required with effective %q", payload.Effective)
	}
	if !payload.SelectionRequired && payload.Effective != "" {
		if !usable[payload.Effective] {
			t.Fatalf("effective %q is not in available[]", payload.Effective)
		}
		if payload.EffectiveLabel == "" {
			t.Fatal("effective converter has no label")
		}
	}
	if runtime.GOOS != "windows" && payload.Default.Kind != "unknown" {
		t.Fatalf("default_app.kind = %q outside Windows, want unknown", payload.Default.Kind)
	}
}

func TestAppConverterSettingsPersist(t *testing.T) {
	f := newFixtureWithOptions(t, fixtureOptions{empty: true})

	resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/settings/converter", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings status=%d body=%s", resp.StatusCode, body)
	}
	if payload := decodeConverterPayload(t, body); payload.Configured != "auto" {
		t.Fatalf("configured = %q, want auto", payload.Configured)
	}

	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/settings/converter",
		map[string]any{"mode": "libreoffice"}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save status=%d body=%s", resp.StatusCode, body)
	}
	payload := decodeConverterPayload(t, body)
	if payload.Configured != "libreoffice" {
		t.Fatalf("configured = %q, want libreoffice", payload.Configured)
	}
	// The service reads the same live settings object, without a restart.
	if got := f.service.ConverterSelection().Configured; got != "libreoffice" {
		t.Fatalf("service configured mode = %q", got)
	}
	// And the choice is persisted to config.json.
	paths, err := config.ResolvePaths(f.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := config.Load(paths)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Converter.Mode != "libreoffice" {
		t.Fatalf("persisted converter mode = %q", reloaded.Converter.Mode)
	}

	if resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/settings/converter",
		map[string]any{"mode": "wordpad"}, nil); resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(string(body), "invalid_settings") {
		t.Fatalf("invalid mode status=%d body=%s", resp.StatusCode, body)
	}
	if resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/settings/converter",
		map[string]any{}, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing mode status=%d body=%s", resp.StatusCode, body)
	}
	if resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/settings/converter",
		map[string]any{"mode": "auto"}, map[string]string{"X-Tengshou-MCP": "1"}); resp.StatusCode != http.StatusForbidden ||
		!strings.Contains(string(body), "settings_ui_only") {
		t.Fatalf("mcp write status=%d body=%s", resp.StatusCode, body)
	}
	if got := f.service.ConverterSelection().Configured; got != "libreoffice" {
		t.Fatalf("rejected writes changed the mode to %q", got)
	}
}

func TestAppConverterSelectionRequiredBlocksImport(t *testing.T) {
	f := newFixtureWithOptions(t, fixtureOptions{empty: true})
	// Force a pending choice: two usable converters and no system default.
	f.service.SetConverters(testConverterChain(
		testConverter{name: "word", available: true},
		testConverter{name: "libreoffice", available: true},
	))
	resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/converters", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("converters status=%d body=%s", resp.StatusCode, body)
	}
	payload := decodeConverterPayload(t, body)
	if !payload.SelectionRequired || payload.Effective != "" {
		t.Fatalf("payload = %+v", payload)
	}
	if len(payload.Available) != 2 {
		t.Fatalf("available = %v", payload.Available)
	}
	if !strings.Contains(payload.Message, "请先选择") {
		t.Fatalf("message = %q", payload.Message)
	}
}

// testConverter and helpers are only compiled into tests; they let the HTTP
// layer exercise the selection rules without a real Word/LibreOffice install.
type testConverter struct {
	name      string
	available bool
}

func (c testConverter) Name() string  { return c.name }
func (c testConverter) Label() string { return c.name }
func (c testConverter) Available() (bool, string) {
	return c.available, "测试注入"
}
func (c testConverter) Hint() string                                 { return "" }
func (c testConverter) Convert(_ context.Context, _, _ string) error { return nil }

func testConverterChain(converters ...testConverter) *doctopdf.Chain {
	list := make([]doctopdf.Converter, 0, len(converters))
	for _, conv := range converters {
		list = append(list, conv)
	}
	return &doctopdf.Chain{
		Converters: list,
		DefaultApp: func() doctopdf.DefaultApp {
			return doctopdf.DefaultApp{Kind: doctopdf.DefaultAppUnknown, Name: "未知"}
		},
	}
}
