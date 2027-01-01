package httpapi_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFieldAppliesToHelpCopyMatchesOptions 钉住「适用资产类型」下拉选项与
// 帮助文案口径一致（issue #259），防止说明回退到下拉中不存在的「留空」术语。
func TestFieldAppliesToHelpCopyMatchesOptions(t *testing.T) {
	const modal = "../../frontend/src/components/fields/FieldFormModal.vue"
	raw, err := os.ReadFile(modal)
	if err != nil {
		t.Fatalf("read %s: %v", modal, err)
	}
	text := string(raw)
	required := []string{
		`<option value="">全部类型</option>`,
		`<option value="house">房产</option>`,
		`<span class="help">选择「全部类型」即不限定资产类型；「房产」专属字段只在房产表单出现。</span>`,
	}
	for _, phrase := range required {
		if !strings.Contains(text, phrase) {
			t.Errorf("%s must contain %q", modal, phrase)
		}
	}
	forbiddenFrontend := []string{"留空表示所有资产类型", "留空表示"}
	// E2E spec 自带 not.toContainText("留空表示") 负向断言，只禁完整旧句以免自伤。
	forbiddenSpec := []string{"留空表示所有资产类型"}
	frontendFiles := frontendSourceFiles(t)
	for _, phrase := range forbiddenFrontend {
		for _, file := range frontendFiles {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("read %s: %v", file, err)
			}
			if strings.Contains(string(data), phrase) {
				t.Errorf("%s contains retired applies-to copy %q", file, phrase)
			}
		}
	}
	specs, err := filepath.Glob("../../e2e/tests/*.spec.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) == 0 {
		t.Fatal("../../e2e/tests has no spec files")
	}
	for _, file := range specs {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, phrase := range forbiddenSpec {
			if strings.Contains(string(data), phrase) {
				t.Errorf("%s contains retired applies-to copy %q", file, phrase)
			}
		}
	}
}
