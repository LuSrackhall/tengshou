package doctopdf_test

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/doctopdf"
	"github.com/LuSrackhall/tengshou/internal/overlay"
)

func TestWordUnavailableOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上不适用")
	}
	ok, reason := doctopdf.NewWord().Available()
	if ok {
		t.Fatal("Word converter must not be available outside Windows")
	}
	if !strings.Contains(reason, "Windows") {
		t.Fatalf("reason = %q", reason)
	}
}

func TestWPSUnavailableOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上不适用")
	}
	ok, reason := doctopdf.NewWPS().Available()
	if ok {
		t.Fatal("WPS converter must not be available outside Windows")
	}
	if !strings.Contains(reason, "Windows") {
		t.Fatalf("reason = %q", reason)
	}
}

func TestLibreOfficeConversion(t *testing.T) {
	conv := doctopdf.NewLibreOffice()
	if ok, reason := conv.Available(); !ok {
		t.Skipf("LibreOffice 不可用：%s", reason)
	}
	dir := t.TempDir()
	docx := filepath.Join(dir, "sample.docx")
	writeMinimalDocx(t, docx)
	pdf := filepath.Join(dir, "sample.pdf")
	if err := conv.Convert(context.Background(), docx, pdf); err != nil {
		t.Fatalf("convert: %v", err)
	}
	raw, err := os.ReadFile(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), "%PDF") {
		t.Fatalf("output is not a PDF: %q", raw[:min(40, len(raw))])
	}
	pages, err := overlay.PageSizes(pdf)
	if err != nil {
		t.Fatalf("read page sizes: %v", err)
	}
	if len(pages) == 0 || pages[0].Width <= 0 {
		t.Fatalf("pages = %#v", pages)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// writeMinimalDocx builds a one-paragraph Word document with the smallest
// valid OOXML package. It exists so the LibreOffice path can be exercised on
// machines that have LibreOffice installed.
func writeMinimalDocx(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	parts := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`,
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:body><w:p><w:r><w:t>房屋租赁合同</w:t></w:r></w:p><w:sectPr/></w:body>
</w:document>`,
	}
	for name, content := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
