package httpapi_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/tengshou/internal/pdfdoc"
	"github.com/LuSrackhall/tengshou/internal/service"
)

func decodeFontStatus(t *testing.T, body []byte) service.PDFFontStatus {
	t.Helper()
	var status service.PDFFontStatus
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("decode font status: %v body=%s", err, body)
	}
	return status
}

func TestAppSettingsFontStatusUnavailable(t *testing.T) {
	f := newFixture(t)
	calls := 0
	f.service.SetFontLoader(func() (*canvas.FontFamily, pdfdoc.FontSpec, error) {
		calls++
		return nil, pdfdoc.FontSpec{}, errors.New("no font installed")
	})
	var first service.PDFFontStatus
	for i := 0; i < 2; i++ {
		resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/settings/font", nil, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("font status #%d = %d body=%s", i+1, resp.StatusCode, body)
		}
		status := decodeFontStatus(t, body)
		if i == 1 && status != first {
			t.Fatalf("second GET differs: first=%+v second=%+v", first, status)
		}
		first = status
	}
	if first.Available {
		t.Fatalf("available = true, want false: %+v", first)
	}
	if first.Source != "unavailable" || first.SourceLabel != "不可用" {
		t.Fatalf("source = %q/%q", first.Source, first.SourceLabel)
	}
	if first.Path != "" {
		t.Fatalf("path = %q, want empty", first.Path)
	}
	if !strings.Contains(first.Message, "no font installed") {
		t.Fatalf("message = %q", first.Message)
	}
	if !first.RestartRequired || first.ConfigKey != "pdf.font_path" || first.EnvVar != "TENGHSHOU_FONT" {
		t.Fatalf("static fields = %+v", first)
	}
	if first.DataFontsDir != filepath.Join(f.dataDir, "fonts") {
		t.Fatalf("data_fonts_dir = %q, want %q", first.DataFontsDir, filepath.Join(f.dataDir, "fonts"))
	}
	if first.ConfigFile != filepath.Join(f.dataDir, "config.json") {
		t.Fatalf("config_file = %q, want %q", first.ConfigFile, filepath.Join(f.dataDir, "config.json"))
	}
	if calls != 1 {
		t.Fatalf("font loader calls = %d, want 1", calls)
	}
	resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/settings/archive-reuse", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("archive-reuse = %d body=%s", resp.StatusCode, body)
	}
}

func TestAppSettingsFontStatusNilFamilyDoesNotPanic(t *testing.T) {
	f := newFixture(t)
	f.service.SetFontLoader(func() (*canvas.FontFamily, pdfdoc.FontSpec, error) {
		return nil, pdfdoc.FontSpec{Path: "/data/fonts/DemoCJK.ttf", Source: pdfdoc.FontSourceConfigured}, nil
	})
	resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/settings/font", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("font status = %d body=%s", resp.StatusCode, body)
	}
	status := decodeFontStatus(t, body)
	if !status.Available || status.Path != "/data/fonts/DemoCJK.ttf" {
		t.Fatalf("status = %+v", status)
	}
}

func TestAppSettingsFontStatusAvailable(t *testing.T) {
	f := newFixture(t)
	calls := 0
	f.service.SetFontLoader(func() (*canvas.FontFamily, pdfdoc.FontSpec, error) {
		calls++
		return canvas.NewFontFamily("stub"), pdfdoc.FontSpec{
			Path:   "/data/fonts/DemoCJK.ttf",
			Index:  2,
			Name:   "Demo CJK",
			Source: pdfdoc.FontSourceDataDir,
		}, nil
	})
	var first service.PDFFontStatus
	for i := 0; i < 2; i++ {
		resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/settings/font", nil, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("font status #%d = %d body=%s", i+1, resp.StatusCode, body)
		}
		status := decodeFontStatus(t, body)
		if i == 1 && status != first {
			t.Fatalf("second GET differs: first=%+v second=%+v", first, status)
		}
		first = status
	}
	if !first.Available || first.Source != "data_dir" || first.SourceLabel != "数据目录 fonts/" {
		t.Fatalf("status = %+v", first)
	}
	if first.Path != "/data/fonts/DemoCJK.ttf" || first.Name != "Demo CJK" || first.Index != 2 {
		t.Fatalf("spec fields = %+v", first)
	}
	if !strings.Contains(first.Message, "/data/fonts/DemoCJK.ttf") {
		t.Fatalf("message = %q", first.Message)
	}
	if calls != 1 {
		t.Fatalf("font loader calls = %d, want 1", calls)
	}
}

func TestSchemaPartyIncludesIsSelf(t *testing.T) {
	f := newFixture(t)
	resp, body := f.get(t, "/api/v1/schema", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("schema status = %d body=%s", resp.StatusCode, body)
	}
	var doc struct {
		Resources []struct {
			Name   string `json:"name"`
			Fields []struct {
				Name string `json:"name"`
				Type string `json:"type"`
			} `json:"fields"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	found := false
	for _, res := range doc.Resources {
		if res.Name != "party" {
			continue
		}
		for _, field := range res.Fields {
			if field.Name == "is_self" {
				if field.Type != "boolean" {
					t.Fatalf("is_self type = %q, want boolean", field.Type)
				}
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("party schema missing is_self boolean field: %s", body)
	}
}
