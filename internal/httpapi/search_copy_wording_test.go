package httpapi_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSearchCopyWordingPresent pins the four search-input copy anchors this
// fix introduces so a later refactor cannot drift back to 相对方-only wording.
func TestSearchCopyWordingPresent(t *testing.T) {
	checks := []struct {
		file string
		text string
	}{
		{"../../frontend/src/components/contracts/ContractSearchBar.vue", `placeholder="搜索编号 / 名称 / 租户/相对方 / 资产"`},
		{"../../frontend/src/components/contracts/ContractSearchBar.vue", `aria-label="搜索合同编号 / 名称 / 租户/相对方 / 资产"`},
		{"../../frontend/src/shell/GlobalSearchDialog.vue", `aria-label="搜索合同、租户/相对方、资产"`},
		{"../../frontend/src/shell/GlobalSearchDialog.vue", `placeholder="搜索合同号、租户/相对方名称或资产名"`},
	}
	for _, check := range checks {
		raw, err := os.ReadFile(check.file)
		if err != nil {
			t.Fatalf("read %s: %v", check.file, err)
		}
		if !strings.Contains(string(raw), check.text) {
			t.Errorf("%s must contain %q", check.file, check.text)
		}
	}
}

// TestSearchCopyWordingBoundary keeps the retired 相对方-only search prompts
// out of every user-facing frontend source and E2E spec.
func TestSearchCopyWordingBoundary(t *testing.T) {
	forbidden := []string{
		"搜索编号 / 名称 / 相对方 / 资产",
		"搜索合同编号 / 名称 / 相对方 / 资产",
		"搜索合同号、相对方名称或资产名",
		"搜索合同、相对方、资产",
	}
	files := frontendSourceFiles(t)
	specs, err := filepath.Glob("../../e2e/tests/*.spec.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) == 0 {
		t.Fatalf("../../e2e/tests has no spec files")
	}
	files = append(files, specs...)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		text := string(raw)
		for _, phrase := range forbidden {
			if strings.Contains(text, phrase) {
				t.Errorf("%s contains retired search copy %q", file, phrase)
			}
		}
	}
}
