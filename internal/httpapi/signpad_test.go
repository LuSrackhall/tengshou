package httpapi_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestHandwritingCanvasEntryPoints pins the phone handwriting surface to the
// two pages that actually capture ink. Both pages must load the shared
// signature pad from /assets/sign-pad.js instead of carrying their own drawing
// code: te-gg004 shipped the fullscreen pen only on the signing page, and the
// enrollment page silently kept the old inline pad until this scan existed.
func TestHandwritingCanvasEntryPoints(t *testing.T) {
	const root = "../.."
	var pages []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", "worktrees", "dist", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".html" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Contains(raw, []byte("<canvas")) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		pages = append(pages, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("scan handwriting canvas entry points: %v", err)
	}
	sort.Strings(pages)
	want := []string{
		"internal/httpapi/web/enroll.html",
		"internal/httpapi/web/sign.html",
	}
	if len(pages) != len(want) || pages[0] != want[0] || pages[1] != want[1] {
		t.Fatalf("handwriting canvas entry points = %v, want exactly %v", pages, want)
	}

	for _, page := range want {
		raw, err := os.ReadFile(filepath.Join(root, page))
		if err != nil {
			t.Fatalf("read %s: %v", page, err)
		}
		for _, marker := range []string{
			`src="/assets/sign-pad.js"`, `href="/assets/sign-pad.css"`, "TengshouSignaturePad.mount",
		} {
			if !bytes.Contains(raw, []byte(marker)) {
				t.Errorf("%s must reference the shared signature pad via %q", page, marker)
			}
		}
		// 页面不得复制绘制实现：笔锋、DPR 采集与 PNG 导出只能出现在共享资产里。
		for _, duplicated := range []string{
			"getCoalescedEvents", "quadraticCurveTo", "setPointerCapture", "devicePixelRatio", "toDataURL",
		} {
			if bytes.Contains(raw, []byte(duplicated)) {
				t.Errorf("%s duplicates signature pad implementation marker %q; keep it in web/shared/signature-pad.js", page, duplicated)
			}
		}
	}
}
