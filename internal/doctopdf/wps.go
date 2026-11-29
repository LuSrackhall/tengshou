package doctopdf

import (
	"context"
	"fmt"
	"runtime"
)

// wpsProgIDs are the WPS Writer COM ProgIDs in priority order: WPS Office
// 2019+ registers KWPS.Application, while older releases only provide
// WPS.Application.
var wpsProgIDs = []string{"KWPS.Application", "WPS.Application"}

// WPS converts .docx with a locally installed WPS Office on Windows via COM
// automation in Windows PowerShell. WPS has no COM API or official headless
// CLI on macOS / Linux, where users export PDF manually instead.
type WPS struct {
	// PowerShell overrides the executable used to run the COM script.
	PowerShell string
}

// NewWPS returns the WPS Office converter.
func NewWPS() *WPS { return &WPS{} }

// Name implements Converter.
func (ws *WPS) Name() string { return "wps" }

// Label implements Converter.
func (ws *WPS) Label() string { return "WPS Office" }

// Hint implements Converter.
func (ws *WPS) Hint() string {
	return "Windows 上安装 WPS Office 即可自动转换；导出效果与 WPS 中所见一致"
}

// Available implements Converter. It checks that one of the WPS Writer ProgIDs
// is actually registered (not merely that PowerShell exists), so the UI can
// distinguish "WPS installed" from "WPS absent".
func (ws *WPS) Available() (bool, string) {
	if runtime.GOOS != "windows" {
		return false, "仅 Windows 可用（当前系统 " + runtime.GOOS + "）"
	}
	powershell, _ := powerShellPath(ws.PowerShell)
	progID, server := wpsServerProbe()
	return evaluateWPSAvailability(powershell, progID, server)
}

// evaluateWPSAvailability decides whether the WPS converter is usable from the
// PowerShell path and the registered ProgID. It is a pure function so tests can
// cover the registration cases without installing WPS.
func evaluateWPSAvailability(powershell, progID, server string) (bool, string) {
	if progID == "" {
		return false, "未检测到 WPS Office（KWPS.Application / WPS.Application 未注册）"
	}
	if powershell == "" {
		return false, "找到 WPS Office，但找不到 powershell.exe"
	}
	if server != "" {
		return true, progID + "（" + server + "）"
	}
	return true, progID
}

// wpsScript drives WPS Writer through its Word-compatible COM API. It tries
// KWPS.Application then WPS.Application, opens the document read-only, exports
// PDF (format 17) via ExportAsFixedFormat and falls back to SaveAs2 when the
// installed WPS build does not expose that method. Paths are passed through
// environment variables so quotes and non-ASCII characters are safe.
const wpsScript = `$ErrorActionPreference = 'Stop'
$app = $null
foreach ($progId in @('KWPS.Application', 'WPS.Application')) {
  try {
    $app = New-Object -ComObject $progId
    break
  } catch {
    $app = $null
  }
}
if ($null -eq $app) { throw '未找到 WPS 文字组件（已尝试 KWPS.Application、WPS.Application）' }
$app.Visible = $false
$app.DisplayAlerts = 0
try {
  $doc = $app.Documents.Open($env:TENGSHOU_DOCX, $false, $true)
  try {
    $exported = $false
    try {
      $doc.ExportAsFixedFormat($env:TENGSHOU_PDF, 17, $false, 0, 0)
      $exported = $true
    } catch {
      $exported = $false
    }
    if (-not $exported) {
      $doc.SaveAs2($env:TENGSHOU_PDF, 17)
    }
  } finally {
    $doc.Close($false)
  }
} finally {
  $app.Quit()
}
`

// Convert implements Converter.
func (ws *WPS) Convert(ctx context.Context, docxPath, pdfPath string) error {
	ok, detail := ws.Available()
	if !ok {
		return fmt.Errorf("%s", detail)
	}
	powershell, found := powerShellPath(ws.PowerShell)
	if !found {
		return fmt.Errorf("找不到 powershell.exe")
	}
	return runPowerShellCom(ctx, "WPS", powershell, wpsScript, docxPath, pdfPath)
}
