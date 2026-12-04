package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// assetColumns derives lease_status from contracts: an asset is rented while
// it has at least one active (生效中且未终止) contract. Expiry alone never
// releases an asset (te-l0hh0 D4); only an explicit termination/archival of the
// contract does, which is why status is checked rather than the dates.
//
// Only the name is a kernel column. Address / room number / area / note are
// ordinary asset fields stored in data_json, so the search clause reads those
// two searchable keys back out of the JSON object. The rent columns (S1) are
// kernel columns: one scheme plus the three scheme amounts.
const assetColumns = `id, asset_type, name, data_json, enabled,
	rent_scheme, monthly_rent, daily_rent, annual_rent, created_at, updated_at,
	(SELECT COUNT(*) FROM contracts c WHERE c.asset_id = assets.id AND c.status = 'active')`

func scanAsset(sc scanner) (model.Asset, error) {
	var a model.Asset
	var dataJSON string
	var enabled int
	var activeContracts int
	var created, updated string
	if err := sc.Scan(&a.ID, &a.AssetType, &a.Name, &dataJSON, &enabled,
		&a.RentScheme, &a.MonthlyRent, &a.DailyRent, &a.AnnualRent,
		&created, &updated, &activeContracts); err != nil {
		return a, err
	}
	a.Data = parseJSONMap(dataJSON)
	a.Enabled = enabled != 0
	// 迁移 0021 之前写入的行理论上不存在；空方案按标准月租兜底，读取路径
	// 永远返回一个合法方案。
	if a.RentScheme == "" {
		a.RentScheme = model.RentSchemeNaturalMonth
	}
	a.LeaseStatus = model.LeaseStatusVacant
	if activeContracts > 0 {
		a.LeaseStatus = model.LeaseStatusRented
	}
	a.CreatedAt, a.UpdatedAt = parseTime(created), parseTime(updated)
	return a, nil
}

// ListAssets returns assets matching f. Query matches the name and the default
// address / room number field values; Status limits to enabled or disabled
// records.
func (r *Reader) ListAssets(ctx context.Context, f model.ListFilter) (model.List[model.Asset], error) {
	f.Normalize()
	where := []string{"1=1"}
	args := []any{}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, `(name LIKE ? OR json_extract(data_json, '$.address') LIKE ?`+
			` OR json_extract(data_json, '$.room_no') LIKE ?)`)
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	switch f.Status {
	case "enabled":
		where = append(where, "enabled = 1")
	case "disabled":
		where = append(where, "enabled = 0")
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets WHERE `+clause, args...).Scan(&total); err != nil {
		return model.List[model.Asset]{}, err
	}
	query := `SELECT ` + assetColumns + ` FROM assets WHERE ` + clause +
		` ORDER BY name, id LIMIT ? OFFSET ?`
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
	a, err := scanAsset(r.db.QueryRowContext(ctx, `SELECT `+assetColumns+` FROM assets WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return model.Asset{}, ErrNotFound
	}
	return a, err
}

// FindAssetsByName returns assets whose trimmed name equals name.
func (r *Reader) FindAssetsByName(ctx context.Context, name string) ([]model.Asset, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+assetColumns+` FROM assets WHERE trim(name) = ? ORDER BY created_at, id`, name)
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
