package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// InsertPayment inserts one payment row. The service assigns the receipt
// number under its write lock; the unique index on receipt_no is the last
// resort against a duplicate and surfaces as ErrDuplicateReceiptNo so the
// allocator can retry. Payments are immutable: corrections happen by voiding
// and recording a new receipt, never by editing.
func (s *Store) InsertPayment(ctx context.Context, p *model.Payment) error {
	if p == nil {
		return fmt.Errorf("payment is nil")
	}
	if p.ID == "" {
		id, err := model.NewID("pay")
		if err != nil {
			return err
		}
		p.ID = id
	}
	if p.ContractID == "" {
		return fmt.Errorf("payment contract id is required")
	}
	if p.Direction == "" {
		p.Direction = model.PaymentDirectionIn
	}
	switch p.Direction {
	case model.PaymentDirectionIn, model.PaymentDirectionOut:
	default:
		return fmt.Errorf("invalid payment direction %q", p.Direction)
	}
	if p.Category == "" {
		p.Category = model.PaymentCategoryRent
	}
	switch p.Category {
	case model.PaymentCategoryRent, model.PaymentCategoryDeposit, model.PaymentCategoryOther:
	default:
		return fmt.Errorf("invalid payment category %q", p.Category)
	}
	if p.Amount < 0 {
		return fmt.Errorf("payment amount must not be negative")
	}
	now := model.Now()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO payments (id, contract_id, receipt_no, direction, category,
			paid_on, amount, method, note, related_payment_id, voided,
			voided_at, void_note, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, '', '', ?, ?)`,
		p.ID, p.ContractID, p.ReceiptNo, p.Direction, p.Category,
		p.PaidOn, p.Amount, p.Method, p.Note, p.RelatedPaymentID,
		formatTime(p.CreatedAt), formatTime(p.UpdatedAt))
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "UNIQUE constraint failed") && strings.Contains(msg, "receipt_no") {
			return fmt.Errorf("%w: %s", ErrDuplicateReceiptNo, p.ReceiptNo)
		}
		return fmt.Errorf("insert payment: %w", err)
	}
	return nil
}

// VoidPayment marks one payment voided. Already voided rows are left untouched
// and reported as not found; the service pre-checks state under its write lock
// so the caller sees a precise conflict message.
func (s *Store) VoidPayment(ctx context.Context, id, voidedAt, note string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE payments
		SET voided = 1, voided_at = ?, void_note = ?, updated_at = ?
		WHERE id = ? AND voided = 0`,
		voidedAt, note, formatTime(model.Now()), id)
	if err != nil {
		return fmt.Errorf("void payment: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
