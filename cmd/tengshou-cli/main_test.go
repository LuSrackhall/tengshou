package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/app"
	"github.com/LuSrackhall/tengshou/internal/demo"
	"github.com/LuSrackhall/tengshou/internal/model"
)

func TestRunRejectsMissingAndUnknownSubcommand(t *testing.T) {
	if err := run(nil); err == nil || !strings.Contains(err.Error(), "缺少子命令") {
		t.Fatalf("run(nil) error = %v, want 缺少子命令", err)
	}
	if err := run([]string{"unknown-subcommand"}); err == nil {
		t.Fatal("run(unknown-subcommand) should return an error")
	} else if !strings.Contains(err.Error(), "未知子命令") {
		t.Fatalf("run(unknown-subcommand) error = %v, want 未知子命令", err)
	}
}

func TestRunDemoResetRebuildsSignedStateDir(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"demo", "--data-dir", dir}); err != nil {
		t.Fatalf("first demo: %v", err)
	}
	appDir, err := app.Open(dir)
	if err != nil {
		t.Fatalf("open demo app: %v", err)
	}
	contracts, err := appDir.Service.ListContracts(context.Background(), model.ListFilter{Limit: 10})
	appDir.Close()
	if err != nil || contracts.Total != 2 {
		t.Fatalf("seeded contracts = %d, err = %v", contracts.Total, err)
	}
	// A resumed demo state re-seeds cleanly; --reset gives a fresh demo dataset.
	if err := run([]string{"demo", "--data-dir", dir}); err != nil {
		t.Fatalf("demo re-seed: %v", err)
	}
	if err := run([]string{"demo", "--data-dir", dir, "--reset"}); err != nil {
		t.Fatalf("demo --reset: %v", err)
	}
	appDir, err = app.Open(dir)
	if err != nil {
		t.Fatalf("open reset app: %v", err)
	}
	defer appDir.Close()
	contracts, err = appDir.Service.ListContracts(context.Background(), model.ListFilter{Limit: 10})
	if err != nil || contracts.Total != 2 {
		t.Fatalf("reset contracts = %d, err = %v", contracts.Total, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "journal.md")); err == nil {
		t.Fatal("demo --reset should not create journal.md")
	}
	outputs, err := os.ReadDir(filepath.Join(dir, "outputs"))
	if err != nil || len(outputs) != 1 {
		t.Fatalf("reset outputs = %v, err = %v", outputs, err)
	}
	if err := demo.ResetDataDir(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("ResetDataDir on a non-demo dir should fail")
	}
}
