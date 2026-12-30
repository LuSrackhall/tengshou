package httpapi_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// oldLedgerColumnsHint 是 issue #164 之前台账列设置弹窗的旧说明片段：只说
// 「不影响」，没有点明「导出台账」按全部字段导出。
const oldLedgerColumnsHint = "不影响合同表单、模板与 Excel 导出"

// ledgerColumnsClarifiedClause 是弹窗说明与业务教程 note 共用的明确口径，
// 两处必须逐字一致。
const ledgerColumnsClarifiedClause = "仅影响台账页面显示；合同表单、模板与「导出台账」（导出全部字段）均不受勾选影响"

const ledgerColumnsDialogPath = "../../frontend/src/components/contracts/LedgerColumnsDialog.vue"
const businessTutorialCopyPath = "../../e2e/tests/support/business-tutorial-copy.ts"

// extractLedgerColumnsHint 提取 <p id="ledgerColumnsHint" …>…</p> 的内部文本，
// 并断言恰好命中一次，避免复制出多个同名元素时静默放过。
func extractLedgerColumnsHint(t *testing.T, source string) string {
	t.Helper()
	pattern := regexp.MustCompile(`(?s)<p[^>]*id="ledgerColumnsHint"[^>]*>(.*?)</p>`)
	matches := pattern.FindAllStringSubmatch(source, -1)
	if len(matches) != 1 {
		t.Fatalf("expected exactly one <p id=\"ledgerColumnsHint\">, got %d", len(matches))
	}
	return matches[0][1]
}

// TestLedgerColumnsHintCopyIsExplicit 守护 issue #164 的台账列设置弹窗说明：
// 必须同时回答「仅影响台账页面显示」与「导出台账导出全部字段」，旧模糊原句
// 不再出现。
func TestLedgerColumnsHintCopyIsExplicit(t *testing.T) {
	raw, err := os.ReadFile(ledgerColumnsDialogPath)
	if err != nil {
		t.Fatalf("read %s: %v", ledgerColumnsDialogPath, err)
	}
	hint := extractLedgerColumnsHint(t, string(raw))
	if !strings.Contains(hint, ledgerColumnsClarifiedClause) {
		t.Errorf("ledger columns hint must contain %q: %q", ledgerColumnsClarifiedClause, hint)
	}
	if strings.Contains(hint, oldLedgerColumnsHint) {
		t.Errorf("ledger columns hint must not keep the old vague sentence %q", oldLedgerColumnsHint)
	}
}

// TestBusinessTutorialLedgerColumnsCopyMatchesHint 守护业务教程列设置 note
// 与弹窗同一口径，并保留「恢复默认」说明。正向断言按行钉住 note 那一条
// 文案：该行须同时含列设置 note 前缀、共享口径子句与「恢复默认」说明，
// 共享子句被挪出 note 或从 note 删除即失败，不接受文件其它位置残留。
func TestBusinessTutorialLedgerColumnsCopyMatchesHint(t *testing.T) {
	raw, err := os.ReadFile(businessTutorialCopyPath)
	if err != nil {
		t.Fatalf("read %s: %v", businessTutorialCopyPath, err)
	}
	copyText := string(raw)
	noteLine := ""
	for _, line := range strings.Split(copyText, "\n") {
		if strings.Contains(line, "列设置里的勾选只保存在本机浏览器") {
			noteLine = strings.TrimSpace(line)
			break
		}
	}
	if noteLine == "" {
		t.Fatalf("business tutorial copy has no ledger columns note line")
	}
	for _, token := range []string{ledgerColumnsClarifiedClause, "点「恢复默认」回到关键列"} {
		if !strings.Contains(noteLine, token) {
			t.Errorf("business tutorial ledger columns note line must contain %q: %q", token, noteLine)
		}
	}
	if strings.Contains(copyText, oldLedgerColumnsHint) {
		t.Errorf("business tutorial copy must not keep the old vague sentence %q", oldLedgerColumnsHint)
	}
}

// TestLedgerColumnsOldCopyBoundary 确保旧模糊原句不再出现在用户可见前端源码
// 与 E2E 源码中；只读 tracked 源码，不读被 .gitignore 忽略的 dist。
func TestLedgerColumnsOldCopyBoundary(t *testing.T) {
	files := frontendSourceFiles(t)
	specs, err := filepath.Glob("../../e2e/tests/*.spec.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) == 0 {
		t.Fatalf("../../e2e/tests has no spec files")
	}
	files = append(files, specs...)
	support, err := filepath.Glob("../../e2e/tests/support/*.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(support) == 0 {
		t.Fatalf("../../e2e/tests/support has no TS files")
	}
	files = append(files, support...)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if strings.Contains(string(raw), oldLedgerColumnsHint) {
			t.Errorf("%s contains retired ledger columns copy %q", file, oldLedgerColumnsHint)
		}
	}
}
