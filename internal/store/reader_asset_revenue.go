package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// AssetRevenueFilter narrows the asset revenue read model (WI-01). Status and
// LeaseStatus have the same meaning as the asset list filter (asset enabled
// state / lease state, not contract status). Limit and Offset are kept for the
// service envelope, but ListAssetRevenueRows ignores them and returns the
// whole filtered set for the service layer to sort, summarise and paginate.
type AssetRevenueFilter struct {
	AssetID     string
	Query       string
	Year        int
	LeaseStart  string
	LeaseEnd    string
	Status      string
	LeaseStatus string
	Limit       int
	Offset      int
}

type revenueContract struct {
	ID         string
	ContractNo string
	Title      string
	PartyBID   string
	LeaseStart string
	LeaseEnd   string
	AssetID    string
}

type revenuePair struct {
	contractID string
	assetID    string
	amount     float64
	legacy     bool
}

type revenueAgg struct {
	cents            int64
	snapshotCount    int
	legacyCount      int
	hasLatest        bool
	latestLeaseStart string
	latestLeaseEnd   string
	latestContractNo string
	latestContractID string
}

const assetRevenueBatchSize = 200

// ListAssetRevenueRows returns the full asset revenue row set for f:
//
//   - one row per asset from the ListAssets base (Status / LeaseStatus same
//     source as the asset list; Query is deliberately NOT passed to ListAssets
//     because the keyword union is decided per contract-asset pair below),
//   - plus orphan snapshot rows whose asset archive is gone.
//
// Rows are stably ordered by asset name and id, never by amount, and the
// slice is never nil. Limit / Offset are ignored: WI-02's service sorts the
// complete set and computes summary, ranking and pagination itself.
func (r *Reader) ListAssetRevenueRows(ctx context.Context, f AssetRevenueFilter) ([]model.AssetRevenueRow, error) {
	f.AssetID = strings.TrimSpace(f.AssetID)
	f.Query = strings.TrimSpace(f.Query)
	f.LeaseStart = strings.TrimSpace(f.LeaseStart)
	f.LeaseEnd = strings.TrimSpace(f.LeaseEnd)
	base, err := r.listAssetRevenueBase(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("list asset revenue base: %w", err)
	}
	aggs, err := r.assetRevenueAggregates(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("aggregate asset revenue: %w", err)
	}
	today := model.BusinessDate(time.Now())
	rows := make([]model.AssetRevenueRow, 0, len(base)+len(aggs))
	seen := make(map[string]bool, len(base))
	for _, a := range base {
		seen[a.ID] = true
		rows = append(rows, assetRevenueRowFromAsset(a, aggs[a.ID], today))
	}
	for id, ag := range aggs {
		if seen[id] {
			continue
		}
		row, ok, err := r.assetRevenueOrphanRow(ctx, id, ag, f, today)
		if err != nil {
			return nil, fmt.Errorf("asset revenue orphan row %s: %w", id, err)
		}
		if ok {
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].AssetName != rows[j].AssetName {
			return rows[i].AssetName < rows[j].AssetName
		}
		return rows[i].AssetID < rows[j].AssetID
	})
	return rows, nil
}

