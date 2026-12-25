package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// ErrDuplicateBillNo is returned when a bill number is already used.
var ErrDuplicateBillNo = errors.New("duplicate bill number")

// ErrDuplicateBillPeriod is returned when an active bill already covers the period.
var ErrDuplicateBillPeriod = errors.New("duplicate bill period")

// InsertBill inserts one bill row. The service assigns bill_no under its write
// lock; the unique indexes are the last-resort guard against duplicates.
func (s *Store) InsertBill(ctx context.Context, b *Bill) error {
	if b == nil {
		return errors.New("bill is nil")
	}
	if b.ID == "" {
		id, err := model.NewID("bil")
		if err != nil {
			return err
		}
		b.ID = id
	}
	if strings.TrimSpace(b.ContractID) == "" {
		return errors.New("bill contract id is required")
	}
	if strings.TrimSpace(b.BillNo) == "" {
		return errors.New("bill number is required")
	}
	if b.PeriodStart == "" || b.PeriodEnd == "" {
		return errors.New("bill period start and end are required")
	}
	if b.Status == "" {
		b.Status = billStatusGenerated
	}
	if b.Status != billStatusGenerated && b.Status != billStatusVoided {
		return fmt.Errorf("invalid bill status %q", b.Status)
	}
	if b.DetailJSON == "" {
		b.DetailJSON = "[]"
	}
	if b.RuleSnapshotJSON == "" {
		b.RuleSnapshotJSON = "{}"
	}
	now := model.Now()
	if b.CreatedAt.IsZero() {
		b.CreatedAt = now
	}
	b.UpdatedAt = now
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO bills (id, contract_id, bill_no, period_index, period_start, period_end,
			amount_cents, detail_json, rule_snapshot_json, status, note, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.ContractID, b.BillNo, b.PeriodIndex, b.PeriodStart, b.PeriodEnd,
		b.AmountCents, b.DetailJSON, b.RuleSnapshotJSON, b.Status, b.Note,
		formatTime(b.CreatedAt), formatTime(b.UpdatedAt))
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "UNIQUE constraint failed") {
			if strings.Contains(msg, "bills.bill_no") {
				return fmt.Errorf("%w: %s", ErrDuplicateBillNo, b.BillNo)
			}
			if strings.Contains(msg, "idx_bills_active_period") ||
				(strings.Contains(msg, "bills.contract_id") && strings.Contains(msg, "bills.period_start") && strings.Contains(msg, "bills.period_end")) {
				return fmt.Errorf("%w: %s [%s, %s]", ErrDuplicateBillPeriod, b.ContractID, b.PeriodStart, b.PeriodEnd)
			}
		}
		return fmt.Errorf("insert bill: %w", err)
	}
	return nil
}

// VoidBill marks one generated bill voided, keeping its number and snapshot.
func (s *Store) VoidBill(ctx context.Context, id, updatedAt string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE bills SET status = ?, updated_at = ?
		WHERE id = ? AND status = ?`,
		billStatusVoided, updatedAt, id, billStatusGenerated)
	if err != nil {
		return fmt.Errorf("void bill: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// PutContractBilling inserts or updates one contract's rule override.
func (s *Store) PutContractBilling(ctx context.Context, cb *ContractBilling) error {
	if cb == nil {
		return errors.New("contract billing is nil")
	}
	if strings.TrimSpace(cb.ContractID) == "" {
		return errors.New("contract billing contract id is required")
	}
	if cb.RulesJSON == "" {
		cb.RulesJSON = "{}"
	}
	cb.UpdatedAt = model.Now()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO contract_billing (contract_id, rules_json, rate_cents, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (contract_id) DO UPDATE SET
			rules_json = excluded.rules_json,
			rate_cents = excluded.rate_cents,
			updated_at = excluded.updated_at`,
		cb.ContractID, cb.RulesJSON, cb.RateCents, formatTime(cb.UpdatedAt))
	if err != nil {
		return fmt.Errorf("put contract billing: %w", err)
	}
	return nil
}

// DeleteContractBilling removes one contract's rule override.
func (s *Store) DeleteContractBilling(ctx context.Context, contractID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM contract_billing WHERE contract_id = ?`, contractID)
	if err != nil {
		return fmt.Errorf("delete contract billing: %w", err)
	}
	return nil
}
