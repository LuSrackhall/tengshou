package store

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// MaxContractNumberSuffix returns the highest numeric suffix among contract
// numbers that start with prefix, for example "HT-2026-". The prefix match is
// case-insensitive so a manually typed "ht-2026-0007" shares the HT-2026-
// sequence instead of being invisible to auto-numbering. Numbers whose suffix
// is not a plain integer are ignored.
func (r *Reader) MaxContractNumberSuffix(ctx context.Context, prefix string) (int, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT contract_no FROM contracts WHERE contract_no LIKE ?`, prefix+"%")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	maxSuffix := 0
	for rows.Next() {
		var number string
		if err := rows.Scan(&number); err != nil {
			return 0, err
		}
		suffix, ok := trimContractNoPrefix(number, prefix)
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(suffix); err == nil && n > maxSuffix {
			maxSuffix = n
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return maxSuffix, nil
}

// trimContractNoPrefix removes prefix from number ignoring case; ok is false
// when number does not start with prefix. Contract number prefixes are ASCII,
// so byte slicing is safe here.
func trimContractNoPrefix(number, prefix string) (string, bool) {
	if len(number) < len(prefix) || !strings.EqualFold(number[:len(prefix)], prefix) {
		return "", false
	}
	return number[len(prefix):], true
}

// ContractsForAsset returns non-archived contracts that reference one asset,
// optionally excluding one contract (the record being saved). The service uses
// it for the occupancy validation (active, non-terminated overlapping leases
// block saving) and for non-blocking hints. Archived contracts are excluded
// because they no longer occupy the asset; terminated contracts are returned
// so callers can distinguish them from active conflicts.
//
// S2: a contract references the asset through the contract_assets link; the
// legacy contracts.asset_id column stays as a fallback for rows the backfill
// could not reach.
func (r *Reader) ContractsForAsset(ctx context.Context, assetID, excludeID string) ([]model.Contract, error) {
	assetID = strings.TrimSpace(assetID)
	if assetID == "" {
		return []model.Contract{}, nil
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT DISTINCT `+contractColumnsAliased+` FROM contracts c
		 WHERE c.id <> ? AND c.status <> ?
		   AND (c.asset_id = ? OR EXISTS (
		     SELECT 1 FROM contract_assets ca
		     WHERE ca.contract_id = c.id AND ca.asset_id = ?))
		 ORDER BY c.lease_start, c.contract_no LIMIT 50`,
		excludeID, model.ContractArchived, assetID, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Contract{}
	for rows.Next() {
		c, err := scanContract(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CountContractLeaseExpiry counts active contracts whose lease ends within
// [today, cutoff] (expiring) and whose lease ended before today (expired).
// Rows without a lease end date are skipped because they cannot be classified.
// The dates are YYYY-MM-DD and compared as strings, matching stored values.
func (r *Reader) CountContractLeaseExpiry(ctx context.Context, today, cutoff string) (expiring, expired int, err error) {
	err = r.db.QueryRowContext(ctx,
		`SELECT
			COALESCE(SUM(CASE WHEN lease_end >= ? AND lease_end <= ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN lease_end < ? THEN 1 ELSE 0 END), 0)
		 FROM contracts
		 WHERE status = ? AND lease_end <> ''`,
		today, cutoff, today, model.ContractActive).Scan(&expiring, &expired)
	return expiring, expired, err
}

// leaseDaysRemaining computes lease_end − today for an active contract with a
// lease end date; 0 means the lease ends today and negative values are
// overdue. Dates are YYYY-MM-DD compared at day granularity in UTC, matching
// how lease dates are stored. ok is false when the contract is not active or
// has no parseable lease end.
func leaseDaysRemaining(status, leaseEnd string, now time.Time) (days int, ok bool) {
	if status != model.ContractActive || strings.TrimSpace(leaseEnd) == "" {
		return 0, false
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(leaseEnd))
	if err != nil {
		return 0, false
	}
	today, err := time.Parse("2006-01-02", now.Format("2006-01-02"))
	if err != nil {
		return 0, false
	}
	return int(end.Sub(today).Hours() / 24), true
}

// deriveDaysRemaining is the always-visible countdown (S3 / REQ-006 COUNT-1).
// It is a read-time derivation only: expiry never changes the contract status
// and never releases the asset (te-l0hh0 D4).
func deriveDaysRemaining(status, leaseEnd string, now time.Time) *int {
	days, ok := leaseDaysRemaining(status, leaseEnd, now)
	if !ok {
		return nil
	}
	return &days
}

// deriveExpiryState labels an active contract whose lease is about to end or
// has already ended. The label is a read-time reminder only: expiry never
// changes the contract status and never releases the asset (te-l0hh0 D4).
func deriveExpiryState(status, leaseEnd string, now time.Time) string {
	if status != model.ContractActive || strings.TrimSpace(leaseEnd) == "" {
		return ""
	}
	days, ok := leaseDaysRemaining(status, leaseEnd, now)
	if !ok {
		return ""
	}
	switch {
	case days < 0:
		return model.ExpiryStateExpired
	case days <= model.ExpiryReminderDays:
		return model.ExpiryStateExpiring
	default:
		return ""
	}
}

// CountContractsByAsset returns how many contracts reference an asset,
// including archived ones, so deletion cannot orphan history. S2: the
// contract_assets link counts first; the legacy asset_id column remains a
// fallback.
func (r *Reader) CountContractsByAsset(ctx context.Context, assetID string) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM contracts c
		 WHERE c.asset_id = ? OR EXISTS (
		   SELECT 1 FROM contract_assets ca
		   WHERE ca.contract_id = c.id AND ca.asset_id = ?)`,
		strings.TrimSpace(assetID), strings.TrimSpace(assetID)).Scan(&count)
	return count, err
}
