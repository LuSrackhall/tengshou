package store

import (
	"context"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// listContractAssets returns one contract's ordered asset-link snapshots.
// The result is always non-nil: an empty slice means "no stored links", which
// GetContract may replace with a legacy asset_id fallback.
func (r *Reader) listContractAssets(ctx context.Context, contractID string) ([]model.ContractAsset, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT asset_id, position, rent_scheme, monthly_rent, daily_rent, annual_rent, amount
		 FROM contract_assets WHERE contract_id = ?
		 ORDER BY position, asset_id`, contractID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ContractAsset{}
	for rows.Next() {
		var a model.ContractAsset
		if err := rows.Scan(&a.AssetID, &a.Position, &a.RentScheme,
			&a.MonthlyRent, &a.DailyRent, &a.AnnualRent, &a.Amount); err != nil {
			return nil, err
		}
		if a.RentScheme == "" {
			a.RentScheme = model.RentSchemeNaturalMonth
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// legacyContractAsset synthesizes the association row for a contract written
// before contract_assets existed: the legacy asset_id becomes one snapshot
// with the asset's current rent configuration (scheme/amounts default when the
// archive is gone). Nothing is written here; the next save persists the link.
func (r *Reader) legacyContractAsset(ctx context.Context, assetID string) []model.ContractAsset {
	fallback := model.ContractAsset{AssetID: assetID}
	if a, err := r.GetAsset(ctx, assetID); err == nil {
		fallback.RentScheme = a.RentScheme
		if fallback.RentScheme == "" {
			fallback.RentScheme = model.RentSchemeNaturalMonth
		}
		fallback.MonthlyRent = a.MonthlyRent
		fallback.DailyRent = a.DailyRent
		fallback.AnnualRent = a.AnnualRent
	}
	return []model.ContractAsset{fallback}
}

// ListContractAssetsForContracts batch-loads the asset-link snapshots for many
// contracts at once (dashboards and template rendering need the asset list
// without an N+1 read). Contracts without stored links have no map entry.
func (r *Reader) ListContractAssetsForContracts(ctx context.Context, contractIDs []string) (map[string][]model.ContractAsset, error) {
	out := map[string][]model.ContractAsset{}
	ids := make([]any, 0, len(contractIDs))
	seen := map[string]bool{}
	for _, id := range contractIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := r.db.QueryContext(ctx,
		`SELECT contract_id, asset_id, position, rent_scheme,
		        monthly_rent, daily_rent, annual_rent, amount
		 FROM contract_assets WHERE contract_id IN (`+placeholders+`)
		 ORDER BY contract_id, position, asset_id`, ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var contractID string
		var a model.ContractAsset
		if err := rows.Scan(&contractID, &a.AssetID, &a.Position, &a.RentScheme,
			&a.MonthlyRent, &a.DailyRent, &a.AnnualRent, &a.Amount); err != nil {
			return nil, err
		}
		if a.RentScheme == "" {
			a.RentScheme = model.RentSchemeNaturalMonth
		}
		out[contractID] = append(out[contractID], a)
	}
	return out, rows.Err()
}
