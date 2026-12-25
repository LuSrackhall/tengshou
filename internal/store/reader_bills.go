package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Bill is one stored bill row with its frozen rule snapshot and detail lines.
// Amounts are integer cents; service and API layers build on this row.
type Bill struct {
	ID               string
	ContractID       string
	BillNo           string
	PeriodIndex      int
	PeriodStart      string
	PeriodEnd        string
	AmountCents      int64
	DetailJSON       string
	RuleSnapshotJSON string
	Status           string
	Note             string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ContractBilling is one contract's stored billing rule override.
type ContractBilling struct {
	ContractID string
	RulesJSON  string
	RateCents  int64
	UpdatedAt  time.Time
}

const billStatusGenerated = "generated"
const billStatusVoided = "voided"

const billColumns = `id, contract_id, bill_no, period_index, period_start, period_end,
	amount_cents, detail_json, rule_snapshot_json, status, note, created_at, updated_at`

func scanBill(sc scanner) (Bill, error) {
	var b Bill
	var createdAt, updatedAt string
	if err := sc.Scan(&b.ID, &b.ContractID, &b.BillNo, &b.PeriodIndex,
		&b.PeriodStart, &b.PeriodEnd, &b.AmountCents, &b.DetailJSON,
		&b.RuleSnapshotJSON, &b.Status, &b.Note, &createdAt, &updatedAt); err != nil {
		return Bill{}, err
	}
	b.CreatedAt = parseTime(createdAt)
	b.UpdatedAt = parseTime(updatedAt)
	return b, nil
}

func scanContractBilling(sc scanner) (ContractBilling, error) {
	var cb ContractBilling
	var updatedAt string
	if err := sc.Scan(&cb.ContractID, &cb.RulesJSON, &cb.RateCents, &updatedAt); err != nil {
		return ContractBilling{}, err
	}
	cb.UpdatedAt = parseTime(updatedAt)
	return cb, nil
}

// GetBill returns one bill by id.
func (r *Reader) GetBill(ctx context.Context, id string) (Bill, error) {
	b, err := scanBill(r.db.QueryRowContext(ctx,
		`SELECT `+billColumns+` FROM bills WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Bill{}, ErrNotFound
	}
	return b, err
}

// GetBillByNo returns one bill by its bill number.
func (r *Reader) GetBillByNo(ctx context.Context, billNo string) (Bill, error) {
	b, err := scanBill(r.db.QueryRowContext(ctx,
		`SELECT `+billColumns+` FROM bills WHERE bill_no = ?`, billNo))
	if errors.Is(err, sql.ErrNoRows) {
		return Bill{}, ErrNotFound
	}
	return b, err
}

// ListBillsByContract returns one contract's bills, newest period first.
func (r *Reader) ListBillsByContract(ctx context.Context, contractID string) ([]Bill, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+billColumns+` FROM bills WHERE contract_id = ?
		 ORDER BY period_start DESC, period_end DESC, id DESC`, contractID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Bill{}
	for rows.Next() {
		b, err := scanBill(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, b)
	}
	return items, rows.Err()
}

// MaxBillNoSuffixForYear returns the highest numeric suffix stored under
// BZ-YYYY-, used together with the app_meta high water mark.
func (r *Reader) MaxBillNoSuffixForYear(ctx context.Context, prefix string) (int, error) {
	var maxSuffix sql.NullInt64
	err := r.db.QueryRowContext(ctx,
		`SELECT MAX(CAST(SUBSTR(bill_no, ?) AS INTEGER))
		 FROM bills WHERE bill_no LIKE ?`,
		len(prefix)+1, prefix+"%").Scan(&maxSuffix)
	if err != nil {
		return 0, err
	}
	if !maxSuffix.Valid {
		return 0, nil
	}
	return int(maxSuffix.Int64), nil
}

// GetContractBilling returns one contract's rule override, or ErrNotFound.
func (r *Reader) GetContractBilling(ctx context.Context, contractID string) (ContractBilling, error) {
	cb, err := scanContractBilling(r.db.QueryRowContext(ctx,
		`SELECT contract_id, rules_json, rate_cents, updated_at
		 FROM contract_billing WHERE contract_id = ?`, contractID))
	if errors.Is(err, sql.ErrNoRows) {
		return ContractBilling{}, ErrNotFound
	}
	return cb, err
}

// ActiveBillExists reports whether the contract has a generated bill for
// [periodStart, periodEnd].
func (r *Reader) ActiveBillExists(ctx context.Context, contractID, periodStart, periodEnd string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM bills
		 WHERE contract_id = ? AND period_start = ? AND period_end = ? AND status = ?`,
		contractID, periodStart, periodEnd, billStatusGenerated).Scan(&n)
	return n > 0, err
}

// BillStatusCounts returns the number of generated and voided bills.
func (r *Reader) BillStatusCounts(ctx context.Context) (generated, voided int, err error) {
	rows, err := r.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM bills GROUP BY status`)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return 0, 0, err
		}
		switch status {
		case billStatusGenerated:
			generated = n
		case billStatusVoided:
			voided = n
		}
	}
	return generated, voided, rows.Err()
}
