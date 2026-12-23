package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// newBusinessDateBoundaryService builds a Service whose clock is fixed at
// 2026-12-12 00:30 Asia/Shanghai (UTC is still 2026-12-11 16:30).
func newBusinessDateBoundaryService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rd, err := st.Reader()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rd.Close() })
	svc := New(st, rd, "测试员")
	svc.now = func() time.Time { return time.Date(2026, 12, 12, 0, 30, 0, 0, time.Local) }
	return svc
}

func TestStatsShanghaiEarlyMorningBoundary(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() { time.Local = orig }()

	svc := newBusinessDateBoundaryService(t)
	ctx := context.Background()
	party, _, err := svc.SaveParty(ctx, PartyInput{Kind: model.PartyPerson, Name: "边界租户"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ title, leaseEnd string }{
		{"今天到期", "2026-12-12"},
		{"昨天到期", "2026-12-11"},
		{"远期", "2027-01-15"},
	} {
		if _, _, err := svc.SaveContract(ctx, ContractInput{
			Year: 2026, Title: tc.title, PartyBID: party.ID, Status: "生效", LeaseEnd: tc.leaseEnd,
		}); err != nil {
			t.Fatalf("save %s: %v", tc.title, err)
		}
	}
	stats, err := svc.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.ExpiringContracts != 1 || stats.ExpiredContracts != 1 {
		t.Fatalf("stats expiring/expired = %d/%d, want 1/1", stats.ExpiringContracts, stats.ExpiredContracts)
	}
}

func TestRenewalDraftShanghaiEarlyMorningDefaults(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() { time.Local = orig }()

	svc := newBusinessDateBoundaryService(t)
	ctx := context.Background()
	party, _, err := svc.SaveParty(ctx, PartyInput{Kind: model.PartyPerson, Name: "续签边界租户"})
	if err != nil {
		t.Fatal(err)
	}
	source, _, err := svc.SaveContract(ctx, ContractInput{
		Year: 2025, Title: "续签边界原合同", PartyBID: party.ID, Status: "生效",
	})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := svc.RenewalDraft(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Input.SignedOn != "2026-12-12" || draft.Input.LeaseStart != "2026-12-12" {
		t.Fatalf("draft defaults = signed_on %q lease_start %q, want 2026-12-12", draft.Input.SignedOn, draft.Input.LeaseStart)
	}
	if draft.Input.Year != 2026 {
		t.Fatalf("draft year = %d, want 2026", draft.Input.Year)
	}
}

func TestRenewalTerminationDateShanghaiEarlyMorningDefault(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() { time.Local = orig }()

	svc := newBusinessDateBoundaryService(t)
	date, needsConfirm, err := svc.renewalTerminationDate(model.Contract{}, model.Contract{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if needsConfirm || date != "2026-12-12" {
		t.Fatalf("renewalTerminationDate default = %q needsConfirm=%v, want 2026-12-12 false", date, needsConfirm)
	}
}
