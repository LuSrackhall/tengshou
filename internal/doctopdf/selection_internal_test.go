package doctopdf

import (
	"context"
	"strings"
	"testing"
)

func TestNormalizeMode(t *testing.T) {
	cases := []struct {
		raw   string
		want  string
		valid bool
	}{
		{"", ModeAuto, true},
		{"auto", ModeAuto, true},
		{" AUTO ", ModeAuto, true},
		{"Word", ModeWord, true},
		{"wps", ModeWPS, true},
		{"libreoffice", ModeLibreOffice, true},
		{"wordpad", ModeAuto, false},
		{"wps.exe", ModeAuto, false},
	}
	for _, tc := range cases {
		mode, valid := NormalizeMode(tc.raw)
		if mode != tc.want || valid != tc.valid {
			t.Fatalf("NormalizeMode(%q) = (%q, %v), want (%q, %v)",
				tc.raw, mode, valid, tc.want, tc.valid)
		}
	}
}

func TestDefaultAppFromRegistry(t *testing.T) {
	cases := []struct {
		name       string
		progID     string
		command    string
		wantKind   DefaultAppKind
		wantPath   string
		wantDetail string
	}{
		{
			name:     "quoted word with arguments",
			progID:   "Word.Document.12",
			command:  `"C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE" /automation`,
			wantKind: DefaultAppWord,
			wantPath: `C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE`,
		},
		{
			name:     "unquoted wps path with spaces",
			progID:   "WPS.Document",
			command:  `C:\Program Files\WPS Office\11.1.0\office6\wps.exe /automation`,
			wantKind: DefaultAppWPS,
			wantPath: `C:\Program Files\WPS Office\11.1.0\office6\wps.exe`,
		},
		{
			name:     "unquoted word with spaces",
			progID:   "Word.Document.12",
			command:  `C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE /automation`,
			wantKind: DefaultAppWord,
			wantPath: `C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE`,
		},
		{
			name:     "libreoffice soffice",
			progID:   "LibreOffice.WriterDocument.1",
			command:  `C:\Program Files\LibreOffice\program\soffice.exe --writer`,
			wantKind: DefaultAppLibreOffice,
			wantPath: `C:\Program Files\LibreOffice\program\soffice.exe`,
		},
		{
			name:     "libreoffice soffice.bin",
			progID:   "LibreOffice.WriterDocument.1",
			command:  `"C:\Program Files\LibreOffice\program\soffice.bin"`,
			wantKind: DefaultAppLibreOffice,
			wantPath: `C:\Program Files\LibreOffice\program\soffice.bin`,
		},
		{
			name:       "appx package",
			progID:     "AppXq0fevzme2pys62n3e0fbqa7peapykr8v",
			wantKind:   DefaultAppUnknown,
			wantDetail: "UWP / AppX",
		},
		{
			name:       "uwp application id",
			progID:     "Microsoft.Office.Word_8wekyb3d8bbwe!App",
			wantKind:   DefaultAppUnknown,
			wantDetail: "UWP / AppX",
		},
		{
			name:       "third party executable",
			progID:     "FoxitPDFReader.Document",
			command:    `C:\Program Files\Foxit\FoxitPDFReader.exe /os`,
			wantKind:   DefaultAppUnknown,
			wantPath:   `C:\Program Files\Foxit\FoxitPDFReader.exe`,
			wantDetail: "不是 Word / WPS / LibreOffice",
		},
		{
			name:       "progid without com server",
			progID:     "Some.Unknown.ProgID",
			wantKind:   DefaultAppUnknown,
			wantDetail: "Some.Unknown.ProgID",
		},
		{
			name:       "no user choice",
			progID:     "",
			wantKind:   DefaultAppUnknown,
			wantDetail: "未设置",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := defaultAppFromRegistry(tc.progID, tc.command)
			if app.Kind != tc.wantKind {
				t.Fatalf("kind = %q, want %q (app %+v)", app.Kind, tc.wantKind, app)
			}
			if app.Path != tc.wantPath {
				t.Fatalf("path = %q, want %q", app.Path, tc.wantPath)
			}
			if tc.wantDetail != "" && !strings.Contains(app.Detail, tc.wantDetail) {
				t.Fatalf("detail = %q, want substring %q", app.Detail, tc.wantDetail)
			}
			if tc.wantKind != DefaultAppUnknown && app.Name == "" {
				t.Fatalf("known default app has no display name: %+v", app)
			}
		})
	}
}

