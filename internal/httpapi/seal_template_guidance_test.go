package httpapi_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// readSealGuidanceSource 只读取 tracked 的前端源码（相对 internal/httpapi
// 包工作目录），不读取被 .gitignore 忽略的 dist 构建产物：CI blocking 的
// test job 不安装 node、不构建前端，干净 checkout 下 dist 只有 .keep。
// dist 与源码同步由 frontend job 的 check-seal-dist-copy.mjs 断言。
func readSealGuidanceSource(t *testing.T, relPath string) string {
	t.Helper()
	raw, err := os.ReadFile(relPath)
	if err != nil {
		t.Fatalf("读取前端源码 %s 失败：%v", relPath, err)
	}
	return string(raw)
}

// extractSealGuidanceButtonText 提取 <button … id="<id>" …>…</button> 的内部
// 文本，并断言恰好命中一次，避免未来复制出多个同名按钮时静默放过。
func extractSealGuidanceButtonText(t *testing.T, source, id string) string {
	t.Helper()
	pattern := regexp.MustCompile(`(?s)<button[^>]*id="` + regexp.QuoteMeta(id) + `"[^>]*>(.*?)</button>`)
	matches := pattern.FindAllStringSubmatch(source, -1)
	if len(matches) != 1 {
		t.Fatalf("期望 id=%q 的 <button> 恰好命中 1 次，实际 %d 次", id, len(matches))
	}
	return strings.TrimSpace(matches[0][1])
}

// TestSealTemplateGuidanceEntrypoints 守护 issue #246 的「公章 ↔ 模板 ↔ 标定」
// 双向引导入口：三处入口的稳定锚点、点击接线、跳转目标、业务文案与 toast
// 新文案在 blocking test job 中都有自动防回退。
func TestSealTemplateGuidanceEntrypoints(t *testing.T) {
	t.Run("公章页下一步入口进入模板页", func(t *testing.T) {
		source := readSealViewSource(t)
		for _, anchor := range []string{
			`id="sealNextTemplatesBtn"`,
			`data-seal-next="templates"`,
			`@click="goTemplates"`,
			`switchTab("templates")`,
			`"../../shell/tabs"`,
		} {
			if !strings.Contains(source, anchor) {
				t.Errorf("SealsView.vue 缺少公章页下一步入口锚点 %q（入口、点击接线或 switchTab 目标缺失）", anchor)
			}
		}

		buttonText := extractSealGuidanceButtonText(t, source, "sealNextTemplatesBtn")
		for _, token := range []string{"下一步", "模板", "盖章位置"} {
			if !strings.Contains(buttonText, token) {
				t.Errorf("公章页下一步按钮文案应含业务词 %q，实际 %q", token, buttonText)
			}
		}
		for _, forbidden := range []string{"盖章占位", "SHA-256", "sha256", "数据库", "文件路径", "电子签章", "法定认证", "电子认证", "电子公章"} {
			if strings.Contains(buttonText, forbidden) {
				t.Errorf("公章页下一步按钮文案不得含禁用词 %q，实际 %q", forbidden, buttonText)
			}
		}
	})

	t.Run("模板页空态引导补公章入口", func(t *testing.T) {
		source := readSealGuidanceSource(t, "../../frontend/src/components/templates/TemplatesView.vue")
		for _, anchor := range []string{
			`id="templateEmptyGoSealsBtn"`,
			`data-template-empty-action="seals"`,
			`@click="goSeals"`,
			`switchTab("seals")`,
			"先上传公章图片",
		} {
			if !strings.Contains(source, anchor) {
				t.Errorf("TemplatesView.vue 缺少模板页空态公章入口锚点 %q（入口、点击接线、switchTab 目标或顺序说明缺失）", anchor)
			}
		}

		buttonText := extractSealGuidanceButtonText(t, source, "templateEmptyGoSealsBtn")
		if !strings.Contains(buttonText, "公章") {
			t.Errorf("模板页空态公章入口按钮文案应含「公章」，实际 %q", buttonText)
		}
		for _, existing := range []string{`id="templateEmptyGoPartiesBtn"`, `id="templateEmptyImportBtn"`} {
			if !strings.Contains(source, existing) {
				t.Errorf("TemplatesView.vue 既有入口 %q 不得被删除", existing)
			}
		}
	})

	t.Run("标定编辑器无公章图片时的去公章页入口", func(t *testing.T) {
		sidebar := readSealGuidanceSource(t, "../../frontend/src/components/templates/EditorSidebar.vue")
		for _, anchor := range []string{`id="tplGoUploadSealBtn"`, "go-seals"} {
			if !strings.Contains(sidebar, anchor) {
				t.Errorf("EditorSidebar.vue 缺少标定编辑器公章入口锚点 %q", anchor)
			}
		}
		buttonText := extractSealGuidanceButtonText(t, sidebar, "tplGoUploadSealBtn")
		for _, token := range []string{"上传", "公章"} {
			if !strings.Contains(buttonText, token) {
				t.Errorf("标定编辑器公章入口按钮文案应含 %q，实际 %q", token, buttonText)
			}
		}

		editor := readSealGuidanceSource(t, "../../frontend/src/components/templates/TemplateEditor.vue")
		if !strings.Contains(editor, `@go-seals="gotoSeals"`) {
			t.Errorf(`TemplateEditor.vue 缺少 go-seals 事件接线 @go-seals="gotoSeals"`)
		}

		composable := readSealGuidanceSource(t, "../../frontend/src/components/templates/useTemplateEditor.ts")
		for _, anchor := range []string{`switchTab("seals")`, "还有未保存的标定"} {
			if !strings.Contains(composable, anchor) {
				t.Errorf("useTemplateEditor.ts 缺少 gotoSeals 锚点 %q", anchor)
			}
		}
	})

	t.Run("导入公章成功 toast 带下一步提示", func(t *testing.T) {
		source := readSealGuidanceSource(t, "../../frontend/src/components/seals/SealImportModal.vue")
		if !strings.Contains(source, `toast("公章图片已导入，下一步可到「模板」标定盖章位置")`) {
			t.Errorf("SealImportModal.vue 导入成功 toast 应保留「公章图片已导入」并带「下一步」提示，实际未命中完整新文案")
		}
	})
}