// listAssetRevenueBase pages through the full ListAssets base (500 per page)
// so no asset is dropped by the list's single-page limit.
func (r *Reader) listAssetRevenueBase(ctx context.Context, f AssetRevenueFilter) ([]model.Asset, error) {
	out := []model.Asset{}
	for offset := 0; ; {
		page, err := r.ListAssets(ctx, model.ListFilter{
			Status: f.Status, LeaseStatus: f.LeaseStatus,
			Limit: 500, Offset: offset,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		offset += len(page.Items)
		if len(page.Items) == 0 || offset >= page.Total {
			break
		}
	}
	return out, nil
}

// assetRevenueContracts returns the contracts in the revenue scope:
// active or terminated (draft and archived are excluded by the status
// predicate; contracts has no archived column), plus the year, lease overlap
// and exact asset filters when present.
func (r *Reader) assetRevenueContracts(ctx context.Context, f AssetRevenueFilter) ([]revenueContract, error) {
	query := `SELECT c.id, c.contract_no, c.title, COALESCE(c.party_b_id, ''),
		       c.lease_start, c.lease_end, COALESCE(c.asset_id, '')
		FROM contracts c
		WHERE c.status IN ('active', 'terminated')`
	args := []any{}
	if f.Year > 0 {
		query += ` AND c.year = ?`
		args = append(args, f.Year)
	}
	if f.LeaseStart != "" || f.LeaseEnd != "" {
		query += ` AND c.lease_start <> '' AND c.lease_end <> ''`
		if f.LeaseStart != "" {
			query += ` AND c.lease_end >= ?`
			args = append(args, f.LeaseStart)
		}
		if f.LeaseEnd != "" {
			query += ` AND c.lease_start <= ?`
			args = append(args, f.LeaseEnd)
		}
	}
	if f.AssetID != "" {
		query += ` AND (EXISTS (SELECT 1 FROM contract_assets ca WHERE ca.contract_id = c.id AND ca.asset_id = ?)
			OR (c.asset_id = ? AND NOT EXISTS (SELECT 1 FROM contract_assets ca2 WHERE ca2.contract_id = c.id)))`
		args = append(args, f.AssetID, f.AssetID)
	}
	query += ` ORDER BY c.id`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []revenueContract{}
	for rows.Next() {
		var c revenueContract
		if err := rows.Scan(&c.ID, &c.ContractNo, &c.Title, &c.PartyBID,
			&c.LeaseStart, &c.LeaseEnd, &c.AssetID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// assetRevenuePairs loads every contract→asset pair for the candidate
// contracts in batches (<= 200 ids per IN list): stored contract_assets rows
// with their amount, then the legacy asset_id fallback (amount 0, legacy=true)
// for contracts that have no contract_assets row.
func (r *Reader) assetRevenuePairs(ctx context.Context, contractIDs []string) ([]revenuePair, error) {
	out := []revenuePair{}
	for start := 0; start < len(contractIDs); start += assetRevenueBatchSize {
		end := start + assetRevenueBatchSize
		if end > len(contractIDs) {
			end = len(contractIDs)
		}
		ids := contractIDs[start:end]
		args := make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		rows, err := r.db.QueryContext(ctx,
			`SELECT ca.contract_id, ca.asset_id, ca.amount
			 FROM contract_assets ca
			 WHERE ca.contract_id IN (`+placeholders+`)
			 ORDER BY ca.contract_id, ca.position, ca.asset_id`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p revenuePair
			if err := rows.Scan(&p.contractID, &p.assetID, &p.amount); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, p)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()

		legacy, err := r.db.QueryContext(ctx,
			`SELECT c.id, c.asset_id
			 FROM contracts c
			 WHERE c.id IN (`+placeholders+`) AND c.asset_id <> ''
			   AND NOT EXISTS (SELECT 1 FROM contract_assets ca WHERE ca.contract_id = c.id)
			 ORDER BY c.id`, args...)
		if err != nil {
			return nil, err
		}
		for legacy.Next() {
			var p revenuePair
			if err := legacy.Scan(&p.contractID, &p.assetID); err != nil {
				legacy.Close()
				return nil, err
			}
			p.legacy = true
			out = append(out, p)
		}
		if err := legacy.Err(); err != nil {
			legacy.Close()
			return nil, err
		}
		legacy.Close()
	}
	return out, nil
}

// assetRevenueAggregates sums every qualifying (contract, asset) pair per asset
// and records the latest lease by lease_end (ties: contract_no then contract id).
func (r *Reader) assetRevenueAggregates(ctx context.Context, f AssetRevenueFilter) (map[string]*revenueAgg, error) {
	contracts, err := r.assetRevenueContracts(ctx, f)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]revenueContract, len(contracts))
	ids := make([]string, 0, len(contracts))
	for _, c := range contracts {
		byID[c.ID] = c
		ids = append(ids, c.ID)
	}
	pairs, err := r.assetRevenuePairs(ctx, ids)
	if err != nil {
		return nil, err
	}
	var assetHits, contractHits map[string]bool
	if f.Query != "" {
		assetHits, contractHits, err = r.assetRevenueQueryMatches(ctx, f.Query)
		if err != nil {
			return nil, err
		}
	}
	aggs := map[string]*revenueAgg{}
	for _, p := range pairs {
		if f.AssetID != "" && p.assetID != f.AssetID {
			continue
		}
		if f.Query != "" && !contractHits[p.contractID] && !assetHits[p.assetID] &&
			!strings.Contains(strings.ToLower(p.assetID), strings.ToLower(f.Query)) {
			continue
		}
		c := byID[p.contractID]
		ag := aggs[p.assetID]
		if ag == nil {
			ag = &revenueAgg{}
			aggs[p.assetID] = ag
		}
		if p.legacy {
			ag.legacyCount++
		} else {
			ag.snapshotCount++
			ag.cents += int64(math.Round(p.amount * 100))
		}
		if c.LeaseEnd != "" && revenueLatestBetter(c, ag) {
			ag.hasLatest = true
			ag.latestLeaseStart = c.LeaseStart
			ag.latestLeaseEnd = c.LeaseEnd
			ag.latestContractNo = c.ContractNo
			ag.latestContractID = c.ID
		}
	}
	return aggs, nil
}

func revenueLatestBetter(c revenueContract, ag *revenueAgg) bool {
	if !ag.hasLatest {
		return true
	}
	if c.LeaseEnd != ag.latestLeaseEnd {
		return c.LeaseEnd > ag.latestLeaseEnd
	}
	if c.ContractNo != ag.latestContractNo {
		return c.ContractNo < ag.latestContractNo
	}
	return c.ID < ag.latestContractID
}

// assetRevenueQueryMatches resolves the q union at pair granularity: a
// contract-side hit (contract no / title / party_b name) keeps all its pairs;
// an asset-side hit (id / name / address / room_no / current tenant) keeps
// only the matching asset's pair.
func (r *Reader) assetRevenueQueryMatches(ctx context.Context, q string) (assetHits, contractHits map[string]bool, err error) {
	like := "%" + q + "%"
	assetHits = map[string]bool{}
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT a.id FROM assets a
		WHERE a.id LIKE ? OR a.name LIKE ?
		   OR COALESCE(json_extract(a.data_json, '$.address'), '') LIKE ?
		   OR COALESCE(json_extract(a.data_json, '$.room_no'), '') LIKE ?
		   OR EXISTS (SELECT 1 FROM contracts c JOIN parties p ON p.id = c.party_b_id
		              WHERE c.status = 'active'
		                AND (c.asset_id = a.id OR EXISTS (SELECT 1 FROM contract_assets ca
		                      WHERE ca.contract_id = c.id AND ca.asset_id = a.id))
		                AND p.name LIKE ?)`, like, like, like, like, like)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		assetHits[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()

	contractHits = map[string]bool{}
	contractRows, err := r.db.QueryContext(ctx,
		`SELECT DISTINCT c.id FROM contracts c
		 WHERE c.contract_no LIKE ? OR c.title LIKE ?
		    OR c.party_b_id IN (SELECT id FROM parties WHERE name LIKE ?)`, like, like, like)
	if err != nil {
		return nil, nil, err
	}
	for contractRows.Next() {
		var id string
		if err := contractRows.Scan(&id); err != nil {
			contractRows.Close()
			return nil, nil, err
		}
		contractHits[id] = true
	}
	if err := contractRows.Err(); err != nil {
		contractRows.Close()
		return nil, nil, err
	}
	contractRows.Close()
	return assetHits, contractHits, nil
}

// assetRevenueRowFromAsset renders a base asset row: mixed snapshot fields
// come from the aggregate, everything else directly from ListAssets so the
// list and revenue views share one derivation (days_remaining, lease_status).
func assetRevenueRowFromAsset(a model.Asset, ag *revenueAgg, today string) model.AssetRevenueRow {
	row := model.AssetRevenueRow{
		AssetID:             a.ID,
		AssetName:           a.Name,
		ActiveContractCount: a.ActiveContractCount,
		DaysRemaining:       cloneIntPtr(a.DaysRemaining),
		LeaseStatus:         a.LeaseStatus,
		Enabled:             a.Enabled,
		CurrentLeaseEnd:     a.CurrentLeaseEnd,
		CurrentContractNo:   a.CurrentContractNo,
	}
	fillAssetRevenueAgg(&row, ag)
	if a.CurrentLeaseEnd != "" {
		row.ExpiryState = deriveExpiryState(model.ContractActive, a.CurrentLeaseEnd, today)
	}
	return row
}

func fillAssetRevenueAgg(row *model.AssetRevenueRow, ag *revenueAgg) {
	row.TotalContractedText = "0.00"
	row.NoSnapshotOnly = true
	if ag == nil {
		return
	}
	row.TotalContractedCents = ag.cents
	row.TotalContractedText = formatAssetRevenueCents(ag.cents)
	row.SnapshotCount = ag.snapshotCount
	row.LegacySnapshotCount = ag.legacyCount
	row.HasSnapshot = ag.snapshotCount > 0
	row.NoSnapshotOnly = ag.snapshotCount == 0
	if ag.hasLatest {
		row.LatestLeaseStart = ag.latestLeaseStart
		row.LatestLeaseEnd = ag.latestLeaseEnd
		row.LatestContractNo = ag.latestContractNo
		row.LatestContractID = ag.latestContractID
	}
}

// formatAssetRevenueCents renders integer cents as a fixed two-decimal yuan
// string without any float64 formatting (negative sign handled first).
func formatAssetRevenueCents(cents int64) string {
	if cents < 0 {
		return "-" + formatAssetRevenueCents(-cents)
	}
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// assetRevenueOrphanRow appends an aggregate row whose asset is not in the
// ListAssets base (archive deleted). It follows the same status / lease_status
// filter semantics: the archive field is unknown (enabled=false), lease status
// is derived from ActiveContractCount > 0.
func (r *Reader) assetRevenueOrphanRow(ctx context.Context, id string, ag *revenueAgg, f AssetRevenueFilter, today string) (model.AssetRevenueRow, bool, error) {
	a, err := r.GetAsset(ctx, id)
	if err == nil {
		if !assetRevenueStatusAllowed(a.Enabled, a.LeaseStatus, f) {
			return model.AssetRevenueRow{}, false, nil
		}
		return assetRevenueRowFromAsset(a, ag, today), true, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return model.AssetRevenueRow{}, false, err
	}
	count, err := r.assetRevenueActiveContractCount(ctx, id)
	if err != nil {
		return model.AssetRevenueRow{}, false, err
	}
	leaseStatus := model.LeaseStatusVacant
	if count > 0 {
		leaseStatus = model.LeaseStatusRented
	}
	if !assetRevenueStatusAllowed(false, leaseStatus, f) {
		return model.AssetRevenueRow{}, false, nil
	}
	row := model.AssetRevenueRow{
		AssetID:             id,
		AssetName:           id,
		ActiveContractCount: count,
		LeaseStatus:         leaseStatus,
		Enabled:             false,
	}
	fillAssetRevenueAgg(&row, ag)
	return row, true, nil
}

func assetRevenueStatusAllowed(enabled bool, leaseStatus string, f AssetRevenueFilter) bool {
	switch f.Status {
	case "enabled":
		if !enabled {
			return false
		}
	case "disabled":
		if enabled {
			return false
		}
	}
	switch f.LeaseStatus {
	case model.LeaseStatusRented:
		return leaseStatus == model.LeaseStatusRented
	case model.LeaseStatusVacant:
		return leaseStatus == model.LeaseStatusVacant
	}
	return true
}

func (r *Reader) assetRevenueActiveContractCount(ctx context.Context, assetID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT c.id) FROM contracts c
		 WHERE c.status = 'active'
		   AND (c.asset_id = ? OR EXISTS (SELECT 1 FROM contract_assets ca
		         WHERE ca.contract_id = c.id AND ca.asset_id = ?))`,
		assetID, assetID).Scan(&n)
	return n, err
}