func availability(name string, available bool) Availability {
	labels := map[string]string{
		"word":        "Microsoft Word",
		"wps":         "WPS Office",
		"libreoffice": "LibreOffice",
	}
	detail := name + " 路径"
	if !available {
		detail = name + " 未安装"
	}
	return Availability{Name: name, Label: labels[name], Available: available, Detail: detail}
}

func knownDefault(kind DefaultAppKind) DefaultApp {
	names := map[DefaultAppKind]string{
		DefaultAppWord:        "Microsoft Word",
		DefaultAppWPS:         "WPS Office",
		DefaultAppLibreOffice: "LibreOffice",
	}
	return DefaultApp{Kind: kind, Name: names[kind]}
}

func unknownDefault() DefaultApp {
	return DefaultApp{Kind: DefaultAppUnknown, Name: "未知", Detail: "未识别"}
}

func TestResolveSelection(t *testing.T) {
	allAvailable := []Availability{
		availability("word", true),
		availability("wps", true),
		availability("libreoffice", true),
	}
	onlyLibreOffice := []Availability{
		availability("word", false),
		availability("wps", false),
		availability("libreoffice", true),
	}
	noneAvailable := []Availability{
		availability("word", false),
		availability("wps", false),
		availability("libreoffice", false),
	}
	wordAndLibreOffice := []Availability{
		availability("word", true),
		availability("wps", false),
		availability("libreoffice", true),
	}
	wpsAndLibreOffice := []Availability{
		availability("word", false),
		availability("wps", true),
		availability("libreoffice", true),
	}

	cases := []struct {
		name              string
		configured        string
		def               DefaultApp
		list              []Availability
		wantEffective     string
		wantSource        string
		wantRequired      bool
		wantMessageSubstr string
	}{
		{
			name:          "auto follows system default word",
			configured:    ModeAuto,
			def:           knownDefault(DefaultAppWord),
			list:          allAvailable,
			wantEffective: "word",
			wantSource:    SourceSystemDefault,
		},
		{
			name:          "auto follows system default wps even when word usable",
			configured:    ModeAuto,
			def:           knownDefault(DefaultAppWPS),
			list:          allAvailable,
			wantEffective: "wps",
			wantSource:    SourceSystemDefault,
		},
		{
			name:              "default word unavailable with several usable requires choice",
			configured:        ModeAuto,
			def:               knownDefault(DefaultAppWord),
			list:              wpsAndLibreOffice,
			wantRequired:      true,
			wantMessageSubstr: "Microsoft Word",
		},
		{
			name:              "default unknown with two usable requires choice",
			configured:        ModeAuto,
			def:               unknownDefault(),
			list:              wordAndLibreOffice,
			wantRequired:      true,
			wantMessageSubstr: "请先选择",
		},
		{
			name:          "default unknown with one usable uses it",
			configured:    ModeAuto,
			def:           unknownDefault(),
			list:          onlyLibreOffice,
			wantEffective: "libreoffice",
			wantSource:    SourceOnlyAvailable,
		},
		{
			name:          "default appx with one usable uses it",
			configured:    ModeAuto,
			def:           DefaultApp{Kind: DefaultAppUnknown, Name: "应用商店应用"},
			list:          onlyLibreOffice,
			wantEffective: "libreoffice",
			wantSource:    SourceOnlyAvailable,
		},
		{
			name:              "no usable converter",
			configured:        ModeAuto,
			def:               knownDefault(DefaultAppWord),
			list:              noneAvailable,
			wantMessageSubstr: "没有可用的转换程序",
		},
		{
			name:          "manual choice wins",
			configured:    ModeWPS,
			def:           knownDefault(DefaultAppWord),
			list:          allAvailable,
			wantEffective: "wps",
			wantSource:    SourceManual,
		},
		{
			name:              "manual unavailable with one usable falls back",
			configured:        ModeWord,
			def:               unknownDefault(),
			list:              onlyLibreOffice,
			wantEffective:     "libreoffice",
			wantSource:        SourceOnlyAvailable,
			wantMessageSubstr: "手动指定",
		},
		{
			name:              "manual unavailable with several usable requires choice",
			configured:        ModeWord,
			def:               unknownDefault(),
			list:              wpsAndLibreOffice,
			wantRequired:      true,
			wantMessageSubstr: "手动指定",
		},
		{
			name:          "invalid mode behaves like auto",
			configured:    "wordpad",
			def:           knownDefault(DefaultAppWord),
			list:          allAvailable,
			wantEffective: "word",
			wantSource:    SourceSystemDefault,
		},
		{
			name:          "empty mode behaves like auto",
			configured:    "",
			def:           knownDefault(DefaultAppWPS),
			list:          allAvailable,
			wantEffective: "wps",
			wantSource:    SourceSystemDefault,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sel := ResolveSelection(tc.configured, tc.def, tc.list)
			if sel.Effective != tc.wantEffective {
				t.Fatalf("effective = %q, want %q (selection %+v)", sel.Effective, tc.wantEffective, sel)
			}
			if sel.Source != tc.wantSource {
				t.Fatalf("source = %q, want %q", sel.Source, tc.wantSource)
			}
			if sel.SelectionRequired != tc.wantRequired {
				t.Fatalf("selection_required = %v, want %v", sel.SelectionRequired, tc.wantRequired)
			}
			if tc.wantEffective != "" && sel.EffectiveLabel == "" {
				t.Fatalf("effective %q has no label", sel.Effective)
			}
			if tc.wantEffective != "" && sel.Message == "" {
				t.Fatal("resolved selection has no message")
			}
			if tc.wantMessageSubstr != "" && !strings.Contains(sel.Message, tc.wantMessageSubstr) {
				t.Fatalf("message = %q, want substring %q", sel.Message, tc.wantMessageSubstr)
			}
			if sel.Configured != "" && tc.configured != "" {
				if _, valid := NormalizeMode(tc.configured); valid && sel.Configured != strings.ToLower(strings.TrimSpace(tc.configured)) {
					t.Fatalf("configured = %q, want normalized input", sel.Configured)
				}
			}
		})
	}
}

