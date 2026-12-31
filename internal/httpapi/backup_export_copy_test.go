package httpapi_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func contains(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}

// TestBackupExportLocatableInfo 是只读 tracked 源码的业务契约守卫（issue #265）。
// 本测试仅锁文案/helper/后端协议的字面量边界，不能替代 backup_test.go 的真实
// 导出运行时集成测试与 e2e/tools/backup-export-runtime.test.mjs 的真实源码
// 运行时断言。不读 dist、不依赖网络、端口或子进程。
func TestBackupExportLocatableInfo(t *testing.T) {
	readTracked := func(rel ...string) string {
		t.Helper()
		parts := append([]string{"..", ".."}, rel...)
		data, err := os.ReadFile(filepath.Join(parts...))
		if err != nil {
			t.Fatalf("读取 tracked 源码失败 %v：%v", rel, err)
		}
		return string(data)
	}
	requireContains := func(name, content, want string) {
		t.Helper()
		if !contains(content, want) {
			t.Errorf("%s 缺少业务契约字面量 %q", name, want)
		}
	}
	requireNotContains := func(name, content, unwanted string) {
		t.Helper()
		if contains(content, unwanted) {
			t.Errorf("%s 不应出现 %q", name, unwanted)
		}
	}

	download := readTracked("frontend", "src", "ui", "download.ts")
	requireContains("download.ts", download, "forceFallback ? fallbackName : file.filename || fallbackName")
	requireContains("download.ts", download, "): string {")
	requireContains("download.ts", download, "return filename;")

	view := readTracked("frontend", "src", "components", "data", "DataSecurityView.vue")
	requireContains("DataSecurityView.vue", view, "const filename = saveDownloadedFile(file, \"tengshou-backup.zip\")")
	requireContains("DataSecurityView.vue", view, "toast(`已下载 ${filename}；导出记录已写入变更记录`)")
	requireContains("DataSecurityView.vue", view, "lastExport.value = {")
	requireContains("DataSecurityView.vue", view, "size: file.blob.size,")
	requireContains("DataSecurityView.vue", view, "lastExport.value = null;")
	requireContains("DataSecurityView.vue", view, "id=\"lastBackupExport\"")
	requireContains("DataSecurityView.vue", view, "{{ lastExport.filename }}")
	requireContains("DataSecurityView.vue", view, "fmtDate(lastExport.exportedAt)")
	requireContains("DataSecurityView.vue", view, "humanSize(lastExport.size)")
	requireContains("DataSecurityView.vue", view, "已保存到浏览器默认下载目录；恢复时请选择该 .zip 文件")
	requireNotContains("DataSecurityView.vue", view, "C:\\")
	requireNotContains("DataSecurityView.vue", view, "/Users/")
	requireNotContains("DataSecurityView.vue", view, "完整备份包已开始下载")

	service := readTracked("internal", "service", "backup.go")
	requireContains("backup.go", service, "导出完整备份包（%s）：%d 个文件，%s，数据库 schema v%d")
	requireContains("backup.go", service, "manifest.ID, len(manifest.Files), humanSize(manifest.TotalSize()), manifest.SchemaVersion")

	api := readTracked("internal", "httpapi", "backupapi.go")
	requireContains("backupapi.go", api, "Content-Disposition")
	requireContains("backupapi.go", api, "tengshou-backup-")
	requireContains("backupapi.go", api, "defer os.Remove(path)")
}
