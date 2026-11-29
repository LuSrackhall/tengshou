//go:build windows

package doctopdf

import (
	"os/exec"
	"syscall"
)

// hideConsole stops Windows from opening a console window for the helper
// process. The desktop app is a GUI-subsystem binary, so starting
// powershell.exe or soffice without this flag flashes a black window that
// confuses users.
func hideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
}
