package doctopdf

import "strings"

// DefaultAppKind classifies the system default handler for .docx files.
type DefaultAppKind string

const (
	// DefaultAppWord means .docx opens with Microsoft Word.
	DefaultAppWord DefaultAppKind = "word"
	// DefaultAppWPS means .docx opens with WPS Office.
	DefaultAppWPS DefaultAppKind = "wps"
	// DefaultAppLibreOffice means .docx opens with LibreOffice.
	DefaultAppLibreOffice DefaultAppKind = "libreoffice"
	// DefaultAppUnknown covers unset, unrecognized, third-party and UWP
	// handlers.
	DefaultAppUnknown DefaultAppKind = "unknown"
)

// DefaultApp describes the program the operating system opens .docx files
// with. On Windows it is resolved from
// HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.docx\UserChoice
// → ProgId → CLSID → LocalServer32. Other platforms always report unknown.
type DefaultApp struct {
	Kind   DefaultAppKind `json:"kind"`
	Name   string         `json:"name"`
	ProgID string         `json:"prog_id,omitempty"`
	Path   string         `json:"path,omitempty"`
	Detail string         `json:"detail,omitempty"`
}

// DefaultDocxApp returns the system default program for .docx. The actual
// probe is platform-specific; only Windows resolves a real value.
func DefaultDocxApp() DefaultApp { return defaultDocxApp() }

// defaultAppFromRegistry classifies the raw UserChoice resolution. It is a
// pure function so the hijack/unknown cases are unit-testable without a real
// Windows registry: command may be quoted, unquoted with spaces, or carry
// trailing arguments (e.g. "…\WINWORD.EXE" /automation).
func defaultAppFromRegistry(progID, serverCommand string) DefaultApp {
	progID = strings.TrimSpace(progID)
	if progID == "" {
		return DefaultApp{
			Kind:   DefaultAppUnknown,
			Name:   "未知",
			Detail: "未设置 .docx 默认程序（UserChoice 没有 ProgId）",
		}
	}
	app := DefaultApp{ProgID: progID}
	if isAppXProgID(progID) {
		app.Kind = DefaultAppUnknown
		app.Name = "应用商店应用"
		app.Detail = "系统默认 .docx 程序是 UWP / AppX 应用（" + progID + "），不能用于模板转换"
		return app
	}
	exe := commandExecutable(serverCommand)
	app.Path = exe
	switch strings.ToLower(executableBase(exe)) {
	case "winword.exe":
		app.Kind, app.Name = DefaultAppWord, "Microsoft Word"
		return app
	case "wps.exe":
		app.Kind, app.Name = DefaultAppWPS, "WPS Office"
		return app
	case "soffice.exe", "soffice.bin":
		app.Kind, app.Name = DefaultAppLibreOffice, "LibreOffice"
		return app
	}
	app.Kind = DefaultAppUnknown
	app.Name = progID
	if exe != "" {
		app.Detail = "系统默认 .docx 程序不是 Word / WPS / LibreOffice（" + progID + "：" + exe + "）"
	} else {
		app.Detail = "系统默认 .docx 程序不是 Word / WPS / LibreOffice（" + progID + "）"
	}
	return app
}

// isAppXProgID reports whether the ProgId belongs to a UWP / AppX application.
// Packaged applications register ProgIds such as AppXq0fevzme2pys62n3e0fbqa7peapykr8v
// or an application user model id ending in "!App"; neither has a COM
// LocalServer32 that could drive a conversion.
func isAppXProgID(progID string) bool {
	lower := strings.ToLower(strings.TrimSpace(progID))
	return strings.HasPrefix(lower, "appx") || strings.Contains(lower, "!app")
}
