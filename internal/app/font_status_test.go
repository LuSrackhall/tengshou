package app_test

import (
	"path/filepath"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/app"
	"github.com/LuSrackhall/tengshou/internal/pdfdoc"
)

func TestAppOpenPDFFontStatusMatchesGenerator(t *testing.T) {
	t.Setenv("TENGHSHOU_FONT", "")
	_, baseSpec, err := pdfdoc.LoadFont(pdfdoc.FontOptions{})
	if err != nil {
		t.Skipf("no CJK font available: %v", err)
	}

	t.Run("matches generator", func(t *testing.T) {
		t.Setenv("TENGHSHOU_FONT", baseSpec.Path)
		a, err := app.Open(t.TempDir())
		if err != nil {
			t.Fatalf("app.Open: %v", err)
		}
		defer a.Close()
		gen, err := a.Generator()
		if err != nil {
			t.Fatalf("generator: %v", err)
		}
		status := a.Service.PDFFontStatus()
		if !status.Available {
			t.Fatalf("status unavailable: %+v", status)
		}
		if status.Path != gen.Spec.Path || status.Source != gen.Spec.Source {
			t.Fatalf("status = %+v, generator spec = %+v", status, gen.Spec)
		}
		if status.Source != pdfdoc.FontSourceConfigured {
			t.Fatalf("source = %q, want %q", status.Source, pdfdoc.FontSourceConfigured)
		}
	})

	t.Run("missing font", func(t *testing.T) {
		t.Setenv("TENGHSHOU_FONT", filepath.Join(t.TempDir(), "missing.ttf"))
		a, err := app.Open(t.TempDir())
		if err != nil {
			t.Fatalf("app.Open: %v", err)
		}
		defer a.Close()
		status := a.Service.PDFFontStatus()
		if status.Available || status.Source != "unavailable" {
			t.Fatalf("status = %+v, want unavailable", status)
		}
	})
}
