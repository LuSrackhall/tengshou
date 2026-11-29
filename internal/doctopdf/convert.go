// Package doctopdf converts user-provided Word documents (.docx) into PDF.
//
// The user only ever edits a Word document; 腾手 stores the original file and
// uses the PDF for faithful preview and for overlaying contract data. On
// Windows the converter follows the system default .docx program (Word, WPS
// Office or LibreOffice) and the user can pin one in settings; elsewhere
// LibreOffice headless is the single path. The converters are interfaces so
// tests (and CI machines without these programs) can substitute a fake and
// skip real conversions.
package doctopdf

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// Converter turns one .docx file into a PDF at pdfPath.
type Converter interface {
	// Name is the stable machine name recorded on the template ("word",
	// "wps", "libreoffice").
	Name() string
	// Label is the human-facing name shown in errors and the UI.
	Label() string
	// Available reports whether this converter can run here, with a short
	// reason/path for diagnostics.
	Available() (bool, string)
	// Hint is one sentence of installation guidance for the UI.
	Hint() string
	// Convert writes the PDF. The caller supplies a writable destination path
	// and a context that bounds the conversion time.
	Convert(ctx context.Context, docxPath, pdfPath string) error
}

// Availability describes one converter for the desktop UI.
type Availability struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Detail    string `json:"detail,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// Chain groups the converters known to this installation. The app import path
// resolves one effective converter with Selection before calling it.
type Chain struct {
	Converters []Converter
	// DefaultApp overrides the platform .docx default-program probe. It is
	// used by tests; nil means DefaultDocxApp.
	DefaultApp func() DefaultApp
}

// DefaultChain lists Microsoft Word (Windows only), WPS Office (Windows only)
// and LibreOffice headless. The effective converter comes from Selection.
func DefaultChain() *Chain {
	return &Chain{Converters: []Converter{NewWord(), NewWPS(), NewLibreOffice()}}
}

// Selection resolves the effective converter for the persisted mode, using
// the system default .docx program and the current availability.
func (c *Chain) Selection(configured string) Selection {
	def := DefaultApp{Kind: DefaultAppUnknown, Name: "未知"}
	if c.DefaultApp != nil {
		def = c.DefaultApp()
	} else {
		def = DefaultDocxApp()
	}
	return ResolveSelection(configured, def, c.Availability())
}

// Converter returns the named converter, if the chain knows it.
func (c *Chain) Converter(name string) (Converter, bool) {
	for _, conv := range c.Converters {
		if conv.Name() == name {
			return conv, true
		}
	}
	return nil, false
}

// Availability lists every converter's state for the UI.
func (c *Chain) Availability() []Availability {
	out := make([]Availability, 0, len(c.Converters))
	for _, conv := range c.Converters {
		ok, detail := conv.Available()
		out = append(out, Availability{
			Name:      conv.Name(),
			Label:     conv.Label(),
			Available: ok,
			Detail:    detail,
			Hint:      conv.Hint(),
		})
	}
	return out
}

// UnavailableError means no converter could produce a PDF.
type UnavailableError struct {
	Attempts []string
}

func (e *UnavailableError) Error() string {
	tried := "没有可用的转换程序"
	if len(e.Attempts) > 0 {
		tried = strings.Join(e.Attempts, "；")
	}
	return "无法把 Word 文档转换为 PDF（" + tried + "）。请安装 Microsoft Word 或 WPS（仅 Windows）或 " +
		"LibreOffice（https://www.libreoffice.org/download/ ，macOS / Windows / Linux 均可），安装后重试；" +
		"也可以先用 Word / WPS 将文档另存为 PDF，再直接导入 PDF。"
}

// findExecutable looks for the first existing executable among names and
// absolute candidates.
func findExecutable(names []string, candidates []string) (string, bool) {
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil {
			return p, true
		}
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

// compactError trims multi-line command output for one-line warnings.
func compactError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ReplaceAll(err.Error(), "\r", " ")
	msg = strings.ReplaceAll(msg, "\n", " ")
	msg = strings.TrimSpace(msg)
	if len([]rune(msg)) > 400 {
		msg = string([]rune(msg)[:400]) + "…"
	}
	return msg
}

var errEmptyPDF = errors.New("转换程序没有生成 PDF 文件")
