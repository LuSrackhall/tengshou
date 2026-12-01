package service_test

import (
	"context"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/LuSrackhall/tengshou/internal/service"
)

// 删除编号最高的合同后，自动分配不能回收该编号（高水位存于 app_meta）。
func TestContractNumberHighWaterSurvivesDeletion(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "张三")

	first := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "合同一", PartyBID: party.ID,
	})
	second := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "合同二", PartyBID: party.ID,
	})
	if first.ContractNo != "HT-2026-0001" || second.ContractNo != "HT-2026-0002" {
		t.Fatalf("unexpected numbers: %q %q", first.ContractNo, second.ContractNo)
	}
	if err := svc.DeleteContract(ctx, second.ID); err != nil {
		t.Fatalf("delete highest: %v", err)
	}
	third := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "合同三", PartyBID: party.ID,
	})
	if third.ContractNo != "HT-2026-0003" {
		t.Fatalf("number recycled after delete: %q", third.ContractNo)
	}
	if mark, err := rd.GetMeta(ctx, "contract_no_seq:HT-2026-"); err != nil || mark != "3" {
		t.Fatalf("high water = %q err=%v, want 3", mark, err)
	}

	// Even with every contract of the year deleted, the sequence keeps moving
	// forward instead of restarting at 0001.
	for _, contract := range []string{first.ID, third.ID} {
		if err := svc.DeleteContract(ctx, contract); err != nil {
			t.Fatalf("delete %s: %v", contract, err)
		}
	}
	fourth := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "合同四", PartyBID: party.ID,
	})
	if fourth.ContractNo != "HT-2026-0004" {
		t.Fatalf("number recycled after deleting all: %q", fourth.ContractNo)
	}
}

// 手工输入的小写编号也抬高自动序列：自动分配不再发出仅大小写不同的重复号。
func TestContractNumberCaseInsensitiveManualNumber(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "李四")

	manual := mustContract(t, svc, service.ContractInput{
		ContractNo: "ht-2026-0007", Year: 2026, Title: "手工编号合同", PartyBID: party.ID,
	})
	if manual.ContractNo != "ht-2026-0007" {
		t.Fatalf("manual number rewritten: %q", manual.ContractNo)
	}
	next := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "自动编号合同", PartyBID: party.ID,
	})
	if next.ContractNo != "HT-2026-0008" {
		t.Fatalf("auto number = %q, want HT-2026-0008", next.ContractNo)
	}
	if mark, err := rd.GetMeta(ctx, "contract_no_seq:HT-2026-"); err != nil || mark != "8" {
		t.Fatalf("high water = %q err=%v, want 8", mark, err)
	}

	// The lowercase manual number is deleted as well: its suffix is already
	// above the high water mark, so 0009 follows instead of a recycled number.
	if err := svc.DeleteContract(ctx, manual.ID); err != nil {
		t.Fatalf("delete manual: %v", err)
	}
	afterDelete := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "删除后合同", PartyBID: party.ID,
	})
	if afterDelete.ContractNo != "HT-2026-0009" {
		t.Fatalf("auto number after delete = %q, want HT-2026-0009", afterDelete.ContractNo)
	}
}

// Excel 预览是 dry-run：不分配编号、不写高水位，正式创建仍从 0001 开始。
func TestContractPreviewDoesNotAllocateContractNumber(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	template, err := svc.TemplateWorkbook(ctx)
	if err != nil {
		t.Fatal(err)
	}
	workbook := editWorkbook(t, template, func(f *excelize.File, header []string) {
		setCell(t, f, header, "年度", 2, "2026")
		setCell(t, f, header, "合同名称", 2, "预览合同")
		setCell(t, f, header, "相对方", 2, "预览租户")
	})
	preview, err := svc.PreviewImport(ctx, workbook, service.ImportOptions{})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Summary.Create != 1 {
		t.Fatalf("preview summary = %+v", preview.Summary)
	}
	if mark, err := rd.GetMeta(ctx, "contract_no_seq:HT-2026-"); err != nil || mark != "" {
		t.Fatalf("preview wrote high water = %q err=%v", mark, err)
	}
	if stats, err := rd.Stats(ctx); err != nil || stats.Contracts != 0 {
		t.Fatalf("preview wrote contracts: %+v err=%v", stats, err)
	}

	party := mustParty(t, svc, "王五")
	created := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "正式合同", PartyBID: party.ID,
	})
	if created.ContractNo != "HT-2026-0001" {
		t.Fatalf("first committed number = %q, want HT-2026-0001", created.ContractNo)
	}
}
