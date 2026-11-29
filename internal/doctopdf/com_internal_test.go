package doctopdf

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDefaultChainOrder(t *testing.T) {
	chain := DefaultChain()
	names := make([]string, 0, len(chain.Converters))
	for _, conv := range chain.Converters {
		names = append(names, conv.Name())
	}
	want := []string{"word", "wps", "libreoffice"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("chain = %v, want %v", names, want)
	}
}

func TestWordServerExecutable(t *testing.T) {
	cases := []struct {
		name    string
		command string
		wantExe string
		want    bool
	}{
		{
			name:    "quoted real word",
			command: `"C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE" /automation`,
			wantExe: `C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE`,
			want:    true,
		},
		{
			name:    "unquoted real word",
			command: `C:\PROGRA~1\MICROS~2\Root\Office16\WINWORD.EXE /automation`,
			wantExe: `C:\PROGRA~1\MICROS~2\Root\Office16\WINWORD.EXE`,
			want:    true,
		},
		{
			name:    "wps hijack",
			command: `C:\Program Files\WPS Office\11.1.0\office6\wps.exe /automation`,
			wantExe: `C:\Program Files\WPS Office\11.1.0\office6\wps.exe`,
			want:    false,
		},
		{
			name:    "forward slashes",
			command: `C:/Office16/WINWORD.EXE`,
			wantExe: `C:/Office16/WINWORD.EXE`,
			want:    true,
		},
		{
			name:    "empty",
			command: "  ",
			wantExe: "",
			want:    false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exe, ok := wordServerExecutable(tc.command)
			if exe != tc.wantExe || ok != tc.want {
				t.Fatalf("wordServerExecutable(%q) = (%q, %v), want (%q, %v)",
					tc.command, exe, ok, tc.wantExe, tc.want)
			}
		})
	}
}

func TestEvaluateWordAvailability(t *testing.T) {
	powershell := `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`
	cases := []struct {
		name       string
		powershell string
		command    string
		probeErr   error
		want       bool
		wantReason string
	}{
		{
			name:       "real word",
			powershell: powershell,
			command:    `C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE /automation`,
			want:       true,
			wantReason: powershell,
		},
		{
			name:       "word hijacked by wps",
			powershell: powershell,
			command:    `C:\Program Files\WPS Office\office6\wps.exe /automation`,
			want:       false,
			wantReason: "接管",
		},
		{
			name:       "not registered",
			powershell: powershell,
			want:       false,
			wantReason: "未注册",
		},
		{
			name:       "registry read failed",
			powershell: powershell,
			probeErr:   errors.New("测试注册表错误"),
			want:       false,
			wantReason: "测试注册表错误",
		},
		{
			name:       "word installed without powershell",
			command:    `C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE /automation`,
			want:       false,
			wantReason: "powershell",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, reason := evaluateWordAvailability(tc.powershell, tc.command, tc.probeErr)
			if ok != tc.want {
				t.Fatalf("available = %v (%s), want %v", ok, reason, tc.want)
			}
			if !strings.Contains(reason, tc.wantReason) {
				t.Fatalf("reason = %q, want it to contain %q", reason, tc.wantReason)
			}
		})
	}
}

func TestEvaluateWPSAvailability(t *testing.T) {
	powershell := `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`
	cases := []struct {
		name       string
		powershell string
		progID     string
		server     string
		want       bool
		wantReason string
	}{
		{
			name:       "new wps",
			powershell: powershell,
			progID:     "KWPS.Application",
			server:     `C:\Program Files\WPS Office\office6\wps.exe /automation`,
			want:       true,
			wantReason: "KWPS.Application",
		},
		{
			name:       "old wps without server detail",
			powershell: powershell,
			progID:     "WPS.Application",
			want:       true,
			wantReason: "WPS.Application",
		},
		{
			name:       "not installed",
			powershell: powershell,
			want:       false,
			wantReason: "未检测到 WPS Office",
		},
		{
			name:       "wps without powershell",
			progID:     "KWPS.Application",
			want:       false,
			wantReason: "powershell",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, reason := evaluateWPSAvailability(tc.powershell, tc.progID, tc.server)
			if ok != tc.want {
				t.Fatalf("available = %v (%s), want %v", ok, reason, tc.want)
			}
			if !strings.Contains(reason, tc.wantReason) {
				t.Fatalf("reason = %q, want it to contain %q", reason, tc.wantReason)
			}
		})
	}
}

func TestWPSProgIDOrder(t *testing.T) {
	if len(wpsProgIDs) < 2 {
		t.Fatalf("wpsProgIDs = %v", wpsProgIDs)
	}
	if wpsProgIDs[0] != "KWPS.Application" || wpsProgIDs[1] != "WPS.Application" {
		t.Fatalf("wpsProgIDs = %v, want KWPS.Application before WPS.Application", wpsProgIDs)
	}
}

func TestWPSScript(t *testing.T) {
	for _, want := range []string{
		"@('KWPS.Application', 'WPS.Application')",
		"ExportAsFixedFormat",
		"SaveAs2",
		"$env:TENGSHOU_DOCX",
		"$env:TENGSHOU_PDF",
		"$false, $true", // read-only open
		"Close($false)",
		"Quit()",
	} {
		if !strings.Contains(wpsScript, want) {
			t.Fatalf("wpsScript does not contain %q", want)
		}
	}
}

func TestWordScript(t *testing.T) {
	for _, want := range []string{
		"Word.Application",
		"ExportAsFixedFormat",
		"$env:TENGSHOU_DOCX",
		"$env:TENGSHOU_PDF",
		"$false, $true", // read-only open
		"Close($false)",
		"Quit()",
	} {
		if !strings.Contains(wordScript, want) {
			t.Fatalf("wordScript does not contain %q", want)
		}
	}
}

func TestPowerShellCommand(t *testing.T) {
	cmd := powerShellCommand(context.Background(), "powershell.exe", "script-body",
		`C:\tmp\合同 模板.docx`, `C:\tmp\合同 模板.pdf`)
	joined := strings.Join(cmd.Args, " ")
	for _, want := range []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", "script-body"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q do not contain %q", joined, want)
		}
	}
	env := strings.Join(cmd.Env, "\n")
	for _, want := range []string{
		`TENGSHOU_DOCX=C:\tmp\合同 模板.docx`,
		`TENGSHOU_PDF=C:\tmp\合同 模板.pdf`,
	} {
		if !strings.Contains(env, want) {
			t.Fatalf("env does not contain %q", want)
		}
	}
}
