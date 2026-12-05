package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// paymentViewColumns selects one payment joined with the contract number and
// the two party names the receipt print needs. Keep in sync with
// scanPaymentView.
const paymentViewColumns = `p.id, p.contract_id, p.receipt_no, p.direction,
	p.category, p.paid_on, p.amount, p.method, p.note, p.related_payment_id,
	p.voided, p.voided_at, p.void_note, p.created_at, p.updated_at,
	COALESCE(c.contract_no, ''), COALESCE(a.name, ''), COALESCE(b.name, '')`

const paymentViewFrom = `FROM payments p
	LEFT JOIN contracts c ON c.id = p.contract_id
	LEFT JOIN parties a ON a.id = c.party_a_id
	LEFT JOIN parties b ON b.id = c.party_b_id`

func scanPaymentView(sc scanner) (model.PaymentView, error) {
	var v model.PaymentView
	var voided int
	var createdAt, updatedAt string
	if err := sc.Scan(&v.ID, &v.ContractID, &v.ReceiptNo, &v.Direction,
		&v.Category, &v.PaidOn, &v.Amount, &v.Method, &v.Note,
		&v.RelatedPaymentID, &voided, &v.VoidedAt, &v.VoidNote,
		&createdAt, &updatedAt, &v.ContractNo, &v.PartyAName, &v.PartyBName); err != nil {
		return model.PaymentView{}, err
	}
	v.Voided = voided != 0
	v.CreatedAt = parseTime(createdAt)
	v.UpdatedAt = parseTime(updatedAt)
	if v.Voided {
		v.VoidedLabel = "作废"
	}
	return v, nil
}

// GetPayment returns one payment with contract and party names.
func (r *Reader) GetPayment(ctx context.Context, id string) (model.PaymentView, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+paymentViewColumns+` `+paymentViewFrom+` WHERE p.id = ?`, id)
	view, err := scanPaymentView(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.PaymentView{}, ErrNotFound
	}
	if err != nil {
		return model.PaymentView{}, err
	}
	return view, nil
}

// ListPayments returns the collection list, newest receipt first.
func (r *Reader) ListPayments(ctx context.Context, f model.PaymentFilter) (model.List[model.PaymentView], error) {
	f.Normalize()
	where := []string{"1=1"}
	args := []any{}
	if f.ContractID != "" {
		where = append(where, "p.contract_id = ?")
		args = append(args, f.ContractID)
	}
	if f.Category != "" {
		where = append(where, "p.category = ?")
		args = append(args, f.Category)
	}
	if f.Direction != "" {
		where = append(where, "p.direction = ?")
		args = append(args, f.Direction)
	}
	if f.DateFrom != "" {
		where = append(where, "p.paid_on >= ?")
		args = append(args, f.DateFrom)
	}
	if f.DateTo != "" {
		where = append(where, "p.paid_on <= ?")
		args = append(args, f.DateTo)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, `(p.receipt_no LIKE ? OR c.contract_no LIKE ? OR b.name LIKE ?)`)
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	if !f.IncludeVoided {
		where = append(where, "p.voided = 0")
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) `+paymentViewFrom+` WHERE `+clause, args...).Scan(&total); err != nil {
		return model.List[model.PaymentView]{}, err
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+paymentViewColumns+` `+paymentViewFrom+` WHERE `+clause+
			` ORDER BY p.paid_on DESC, p.created_at DESC, p.id DESC LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return model.List[model.PaymentView]{}, err
	}
	defer rows.Close()
	items := []model.PaymentView{}
	for rows.Next() {
		view, err := scanPaymentView(rows)
		if err != nil {
			return model.List[model.PaymentView]{}, err
		}
		items = append(items, view)
	}
	if err := rows.Err(); err != nil {
		return model.List[model.PaymentView]{}, err
	}
	return model.List[model.PaymentView]{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset}, nil
}

// ListPaymentsByContract returns every receipt of one contract (voided rows
// included; the view marks them), newest first for the detail page.
func (r *Reader) ListPaymentsByContract(ctx context.Context, contractID string) ([]model.PaymentView, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+paymentViewColumns+` `+paymentViewFrom+
			` WHERE p.contract_id = ? ORDER BY p.paid_on DESC, p.created_at DESC, p.id DESC`,
		contractID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.PaymentView{}
	for rows.Next() {
		view, err := scanPaymentView(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, view)
	}
	return items, rows.Err()
}

// MaxReceiptSeqForBook returns the highest sequence number stored under one
// receipt-book prefix (for example "SJ-01-"). Numbers are ASCII zero-padded
// integers, so the SQL CAST is exact; non-numeric tails read as 0 and never
// win the MAX.
func (r *Reader) MaxReceiptSeqForBook(ctx context.Context, prefix string) (int, error) {
	var maxSeq sql.NullInt64
	err := r.db.QueryRowContext(ctx,
		`SELECT MAX(CAST(SUBSTR(receipt_no, ?) AS INTEGER))
		 FROM payments WHERE receipt_no LIKE ?`,
		len(prefix)+1, prefix+"%").Scan(&maxSeq)
	if err != nil {
		return 0, err
	}
	if !maxSeq.Valid {
		return 0, nil
	}
	return int(maxSeq.Int64), nil
}

// CountPaymentsByContract counts every receipt of one contract, voided
// included: receipts are financial records, so their existence blocks the
// contract delete (PAY-9).
func (r *Reader) CountPaymentsByContract(ctx context.Context, contractID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM payments WHERE contract_id = ?`, contractID).Scan(&n)
	return n, err
}

// CountActiveRefunds counts the non-voided refunds that reference one
// original receipt. Voiding the original is refused until they are voided
// first (PAY-4).
func (r *Reader) CountActiveRefunds(ctx context.Context, originalID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM payments
		 WHERE related_payment_id = ? AND direction = 'out' AND voided = 0`,
		originalID).Scan(&n)
	return n, err
}

