package httpapi_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readTrackedSource(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

// TestContractSignedMonthWiring 是 issue #262 的 blocking 源码守护：只读 tracked
// 源码（不读 gitignore 的 dist），只在目标文件内做窄范围断言，不全局禁词扫
// frontend/src 或 e2e/tests/*.spec.ts。
func TestContractSignedMonthWiring(t *testing.T) {
	t.Run("handlers.go filter 解析 signed_month", func(t *testing.T) {
		source := readTrackedSource(t, "../../internal/httpapi/handlers.go")
		pattern := regexp.MustCompile(`SignedMonth:\s*normalizeSignedMonthParam\(`)
		if !pattern.MatchString(source) {
			t.Errorf("internal/httpapi/handlers.go filter must parse signed_month via normalizeSignedMonthParam")
		}
	})

	t.Run("reader.go 区间条件且 q 块不含 signed_on", func(t *testing.T) {
		source := readTrackedSource(t, "../../internal/store/reader.go")
		if !strings.Contains(source, "f.SignedMonth") {
			t.Errorf("internal/store/reader.go ListContracts must read f.SignedMonth")
		}
		if !strings.Contains(source, "signed_on >= ? AND signed_on < ?") {
			t.Errorf("internal/store/reader.go ListContracts must add signed_on half-open range condition")
		}
		qBlock := regexp.MustCompile(`(?s)if q := strings\.TrimSpace\(f\.Query\); q != "" \{(.*?)\n\t\}`)
		match := qBlock.FindStringSubmatch(source)
		if match == nil {
			t.Fatalf("internal/store/reader.go q block not found")
		}
		if strings.Contains(match[1], "signed_on") {
			t.Errorf("internal/store/reader.go q block must not match signed_on")
		}
	})

	t.Run("requests.ts 两个查询类型含 signed_month", func(t *testing.T) {
		source := readTrackedSource(t, "../../frontend/src/api/types/requests.ts")
		for _, typeName := range []string{"ContractsQuery", "ExcelLedgerQuery"} {
			pattern := regexp.MustCompile(`(?s)export type ` + typeName + ` = .*?\n\};`)
			match := pattern.FindString(source)
			if match == "" {
				t.Fatalf("requests.ts type %s not found", typeName)
			}
			if !strings.Contains(match, "signed_month?: string") {
				t.Errorf("requests.ts type %s must declare signed_month?: string", typeName)
			}
		}
	})

	t.Run("ContractsView.vue 控件文案与位置锚点", func(t *testing.T) {
		source := readTrackedSource(t, "../../frontend/src/components/contracts/ContractsView.vue")
		for _, literal := range []string{
			`id="signedMonthFilter"`,
			`aria-label="签订月份"`,
			"签订月份：",
			"signed_month",
			"clear-signed-month-filter",
		} {
			if !strings.Contains(source, literal) {
				t.Errorf("ContractsView.vue missing %q", literal)
			}
		}
		selectPattern := regexp.MustCompile(`(?s)<select[^>]*id="signedMonthFilter"[^>]*>.*?</select>`)
		selectBlock := selectPattern.FindString(source)
		if selectBlock == "" {
			t.Fatalf("ContractsView.vue signedMonthFilter select block not found")
		}
		if !strings.Contains(selectBlock, `<option value="">`) {
			t.Errorf("ContractsView.vue signedMonthFilter select must contain <option value=\"\">")
		}
		if !strings.Contains(selectBlock, "全部月份") {
			t.Errorf("ContractsView.vue signedMonthFilter select must contain 全部月份")
		}

		// 位置锚点用源码实际字面量（不得用带 # 的 CSS 选择器简写）。
		statusIdx := strings.Index(source, `id="statusFilter"`)
		signedMonthIdx := strings.Index(source, `id="signedMonthFilter"`)
		spacerIdx := strings.Index(source, `<span class="spacer">`)
		exportIdx := strings.Index(source, `id="exportLedgerBtn"`)
		if statusIdx < 0 || signedMonthIdx < 0 || spacerIdx < 0 || exportIdx < 0 {
			t.Fatalf("缺少锚点字面量: status=%d signedMonth=%d spacer=%d export=%d", statusIdx, signedMonthIdx, spacerIdx, exportIdx)
		}
		if !(statusIdx < signedMonthIdx && signedMonthIdx < spacerIdx && signedMonthIdx < exportIdx) {
			t.Errorf("signedMonthFilter 位置错误: status=%d signedMonth=%d spacer=%d export=%d", statusIdx, signedMonthIdx, spacerIdx, exportIdx)
		}
	})

	t.Run("ContractLedgerTable.vue 筛选摘要与空态出口", func(t *testing.T) {
		source := readTrackedSource(t, "../../frontend/src/components/contracts/ContractLedgerTable.vue")
		for _, literal := range []string{
			"signedMonthFilter",
			"签订月份：",
			`id="contractEmptyClearSignedMonthBtn"`,
			"清空签订月份筛选",
			"emit('clear-signed-month-filter')",
		} {
			if !strings.Contains(source, literal) {
				t.Errorf("ContractLedgerTable.vue missing %q", literal)
			}
		}
		if !strings.Contains(source, "hasAnyContracts && (yearFilter || statusFilterLabel || signedMonthFilter)") {
			t.Errorf("ContractLedgerTable.vue filter empty state must include signedMonthFilter")
		}
		searchPattern := regexp.MustCompile(`(?s)<td[^>]*data-contract-empty="search"[^>]*>.*?</td>`)
		searchBlock := searchPattern.FindString(source)
		if searchBlock == "" {
			t.Fatalf("ContractLedgerTable.vue search empty state block not found")
		}
		if strings.Contains(searchBlock, `id="contractEmptyClearSignedMonthBtn"`) {
			t.Errorf("ContractLedgerTable.vue search empty state must not contain contractEmptyClearSignedMonthBtn")
		}
		filterPattern := regexp.MustCompile(`(?s)<td[^>]*data-contract-empty="filter"[^>]*>.*?</td>`)
		filterBlock := filterPattern.FindString(source)
		if filterBlock == "" {
			t.Fatalf("ContractLedgerTable.vue filter empty state block not found")
		}
		if !strings.Contains(filterBlock, `id="contractEmptyClearSignedMonthBtn"`) {
			t.Errorf("ContractLedgerTable.vue filter empty state must contain contractEmptyClearSignedMonthBtn")
		}
	})

	t.Run("文档同步 signed_month 口径", func(t *testing.T) {
		for _, path := range []string{"../../docs/api.md", "../../docs/b2-data.md"} {
			source := readTrackedSource(t, path)
			if !strings.Contains(source, "signed_month") {
				t.Errorf("%s must document signed_month", path)
			}
			if !strings.Contains(source, "YYYY-MM") && !strings.Contains(source, "2026-11") {
				t.Errorf("%s must document YYYY-MM (or 2026-11) example", path)
			}
		}
	})

	t.Run("ContractSearchBar.vue 原搜索文案不变", func(t *testing.T) {
		source := readTrackedSource(t, "../../frontend/src/components/contracts/ContractSearchBar.vue")
		if !strings.Contains(source, `placeholder="搜索编号 / 名称 / 租户/相对方 / 资产"`) {
			t.Errorf("ContractSearchBar.vue placeholder changed")
		}
		if !strings.Contains(source, `aria-label="搜索合同编号 / 名称 / 租户/相对方 / 资产"`) {
			t.Errorf("ContractSearchBar.vue aria-label changed")
		}
	})
}
