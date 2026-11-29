package doctopdf

import (
	"context"
	"fmt"
	"runtime"
	"strings"
)

// Word converts .docx with a locally installed Microsoft Word via COM
// automation in Windows PowerShell. No cgo is involved: PowerShell is the
// bridge, so this file compiles everywhere and is simply unavailable off
// Windows. Word's export preserves the document exactly as the user sees it.
type Word struct {
	// PowerShell overrides the executable used to run the COM script.
	PowerShell string
}

// NewWord returns the Microsoft Word converter.
func NewWord() *Word { return &Word{} }

// Name implements Converter.
func (w *Word) Name() string { return "word" }

// Label implements Converter.
func (w *Word) Label() string { return "Microsoft Word" }

// Hint implements Converter.
func (w *Word) Hint() string {
	return "Windows 上安装 Microsoft Word 桌面版时，导出效果与 Word 中完全一致"
}

// Available implements Converter. PowerShell alone does not prove Word is
// installed: when WPS Office is the default office suite it hijacks the
// Word.Application ProgID, so creating that object yields a WPS document that
// lacks Word's export API. The COM registration is therefore resolved and the
// server must really be WINWORD.EXE.
func (w *Word) Available() (bool, string) {
	if runtime.GOOS != "windows" {
		return false, "仅 Windows 可用（当前系统 " + runtime.GOOS + "）"
	}
	powershell, _ := powerShellPath(w.PowerShell)
	command, err := wordServerCommand()
	return evaluateWordAvailability(powershell, command, err)
}

// evaluateWordAvailability decides whether the Word converter is usable from
// the PowerShell path and the registered COM server command line. It is a pure
// function so tests can cover the hijack cases without a real COM install.
func evaluateWordAvailability(powershell, serverCommand string, probeErr error) (bool, string) {
	if probeErr != nil {
		return false, "未检测到 Microsoft Word（读取 Word.Application COM 注册失败：" + probeErr.Error() + "）"
	}
	exe, isWord := wordServerExecutable(serverCommand)
	if !isWord {
		if exe == "" {
			return false, "未检测到 Microsoft Word（Word.Application 未注册）"
		}
		return false, "Word.Application 已被其他程序接管（COM 服务器：" + exe + "），Microsoft Word 不可用"
	}
	if powershell == "" {
		return false, "找到 Microsoft Word，但找不到 powershell.exe"
	}
	return true, powershell
}

// wordServerExecutable extracts the executable path from a LocalServer32
// command line and reports whether it really is Microsoft Word. A WPS hijack
// resolves to wps.exe (or another WPS executable) instead of WINWORD.EXE.
func wordServerExecutable(command string) (string, bool) {
	exe := commandExecutable(command)
	if exe == "" {
		return "", false
	}
	return exe, strings.EqualFold(executableBase(exe), "WINWORD.EXE")
}

// commandExecutable extracts an executable path from a Windows command line.
// Registry values are frequently unquoted ("C:\Program Files\...\WINWORD.EXE
// /automation"), so an unquoted path ends at the first ".exe".
func commandExecutable(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	if command[0] == '"' {
		if end := strings.Index(command[1:], `"`); end >= 0 {
			return strings.TrimSpace(command[1 : end+1])
		}
		command = strings.TrimSpace(command[1:])
	}
	if idx := strings.Index(strings.ToLower(command), ".exe"); idx >= 0 {
		return strings.TrimSpace(command[:idx+4])
	}
	if idx := strings.IndexAny(command, " \t"); idx >= 0 {
		return command[:idx]
	}
	return command
}

// executableBase returns the file name portion of a Windows or POSIX path.
func executableBase(path string) string {
	if idx := strings.LastIndexAny(path, `\/`); idx >= 0 {
		return path[idx+1:]
	}
	return path
}

// wordScript opens the document read-only, exports it as PDF (format 17) and
// quits Word. Paths are passed through environment variables so quotes and
// non-ASCII characters in file names are safe.
const wordScript = `$ErrorActionPreference = 'Stop'
$word = New-Object -ComObject Word.Application
$word.Visible = $false
$word.DisplayAlerts = 0
try {
  $doc = $word.Documents.Open($env:TENGSHOU_DOCX, $false, $true)
  try {
    $doc.ExportAsFixedFormat($env:TENGSHOU_PDF, 17, $false, 0, 0)
  } finally {
    $doc.Close($false)
  }
} finally {
  $word.Quit()
}
`

// Convert implements Converter.
func (w *Word) Convert(ctx context.Context, docxPath, pdfPath string) error {
	ok, detail := w.Available()
	if !ok {
		return fmt.Errorf("%s", detail)
	}
	return runPowerShellCom(ctx, "Word", detail, wordScript, docxPath, pdfPath)
}