// SumRefundedCents sums the non-voided refunds of one original receipt, in
// cents, so the refund cap check never accumulates float error.
func (r *Reader) SumRefundedCents(ctx context.Context, originalID string) (int64, error) {
	var cents int64
	err := r.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(CAST(ROUND(amount * 100) AS INTEGER)), 0)
		 FROM payments
		 WHERE related_payment_id = ? AND direction = 'out' AND voided = 0`,
		originalID).Scan(&cents)
	return cents, err
}

// PaymentTotalsForContract returns the net rent and net deposit received for
// one contract, in cents: payments minus refunds, voided rows excluded. The
// other category is not part of the collection state (PAY-5).
func (r *Reader) PaymentTotalsForContract(ctx context.Context, contractID string) (rentCents, depositCents int64, err error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT direction, category, COALESCE(SUM(CAST(ROUND(amount * 100) AS INTEGER)), 0)
		FROM payments
		WHERE contract_id = ? AND voided = 0
		GROUP BY direction, category`, contractID)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var direction, category string
		var cents int64
		if err := rows.Scan(&direction, &category, &cents); err != nil {
			return 0, 0, err
		}
		sign := int64(1)
		if direction == model.PaymentDirectionOut {
			sign = -1
		}
		switch category {
		case model.PaymentCategoryRent:
			rentCents += sign * cents
		case model.PaymentCategoryDeposit:
			depositCents += sign * cents
		}
	}
	return rentCents, depositCents, rows.Err()
}

// PaymentSummaryForContract derives the collection state of one contract. The
// receivable follows the contract: the full amount, or the stored termination
// receivable once settled (PAY-5/PAY-7 share this口径 with the terminate
// dialog).
func (r *Reader) PaymentSummaryForContract(ctx context.Context, contractID string) (model.PaymentSummary, error) {
	contract, err := r.GetContract(ctx, contractID)
	if err != nil {
		return model.PaymentSummary{}, err
	}
	rentCents, depositCents, err := r.PaymentTotalsForContract(ctx, contractID)
	if err != nil {
		return model.PaymentSummary{}, err
	}
	return summarizePaymentCents(receivableCents(contract), rentCents, depositCents), nil
}

// PaymentSummariesForContracts batch-derives the collection summary of many
// contracts in one read (S5 dashboard needs the whole candidate set without an
// N+1). Receivable follows the same口径 as PaymentSummaryForContract; totals
// are summed in cents per contract so float error never accumulates, and
// voided rows are excluded.
func (r *Reader) PaymentSummariesForContracts(ctx context.Context, contracts []model.Contract) (map[string]model.PaymentSummary, error) {
	out := make(map[string]model.PaymentSummary, len(contracts))
	if len(contracts) == 0 {
		return out, nil
	}
	ids := make([]any, 0, len(contracts))
	seen := map[string]bool{}
	for _, contract := range contracts {
		id := strings.TrimSpace(contract.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	rentCents := map[string]int64{}
	depositCents := map[string]int64{}
	if len(ids) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		rows, err := r.db.QueryContext(ctx, `
			SELECT contract_id, direction, category,
			       COALESCE(SUM(CAST(ROUND(amount * 100) AS INTEGER)), 0)
			FROM payments
			WHERE contract_id IN (`+placeholders+`) AND voided = 0
			GROUP BY contract_id, direction, category`, ids...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var contractID, direction, category string
			var cents int64
			if err := rows.Scan(&contractID, &direction, &category, &cents); err != nil {
				return nil, err
			}
			sign := int64(1)
			if direction == model.PaymentDirectionOut {
				sign = -1
			}
			switch category {
			case model.PaymentCategoryRent:
				rentCents[contractID] += sign * cents
			case model.PaymentCategoryDeposit:
				depositCents[contractID] += sign * cents
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	for _, contract := range contracts {
		out[contract.ID] = summarizePaymentCents(receivableCents(contract),
			rentCents[contract.ID], depositCents[contract.ID])
	}
	return out, nil
}

// receivableCents is the contract receivable in cents: the stored termination
// receivable once settled (falling back to the full amount for rows terminated
// before settlement existed), the full amount otherwise. The pointer decides,
// not the status: archiving keeps the stored settlement, so an archived row
// must not regress to the full contract amount.
func receivableCents(contract model.Contract) int64 {
	amount := contract.Amount
	if contract.TerminationReceivable != nil {
		amount = *contract.TerminationReceivable
	}
	return int64(math.Round(amount * 100))
}

// summarizePaymentCents derives outstanding / overpaid / state from integer
// cents. A zero receivable counts as fully collected (nothing to collect);
// overpaid only when net rent exceeds it.
func summarizePaymentCents(receivable, rent, deposit int64) model.PaymentSummary {
	var outstanding, overpaid int64
	if receivable > rent {
		outstanding = receivable - rent
	}
	if rent > receivable {
		overpaid = rent - receivable
	}
	state := model.PaymentStatePaid
	switch {
	case rent > receivable:
		state = model.PaymentStateOverpaid
	case rent == 0 && receivable > 0:
		state = model.PaymentStateUnpaid
	case rent < receivable:
		state = model.PaymentStatePartial
	}
	return model.PaymentSummary{
		Receivable:      centsToYuan(receivable),
		RentReceived:    centsToYuan(rent),
		DepositReceived: centsToYuan(deposit),
		Outstanding:     centsToYuan(outstanding),
		Overpaid:        centsToYuan(overpaid),
		State:           state,
	}
}

func centsToYuan(c int64) float64 { return float64(c) / 100 }
