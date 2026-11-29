//go:build windows

package doctopdf

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// userChoicePath is where Windows records the user's explicit "open with"
// choice. Explorer writes it when the user changes the .docx default program;
// the ProgId is the value named "ProgId".
const userChoicePath = `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.docx\UserChoice`

// defaultDocxApp resolves the system default .docx program through
// UserChoice → ProgId → CLSID → LocalServer32. Every failure degrades to an
// unknown classification with a readable reason instead of an error: the
// converter selection then falls back to the "唯一可用 / 待选择" rules.
func defaultDocxApp() DefaultApp {
	progID, err := userChoiceProgID()
	if err != nil {
		return DefaultApp{
			Kind:   DefaultAppUnknown,
			Name:   "未知",
			Detail: "读取系统默认 .docx 程序失败：" + err.Error(),
		}
	}
	serverCommand := ""
	if clsid, err := readDefaultValue(registry.CLASSES_ROOT, progID+`\CLSID`); err == nil {
		if command, err := readDefaultValue(registry.CLASSES_ROOT, `CLSID\`+clsid+`\LocalServer32`); err == nil {
			serverCommand = command
		}
	}
	return defaultAppFromRegistry(progID, serverCommand)
}

// userChoiceProgID reads the ProgId value of the .docx UserChoice key.
func userChoiceProgID() (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, userChoicePath, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	value, _, err := key.GetStringValue("ProgId")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(value), nil
}
