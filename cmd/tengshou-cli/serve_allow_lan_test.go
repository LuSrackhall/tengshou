package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/config"
	"github.com/LuSrackhall/tengshou/internal/httpapi"
)

func TestServeLoopbackAndConfigConvergeToAllowLANFalse(t *testing.T) {
	paths, err := config.ResolvePaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.HTTP.Port = 0
	if err := config.Save(paths, cfg); err != nil {
		t.Fatal(err)
	}

	// Both entry points must reach the same AllowLAN=false bootstrap value.
	check := func(t *testing.T, dataDir string, loopback bool) {
		t.Helper()
		a, err := openApp(dataDir, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Close()
		effective := a.Config
		if loopback {
			effective.HTTP.AllowLAN = false
			effective.HTTP.Bind = "127.0.0.1"
		}
		server := httpapi.New(httpapi.Options{
			Reader:   a.Reader,
			Service:  a.Service,
			Logger:   a.Logger,
			Config:   effective,
			Settings: a.Settings,
			Version:  "test",
		})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/app/api/v1/bootstrap", nil)
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("X-Tengshou-App", "1")
		server.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("bootstrap: %d %s", rec.Code, rec.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload["allow_lan"] != false {
			t.Fatalf("allow_lan = %v, want false (loopback=%v)", payload["allow_lan"], loopback)
		}
	}

	t.Run("loopback flag", func(t *testing.T) {
		check(t, paths.Root, true)
	})

	t.Run("config http.allow_lan=false", func(t *testing.T) {
		dataDir := t.TempDir()
		cfgPaths, err := config.ResolvePaths(dataDir)
		if err != nil {
			t.Fatal(err)
		}
		cfg := config.Default()
		cfg.HTTP.AllowLAN = false
		if err := config.Save(cfgPaths, cfg); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dataDir, "config.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !json.Valid(raw) {
			t.Fatalf("config.json invalid: %s", raw)
		}
		check(t, dataDir, false)
	})
}
