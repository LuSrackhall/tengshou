package httpapi_test

import (
	"os"
	"regexp"
	"testing"
)

// contractDetailModalSourcePath 是合同只读详情视图（issue #261）的 tracked
// 源码；只读源码、不读 .gitignore 忽略的 dist，CI blocking 的 test job 在
// 干净 clone 下可运行。
const contractDetailModalSourcePath = "../../frontend/src/components/contracts/ContractDetailModal.vue"

// TestContractDetailTerminationReasonUsesLabel 守护 issue #273（PR-272-M1）：
// 只读详情的「终止原因」必须经 ui/format 的 terminationReasonLabel 转成中文
// 标签，不得直接渲染后端存储枚举值（early/void/renewal/other），并保留
// v-if="summary.display.termination_reason" 空值守卫。
func TestContractDetailTerminationReasonUsesLabel(t *testing.T) {
	raw, err := os.ReadFile(contractDetailModalSourcePath)
	if err != nil {
		t.Fatalf("read %s: %v", contractDetailModalSourcePath, err)
	}
	source := string(raw)

	importPattern := regexp.MustCompile(`(?s)import\s*\{[^}]*\bterminationReasonLabel\b[^}]*\}\s*from\s*"\.\./\.\./ui/format"`)
	if !importPattern.MatchString(source) {
		t.Errorf("%s must import terminationReasonLabel from ../../ui/format", contractDetailModalSourcePath)
	}

	labelSpanPattern := regexp.MustCompile(`<span[^>]*v-if="summary\.display\.termination_reason"[^>]*>\s*终止原因：\s*\{\{\s*terminationReasonLabel\(\s*summary\.display\.termination_reason\s*\)\s*\}\}\s*</span>`)
	if !labelSpanPattern.MatchString(source) {
		t.Errorf("%s must render 终止原因 with terminationReasonLabel(summary.display.termination_reason) inside the v-if guard", contractDetailModalSourcePath)
	}

	rawEnumPattern := regexp.MustCompile(`终止原因：\s*\{\{\s*summary\.display\.termination_reason\s*\}\}`)
	if rawEnumPattern.MatchString(source) {
		t.Errorf("%s must not render the raw termination_reason enum value", contractDetailModalSourcePath)
	}
}