func TestChainSelectionUsesDefaultAppOverride(t *testing.T) {
	chain := &Chain{Converters: []Converter{
		&probeConverter{name: "word", available: true},
		&probeConverter{name: "libreoffice", available: true},
	}, DefaultApp: func() DefaultApp { return knownDefault(DefaultAppWord) }}
	sel := chain.Selection(ModeAuto)
	if sel.Effective != "word" || sel.Source != SourceSystemDefault {
		t.Fatalf("selection = %+v", sel)
	}
	conv, ok := chain.Converter("libreoffice")
	if !ok || conv.Name() != "libreoffice" {
		t.Fatalf("Converter(libreoffice) = %v, %v", conv, ok)
	}
	if _, ok := chain.Converter("missing"); ok {
		t.Fatal("Converter(missing) should not resolve")
	}
}

// probeConverter is the smallest Converter used by the chain tests.
type probeConverter struct {
	name      string
	available bool
}

func (p *probeConverter) Name() string  { return p.name }
func (p *probeConverter) Label() string { return strings.ToUpper(p.name) }
func (p *probeConverter) Available() (bool, string) {
	return p.available, "测试"
}
func (p *probeConverter) Hint() string { return "" }
func (p *probeConverter) Convert(_ context.Context, _, _ string) error {
	return nil
}
