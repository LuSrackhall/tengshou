package doctopdf

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// powerShellPath finds the Windows PowerShell used to drive COM automation.
// An explicit override (constructor field or TENGSHOU_POWERSHELL) wins, then
// PATH is searched. The path is empty outside Windows / when PowerShell is
// missing.
func powerShellPath(override string) (string, bool) {
	for _, candidate := range []string{
		strings.TrimSpace(override),
		strings.TrimSpace(os.Getenv("TENGSHOU_POWERSHELL")),
	} {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	for _, name := range []string{"powershell.exe", "powershell"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, true
		}
	}
	return "", false
}

// powerShellCommand builds the COM automation command. Document paths travel
// through environment variables so quotes and non-ASCII characters in file
// names are safe. hideConsole keeps the GUI-subsystem desktop build from
// flashing a console window while the helper runs.
func powerShellCommand(ctx context.Context, powershellPath, script, docxPath, pdfPath string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, powershellPath, "-NoProfile", "-NonInteractive",
		"-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(),
		"TENGSHOU_DOCX="+docxPath,
		"TENGSHOU_PDF="+pdfPath,
	)
	hideConsole(cmd)
	return cmd
}

// runPowerShellCom runs one COM export script and verifies a non-empty PDF.
func runPowerShellCom(ctx context.Context, converterLabel, powershellPath, script, docxPath, pdfPath string) error {
	_ = os.Remove(pdfPath)
	cmd := powerShellCommand(ctx, powershellPath, script, docxPath, pdfPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := compactError(fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out))))
		return fmt.Errorf("%s COM 导出失败：%s", converterLabel, msg)
	}
	info, statErr := os.Stat(pdfPath)
	if statErr != nil || info.Size() == 0 {
		return errEmptyPDF
	}
	return nil
}
