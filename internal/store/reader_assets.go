package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// activeContractClause matches assets referenced by at least one active
// (生效中且未终止) contract. The contract→asset link lives in contract_assets
// (S2); the legacy contracts.asset_id column stays as a fallback for rows the
// backfill could not reach. Expiry alone never releases an asset (te-l0hh0
// D4), which is why the status is checked rather than the lease dates.
const activeContractClause = `EXISTS (SELECT 1 FROM contracts c
	WHERE c.status = 'active'
	  AND (c.asset_id = a.id OR EXISTS (
	    SELECT 1 FROM contract_assets ca
	    WHERE ca.contract_id = c.id AND ca.asset_id = a.id)))`

// assetColumns is the asset projection (S3 lease view): the stored kernel
// columns plus derived values computed from contracts at read time —
//
//   - active contract count (for historically conflicting rows),
//   - the current contract: the active one with the earliest lease end (rows
//     without a lease end sort last, then by contract number),
//   - its counterparty name, lease end and signed snapshot amount for this
//     asset (0 when the linked contract has no snapshot row),
//   - the latest termination date for the vacant-days derivation.
//
// Only the name is a kernel column. Address / room number / area / note are
// ordinary asset fields stored in data_json. The rent columns (S1) are kernel
// columns: one scheme plus the three scheme amounts.
const assetColumns = `a.id, a.asset_type, a.name, a.data_json, a.enabled,
	a.rent_scheme, a.monthly_rent, a.daily_rent, a.annual_rent, a.created_at, a.updated_at,
	COALESCE(ac.active_count, 0),
	cur.id, cur.contract_no, COALESCE(cur_party.name, ''), cur.lease_end,
	(SELECT ca_amount.amount FROM contract_assets ca_amount
	 WHERE ca_amount.contract_id = cur.id AND ca_amount.asset_id = a.id),
	vac.max_terminated_on`

// assetFrom joins the derived lease view onto the assets table; pair it with
// assetColumns and an alias-`a` WHERE/ORDER BY clause.
const assetFrom = ` FROM assets a
	LEFT JOIN (
		SELECT asset_id, COUNT(DISTINCT contract_id) AS active_count FROM (
			SELECT c.id AS contract_id, c.asset_id AS asset_id FROM contracts c
			WHERE c.status = 'active' AND c.asset_id <> ''
			UNION
			SELECT ca.contract_id, ca.asset_id FROM contract_assets ca
			JOIN contracts c ON c.id = ca.contract_id
			WHERE c.status = 'active'
		)
		GROUP BY asset_id
	) ac ON ac.asset_id = a.id
	LEFT JOIN contracts cur ON cur.id = (
		SELECT c2.id FROM contracts c2
		WHERE c2.status = 'active'
		  AND (c2.asset_id = a.id OR EXISTS (
		    SELECT 1 FROM contract_assets ca2
		    WHERE ca2.contract_id = c2.id AND ca2.asset_id = a.id))
		ORDER BY CASE WHEN c2.lease_end = '' THEN 1 ELSE 0 END, c2.lease_end, c2.contract_no, c2.id
		LIMIT 1)
	LEFT JOIN parties cur_party ON cur_party.id = cur.party_b_id
	LEFT JOIN (
		SELECT asset_id, MAX(terminated_on) AS max_terminated_on FROM (
			SELECT c.asset_id AS asset_id, c.terminated_on FROM contracts c
			WHERE c.status = 'terminated' AND c.asset_id <> '' AND c.terminated_on <> ''
			UNION ALL
			SELECT ca.asset_id, c.terminated_on FROM contract_assets ca
			JOIN contracts c ON c.id = ca.contract_id
			WHERE c.status = 'terminated' AND c.terminated_on <> ''
		)
		GROUP BY asset_id
	) vac ON vac.asset_id = a.id`

// daysSince returns today − date in whole days, clamped to 0 when the stored
// date lies in the future; ok is false when date is not a YYYY-MM-DD value.
func daysSince(date, today string) (days int, ok bool) {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(date))
	if err != nil {
		return 0, false
	}
	todayDate, err := time.Parse("2006-01-02", today)
	if err != nil {
		return 0, false
	}
	days = int(todayDate.Sub(d).Hours() / 24)
	if days < 0 {
		days = 0
	}
	return days, true
}

