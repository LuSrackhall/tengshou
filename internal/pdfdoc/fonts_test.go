package pdfdoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFontSource(t *testing.T) {
	t.Setenv("TENGHSHOU_FONT", "")
	_, baseSpec, err := LoadFont(FontOptions{})
	if err != nil {
		t.Skipf("no CJK font available: %v", err)
	}

	t.Run("configured", func(t *testing.T) {
		t.Setenv("TENGHSHOU_FONT", "")
		_, spec, err := LoadFont(FontOptions{Path: baseSpec.Path})
		if err != nil {
			t.Fatalf("load explicit path: %v", err)
		}
		if spec.Source != FontSourceConfigured {
			t.Fatalf("source = %q, want %q", spec.Source, FontSourceConfigured)
		}
	})

	t.Run("data_dir", func(t *testing.T) {
		t.Setenv("TENGHSHOU_FONT", "")
		dir := t.TempDir()
		fontsDir := filepath.Join(dir, "fonts")
		if err := os.MkdirAll(fontsDir, 0o700); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(baseSpec.Path)
		if err != nil {
			t.Fatalf("read base font: %v", err)
		}
		ext := filepath.Ext(baseSpec.Path)
		if ext == "" {
			ext = ".ttf"
		}
		copyPath := filepath.Join(fontsDir, "copied"+strings.ToLower(ext))
		if err := os.WriteFile(copyPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		_, spec, err := LoadFont(FontOptions{DataFontsDir: dir})
		if err != nil {
			t.Fatalf("load data dir font: %v", err)
		}
		if spec.Source != FontSourceDataDir {
			t.Fatalf("source = %q, want %q", spec.Source, FontSourceDataDir)
		}
		if filepath.Clean(spec.Path) != filepath.Clean(copyPath) {
			t.Fatalf("spec.Path = %q, want %q", spec.Path, copyPath)
		}
	})

	t.Run("system", func(t *testing.T) {
		t.Setenv("TENGHSHOU_FONT", "")
		_, spec, err := LoadFont(FontOptions{})
		if err != nil {
			t.Skipf("no system CJK font available: %v", err)
		}
		if spec.Source != FontSourceSystem {
			t.Fatalf("source = %q, want %q", spec.Source, FontSourceSystem)
		}
	})

	t.Run("missing path fails", func(t *testing.T) {
		t.Setenv("TENGHSHOU_FONT", "")
		if _, _, err := LoadFont(FontOptions{Path: filepath.Join(t.TempDir(), "missing.ttf")}); err == nil {
			t.Fatal("missing explicit font path did not fail")
		}
	})
}
