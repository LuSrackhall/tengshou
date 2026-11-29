// 白盒测试：转换器选择规则（te-yyv8d）在 .docx 导入编排中的落点。
//
// 规则：auto 跟随系统默认 .docx 程序；手动模式用指定值；默认不可用或无法
// 识别时，仅一个可用转换器直接使用（唯一可用），多个可用进入「待用户选择」
// 并阻断导入，绝不静默选择。
package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/doctopdf"
	"github.com/LuSrackhall/tengshou/internal/model"
)

func unknownDefaultApp() doctopdf.DefaultApp {
	return doctopdf.DefaultApp{Kind: doctopdf.DefaultAppUnknown, Name: "未知", Detail: "测试"}
}

func defaultAppWord() doctopdf.DefaultApp {
	return doctopdf.DefaultApp{Kind: doctopdf.DefaultAppWord, Name: "Microsoft Word"}
}

func newTwoConverterImportService(t *testing.T, def func() doctopdf.DefaultApp) *Service {
	t.Helper()
	svc := newInternalTemplateService(t)
	svc.converters = &doctopdf.Chain{
		Converters: []doctopdf.Converter{
			&fakeDocxConverter{name: doctopdf.ModeWord, available: true},
			&fakeDocxConverter{name: doctopdf.ModeLibreOffice, available: true},
		},
		DefaultApp: def,
	}
	return svc
}

func assertNoTemplateOrAssets(t *testing.T, svc *Service) {
	t.Helper()
	entries, readErr := os.ReadDir(filepath.Join(svc.dataDir, "templates", "pdf"))
	if readErr == nil && len(entries) != 0 {
		t.Fatalf("failed import left %d asset dirs", len(entries))
	}
	list, err := svc.ListTemplates(context.Background(), model.ListFilter{})
	if err != nil {
		t.Fatalf("list templates: %v", err)
	}
	if list.Total != 0 {
		t.Fatalf("failed import persisted %d templates", list.Total)
	}
}

func TestImportTemplateDocxSelectionRequiredBlocksImport(t *testing.T) {
	svc := newTwoConverterImportService(t, unknownDefaultApp)

	_, err := svc.ImportTemplate(context.Background(), TemplateImportInput{
		Name: "待选择模板", FileName: "房屋租赁合同.docx", Data: minimalDocxBytes(t),
	})
	if err == nil {
		t.Fatal("expected import to fail while the converter choice is pending")
	}
	var be *Error
	if !errors.As(err, &be) || be.Code != "converter_selection_required" {
		t.Fatalf("error = %v, want business code converter_selection_required", err)
	}
	if be.Message == "" {
		t.Fatal("selection-required error has no message")
	}
	assertNoTemplateOrAssets(t, svc)
}

func TestImportTemplateDocxFollowsSystemDefault(t *testing.T) {
	svc := newTwoConverterImportService(t, defaultAppWord)

	res, err := svc.ImportTemplate(context.Background(), TemplateImportInput{
		Name: "系统默认模板", FileName: "房屋租赁合同.docx", Data: minimalDocxBytes(t),
	})
	if err != nil {
		t.Fatalf("import docx: %v", err)
	}
	if res.Template.Converter != doctopdf.ModeWord {
		t.Fatalf("converter = %q, want word (system default)", res.Template.Converter)
	}
}

func TestImportTemplateDocxManualModeWins(t *testing.T) {
	svc := newTwoConverterImportService(t, defaultAppWord)
	svc.SetConverterModeProvider(func() string { return doctopdf.ModeLibreOffice })

	res, err := svc.ImportTemplate(context.Background(), TemplateImportInput{
		Name: "手动指定模板", FileName: "房屋租赁合同.docx", Data: minimalDocxBytes(t),
	})
	if err != nil {
		t.Fatalf("import docx: %v", err)
	}
	if res.Template.Converter != doctopdf.ModeLibreOffice {
		t.Fatalf("converter = %q, want libreoffice (manual)", res.Template.Converter)
	}
}

func TestImportTemplateDocxManualUnavailableFallsBackToOnlyAvailable(t *testing.T) {
	svc := newInternalTemplateService(t)
	svc.converters = &doctopdf.Chain{
		Converters: []doctopdf.Converter{
			&fakeDocxConverter{name: doctopdf.ModeWord, available: false},
			&fakeDocxConverter{name: doctopdf.ModeLibreOffice, available: true},
		},
		DefaultApp: unknownDefaultApp,
	}
	svc.SetConverterModeProvider(func() string { return doctopdf.ModeWord })

	res, err := svc.ImportTemplate(context.Background(), TemplateImportInput{
		Name: "回退模板", FileName: "房屋租赁合同.docx", Data: minimalDocxBytes(t),
	})
	if err != nil {
		t.Fatalf("import docx: %v", err)
	}
	if res.Template.Converter != doctopdf.ModeLibreOffice {
		t.Fatalf("converter = %q, want libreoffice (only available)", res.Template.Converter)
	}
}

func TestConverterSelectionReportsConfiguredMode(t *testing.T) {
	svc := newTwoConverterImportService(t, unknownDefaultApp)
	if sel := svc.ConverterSelection(); sel.Configured != doctopdf.ModeAuto || !sel.SelectionRequired {
		t.Fatalf("selection = %+v", sel)
	}
	svc.SetConverterModeProvider(func() string { return doctopdf.ModeWord })
	if sel := svc.ConverterSelection(); sel.Configured != doctopdf.ModeWord || sel.Effective != doctopdf.ModeWord {
		t.Fatalf("selection = %+v", sel)
	}
}
