//go:build !windows

package doctopdf

import "runtime"

// defaultDocxApp reports unknown outside Windows: only Windows has the
// .docx UserChoice registry that the product follows. macOS / Linux keep
// their existing single LibreOffice path.
func defaultDocxApp() DefaultApp {
	return DefaultApp{
		Kind:   DefaultAppUnknown,
		Name:   "未知",
		Detail: "仅 Windows 跟随系统默认 .docx 程序；当前系统 " + runtime.GOOS,
	}
}