func scanAsset(sc scanner) (model.Asset, error) {
	var a model.Asset
	var dataJSON string
	var enabled int
	var activeContracts int
	var currentContractID, currentContractNo, partyBName, leaseEnd, maxTerminatedOn sql.NullString
	var currentAssetAmount sql.NullFloat64
	var created, updated string
	if err := sc.Scan(&a.ID, &a.AssetType, &a.Name, &dataJSON, &enabled,
		&a.RentScheme, &a.MonthlyRent, &a.DailyRent, &a.AnnualRent,
		&created, &updated, &activeContracts,
		&currentContractID, &currentContractNo, &partyBName, &leaseEnd,
		&currentAssetAmount, &maxTerminatedOn); err != nil {
		return a, err
	}
	a.Data = parseJSONMap(dataJSON)
	a.Enabled = enabled != 0
	// 迁移 0021 之前写入的行理论上不存在；空方案按标准月租兜底，读取路径
	// 永远返回一个合法方案。
	if a.RentScheme == "" {
		a.RentScheme = model.RentSchemeNaturalMonth
	}
	today := model.BusinessDate(time.Now())
	a.LeaseStatus = model.LeaseStatusVacant
	if activeContracts > 0 {
		a.LeaseStatus = model.LeaseStatusRented
	}
	a.ActiveContractCount = activeContracts
	a.CurrentContractID = currentContractID.String
	a.CurrentContractNo = currentContractNo.String
	a.CurrentPartyBName = partyBName.String
	a.CurrentLeaseEnd = leaseEnd.String
	if currentAssetAmount.Valid {
		a.CurrentAssetAmount = currentAssetAmount.Float64
	}
	// 剩余天数只对在租且有到期日的资产有意义；空置天数只在空置时展示，
	// 按最近一次终止日期起算（无终止记录留空）。
	if a.LeaseStatus == model.LeaseStatusRented && a.CurrentLeaseEnd != "" {
		a.DaysRemaining = deriveDaysRemaining(model.ContractActive, a.CurrentLeaseEnd, today)
	}
	if a.LeaseStatus == model.LeaseStatusVacant && maxTerminatedOn.Valid {
		if days, ok := daysSince(maxTerminatedOn.String, today); ok {
			a.VacantDays = &days
		}
	}
	a.CreatedAt, a.UpdatedAt = parseTime(created), parseTime(updated)
	return a, nil
}

// ListAssets returns assets matching f. Query matches the name, the default
// address / room number field values and the current tenant name; Status
// limits to enabled or disabled records, LeaseStatus to rented or vacant
// (stacking with Status).
func (r *Reader) ListAssets(ctx context.Context, f model.ListFilter) (model.List[model.Asset], error) {
	f.Normalize()
	where := []string{"1=1"}
	args := []any{}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, `(a.name LIKE ? OR json_extract(a.data_json, '$.address') LIKE ?`+
			` OR json_extract(a.data_json, '$.room_no') LIKE ?`+
			` OR EXISTS (SELECT 1 FROM contracts c JOIN parties p ON p.id = c.party_b_id`+
			`   WHERE c.status = 'active'`+
			`     AND (c.asset_id = a.id OR EXISTS (`+
			`       SELECT 1 FROM contract_assets ca`+
			`       WHERE ca.contract_id = c.id AND ca.asset_id = a.id))`+
			`     AND p.name LIKE ?))`)
		like := "%" + q + "%"
		args = append(args, like, like, like, like)
	}
	switch f.Status {
	case "enabled":
		where = append(where, "a.enabled = 1")
	case "disabled":
		where = append(where, "a.enabled = 0")
	}
	switch f.LeaseStatus {
	case model.LeaseStatusRented:
		where = append(where, activeContractClause)
	case model.LeaseStatusVacant:
		where = append(where, "NOT "+activeContractClause)
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets a WHERE `+clause, args...).Scan(&total); err != nil {
		return model.List[model.Asset]{}, err
	}
	query := `SELECT ` + assetColumns + assetFrom + ` WHERE ` + clause +
		` ORDER BY a.name, a.id LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, query, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return model.List[model.Asset]{}, err
	}
	defer rows.Close()
	items := []model.Asset{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return model.List[model.Asset]{}, err
		}
		items = append(items, a)
	}
	return model.List[model.Asset]{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset}, rows.Err()
}

// GetAsset returns one asset by id.
func (r *Reader) GetAsset(ctx context.Context, id string) (model.Asset, error) {
	a, err := scanAsset(r.db.QueryRowContext(ctx, `SELECT `+assetColumns+assetFrom+` WHERE a.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return model.Asset{}, ErrNotFound
	}
	return a, err
}

// FindAssetsByName returns assets whose trimmed name equals name.
func (r *Reader) FindAssetsByName(ctx context.Context, name string) ([]model.Asset, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+assetColumns+assetFrom+` WHERE trim(a.name) = ? ORDER BY a.created_at, a.id`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Asset{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
