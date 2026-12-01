package store_test

import (
	"context"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func TestMaxContractNumberSuffix(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	for _, number := range []string{
		"HT-2026-0001", "HT-2026-0007", "HT-2025-0099", "C-manual", "HT-2026-补录",
	} {
		contract := model.Contract{ContractNo: number, Title: "测试合同"}
		if err := st.PutContract(ctx, &contract); err != nil {
			t.Fatalf("put %s: %v", number, err)
		}
	}
	rd := mustReader(t, st)

	got, err := rd.MaxContractNumberSuffix(ctx, "HT-2026-")
	if err != nil {
		t.Fatal(err)
	}
	if got != 7 {
		t.Fatalf("suffix = %d, want 7", got)
	}

	// A lowercase manually entered number shares the same sequence: the SQL
	// LIKE is already case-insensitive, and the Go-side prefix trim must match.
	lowercase := model.Contract{ContractNo: "ht-2026-0012", Title: "小写编号合同"}
	if err := st.PutContract(ctx, &lowercase); err != nil {
		t.Fatalf("put lowercase: %v", err)
	}
	got, err = rd.MaxContractNumberSuffix(ctx, "HT-2026-")
	if err != nil {
		t.Fatal(err)
	}
	if got != 12 {
		t.Fatalf("case-insensitive suffix = %d, want 12", got)
	}

	got, err = rd.MaxContractNumberSuffix(ctx, "HT-2027-")
	if err != nil {
		t.Fatal(err)
	}
	if got != 0 {
		t.Fatalf("empty-year suffix = %d, want 0", got)
	}

	// An empty prefix counts only pure numeric numbers; the HT-/C- shaped ones
	// are not plain integers and stay ignored.
	numeric := model.Contract{ContractNo: "0042", Title: "纯数字编号合同"}
	if err := st.PutContract(ctx, &numeric); err != nil {
		t.Fatalf("put numeric: %v", err)
	}
	got, err = rd.MaxContractNumberSuffix(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != 42 {
		t.Fatalf("empty-prefix suffix = %d, want 42", got)
	}
}
