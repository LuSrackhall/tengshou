package service_test

import (
	"context"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func TestSaveContractNoChangeSkipsAuditAndTimestamp(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "零变更直调")
	created := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "直调零变更合同", PartyBID: party.ID, Amount: 1200,
		Status: model.ContractActive,
	})

	countUpdates := func() int {
		logs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{
			Entity: model.ChangeEntityContract, EntityID: created.ID, Limit: 50,
		})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, item := range logs.Items {
			if item.Action == model.ChangeActionUpdate {
				count++
			}
			if item.Action == model.ChangeActionUpdate && len(item.Changes) == 0 {
				t.Fatalf("ghost audit with zero changes: %+v", item)
			}
		}
		return count
	}
	before := countUpdates()

	kept, _, err := svc.SaveContract(ctx, service.ContractInput{
		ID: created.ID, Year: 2026, Title: created.Title, PartyBID: party.ID,
		Amount: 1200, Status: model.ContractActive,
	})
	if err != nil {
		t.Fatalf("no-change save: %v", err)
	}
	if !kept.UpdatedAt.Equal(created.UpdatedAt) || kept.Amount != created.Amount {
		t.Fatalf("no-change save altered contract: %+v -> %+v", created, kept)
	}
	if got := countUpdates(); got != before {
		t.Fatalf("ghost update audit added: %d -> %d", before, got)
	}
}
