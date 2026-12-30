package httpapi_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// oldSealHint 是 issue #245 之前公章页首屏直接暴露实现细节的旧说明原句。
// 它与 frontend/scripts/check-seal-dist-copy.mjs 中的同名字面量保持一致。
const oldSealHint = "记录文件路径与 SHA-256 摘要，不塞进数据库单元格。可关联到单位与多份合同；模板中的盖章占位决定它在 PDF 中的位置与大小。"

const sealViewSourcePath = "../../frontend/src/components/seals/SealsView.vue"

// readSealViewSource 只读取 tracked 的前端源码，不读取 dist 构建产物：
// CI blocking 的 test job 不安装 node、不构建前端，干净 checkout 下 dist
// 只有 .keep。dist 与源码同步由 frontend job 的 check-seal-dist-copy.mjs 断言。
func readSealViewSource(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(sealViewSourcePath)
	if err != nil {
		t.Fatalf("read %s: %v", sealViewSourcePath, err)
	}
	return string(raw)
}

// extractSealParagraphText 提取 <p … id="<id>" …>…</p> 的内部文本，并断言
// 恰好命中一次，避免未来复制出多个同名元素时静默放过。
func extractSealParagraphText(t *testing.T, source, id string) string {
	t.Helper()
	pattern := regexp.MustCompile(`(?s)<p[^>]*id="` + regexp.QuoteMeta(id) + `"[^>]*>(.*?)</p>`)
	matches := pattern.FindAllStringSubmatch(source, -1)
	if len(matches) != 1 {
		t.Fatalf("expected exactly one <p id=%q>, got %d", id, len(matches))
	}
	return matches[0][1]
}

// TestSealHintCopyStaysBusinessFacing 守护 issue #245 的公章页文案边界：
// 首屏说明保持业务化主流程指引，实现术语只存在于默认收起的高级说明里，
// 旧技术化原句不再出现。
func TestSealHintCopyStaysBusinessFacing(t *testing.T) {
	source := readSealViewSource(t)

	// 1. 首屏 hint 边界：不含实现/跨模块术语，保留业务动作语义。
	hint := extractSealParagraphText(t, source, "sealHint")
	for _, forbidden := range []string{"SHA-256", "sha256", "数据库", "文件路径", "盖章占位"} {
		if strings.Contains(hint, forbidden) {
			t.Errorf("sealHint must not mention implementation term %q: %q", forbidden, hint)
		}
	}
	for _, token := range []string{"上传", "公章图片", "关联单位", "模板"} {
		if !strings.Contains(hint, token) {
			t.Errorf("sealHint must keep business wording %q: %q", token, hint)
		}
	}

	// 2. 默认可见文本边界：剥离折叠的高级说明后，剩余源码不含实现短语。
	//    不把小写 sha256 列为整文件禁词：卡片模板里的 seal.sha256 绑定合法。
	detailsPattern := regexp.MustCompile(`(?s)<details[^>]*id="sealAdvanced"[^>]*>(.*?)</details>`)
	detailsMatches := detailsPattern.FindAllStringSubmatch(source, -1)
	if len(detailsMatches) != 1 {
		t.Fatalf("expected exactly one #sealAdvanced <details> block, got %d", len(detailsMatches))
	}
	visibleSource := detailsPattern.ReplaceAllString(source, "")
	for _, forbidden := range []string{"SHA-256 摘要", "不塞进数据库单元格", "文件路径", "盖章占位"} {
		if strings.Contains(visibleSource, forbidden) {
			t.Errorf("default-visible SealsView.vue text must not mention %q", forbidden)
		}
	}

	// 3. 高级说明默认收起且不丢信息。
	startTagPattern := regexp.MustCompile(`<details[^>]*id="sealAdvanced"[^>]*>`)
	startTags := startTagPattern.FindAllString(source, -1)
	if len(startTags) != 1 {
		t.Fatalf("expected exactly one #sealAdvanced <details> start tag, got %d", len(startTags))
	}
	openAttribute := regexp.MustCompile(`\sopen(?:\s|=|>|/)`)
	if openAttribute.MatchString(startTags[0]) {
		t.Errorf("#sealAdvanced must be collapsed by default (no open attribute): %s", startTags[0])
	}
	detailsInner := detailsMatches[0][1]
	for _, want := range []string{"文件路径", "SHA-256", "数据库", "<summary>", "高级说明"} {
		if !strings.Contains(detailsInner, want) {
			t.Errorf("#sealAdvanced must keep %q, got: %s", want, detailsInner)
		}
	}
	if strings.Contains(detailsInner, oldSealHint) {
		t.Errorf("#sealAdvanced must not restore the old seal hint sentence")
	}

	// 4. 旧原句消失。
	if strings.Contains(source, oldSealHint) {
		t.Errorf("SealsView.vue must not contain the old seal hint: %q", oldSealHint)
	}
}
