package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/app"
	"github.com/LuSrackhall/tengshou/internal/config"
	"github.com/LuSrackhall/tengshou/internal/demo"
	"github.com/LuSrackhall/tengshou/internal/httpapi"
	"github.com/LuSrackhall/tengshou/internal/model"
)

type bootstrapCountPayload struct {
	PDFTemplates int         `json:"pdf_templates"`
	Stats        model.Stats `json:"stats"`
}

func getAppJSON(t *testing.T, baseURL, path string, out any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, baseURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tengshou-App", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d body=%s", path, resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("decode GET %s: %v body=%s", path, err, raw)
	}
}

func bootstrapCountAt(t *testing.T, baseURL string) bootstrapCountPayload {
	t.Helper()
	var payload bootstrapCountPayload
	getAppJSON(t, baseURL, "/app/api/v1/bootstrap", &payload)
	return payload
}

func templateTotalAt(t *testing.T, baseURL, kind string) int {
	t.Helper()
	var list model.List[model.Template]
	getAppJSON(t, baseURL, "/app/api/v1/templates?kind="+kind+"&limit=500", &list)
	return list.Total
}

func importFixturePDF(t *testing.T, f *fixture, name string) {
	t.Helper()
	fixturePDF, err := os.ReadFile("../../e2e/fixtures/template.pdf")
	if err != nil {
		t.Fatalf("read e2e template fixture: %v", err)
	}
	body := map[string]any{
		"name":        name,
		"file_name":   "test-template.pdf",
		"file_base64": base64.StdEncoding.EncodeToString(fixturePDF),
	}
	resp, raw := f.appRequest(t, http.MethodPost, "/app/api/v1/templates/import", body, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("import template status = %d body=%s", resp.StatusCode, raw)
	}
}

func TestAppBootstrapPDFTemplateCountMatchesTemplateList(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		f := newFixtureWithOptions(t, fixtureOptions{empty: true})
		boot := bootstrapCountAt(t, f.server.URL)
		if boot.PDFTemplates != 0 || boot.Stats.Templates != 0 {
			t.Fatalf("bootstrap pdf_templates=%d stats.templates=%d, want 0/0",
				boot.PDFTemplates, boot.Stats.Templates)
		}
		if total := templateTotalAt(t, f.server.URL, model.TemplateKindPDF); total != 0 {
			t.Fatalf("pdf template total = %d, want 0", total)
		}
	})

	t.Run("html seed only", func(t *testing.T) {
		f := newFixture(t)
		boot := bootstrapCountAt(t, f.server.URL)
		if boot.PDFTemplates != 0 {
			t.Fatalf("pdf_templates = %d, want 0 for html-only seed", boot.PDFTemplates)
		}
		if boot.Stats.Templates != 1 {
			t.Fatalf("stats.templates = %d, want 1", boot.Stats.Templates)
		}
		pdfTotal := templateTotalAt(t, f.server.URL, model.TemplateKindPDF)
		if pdfTotal != 0 {
			t.Fatalf("pdf template total = %d, want 0", pdfTotal)
		}
		if htmlTotal := templateTotalAt(t, f.server.URL, model.TemplateKindHTML); htmlTotal != 1 {
			t.Fatalf("html template total = %d, want 1", htmlTotal)
		}
		// /api/v1/stats keeps counting every template kind.
		resp, raw := f.get(t, "/api/v1/stats", true)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("stats status = %d body=%s", resp.StatusCode, raw)
		}
		var stats model.Stats
		if err := json.Unmarshal(raw, &stats); err != nil {
			t.Fatalf("decode stats: %v body=%s", err, raw)
		}
		if stats.Templates != 1 {
			t.Fatalf("/api/v1/stats templates = %d, want 1", stats.Templates)
		}
	})

	t.Run("imported pdf template", func(t *testing.T) {
		f := newFixture(t)
		importFixturePDF(t, f, "房屋租赁模板")

		boot := bootstrapCountAt(t, f.server.URL)
		pdfTotal := templateTotalAt(t, f.server.URL, model.TemplateKindPDF)
		if boot.PDFTemplates != 1 || pdfTotal != 1 || boot.PDFTemplates != pdfTotal {
			t.Fatalf("after first import bootstrap pdf_templates=%d list total=%d, want 1/1",
				boot.PDFTemplates, pdfTotal)
		}
		if boot.Stats.Templates != 2 {
			t.Fatalf("stats.templates = %d, want 2 (1 html + 1 pdf)", boot.Stats.Templates)
		}

		// Importing the same name again creates a second PDF version: the count
		// is version rows, not distinct template names.
		importFixturePDF(t, f, "房屋租赁模板")
		boot = bootstrapCountAt(t, f.server.URL)
		pdfTotal = templateTotalAt(t, f.server.URL, model.TemplateKindPDF)
		if boot.PDFTemplates != 2 || pdfTotal != 2 || boot.PDFTemplates != pdfTotal {
			t.Fatalf("after second version bootstrap pdf_templates=%d list total=%d, want 2/2",
				boot.PDFTemplates, pdfTotal)
		}
		if boot.Stats.Templates != 3 {
			t.Fatalf("stats.templates = %d, want 3 (1 html + 2 pdf)", boot.Stats.Templates)
		}
	})
}

func TestAppBootstrapPDFTemplateCountAfterDemoSeed(t *testing.T) {
	a, err := app.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open app: %v", err)
	}
	defer a.Close()
	if _, err := demo.Seed(context.Background(), a, time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("demo seed: %v", err)
	}

	cfg := config.Default()
	srv := httpapi.New(httpapi.Options{
		Reader:  a.Reader,
		Service: a.Service,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config:  cfg,
		Version: "test",
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	boot := bootstrapCountAt(t, ts.URL)
	if boot.PDFTemplates != 0 {
		t.Fatalf("demo seed bootstrap pdf_templates = %d, want 0", boot.PDFTemplates)
	}
	if boot.Stats.Templates != 1 {
		t.Fatalf("demo seed bootstrap stats.templates = %d, want 1", boot.Stats.Templates)
	}
	pdfTotal := templateTotalAt(t, ts.URL, model.TemplateKindPDF)
	if pdfTotal != 0 || pdfTotal != boot.PDFTemplates {
		t.Fatalf("demo seed pdf template total = %d, bootstrap pdf_templates = %d, want 0/0",
			pdfTotal, boot.PDFTemplates)
	}
	if htmlTotal := templateTotalAt(t, ts.URL, model.TemplateKindHTML); htmlTotal != 1 {
		t.Fatalf("demo seed html template total = %d, want 1", htmlTotal)
	}
}
