package store

import (
	"context"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// ContractAssetNamesForContracts batch-loads the display names of every asset
// linked to the given contracts (S5 dashboard asset column) in contract
// position order. Contracts written before contract_assets existed fall back
// to the legacy asset_id mirror; when the archive row is gone the id itself is
// shown instead of dropping the link. Contracts without any asset have no map
// entry.
func (r *Reader) ContractAssetNamesForContracts(ctx context.Context, contractIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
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
		`SELECT ca.contract_id, COALESCE(a.name, ca.asset_id)
		 FROM contract_assets ca
		 LEFT JOIN assets a ON a.id = ca.asset_id
		 WHERE ca.contract_id IN (`+placeholders+`)
		 ORDER BY ca.contract_id, ca.position, ca.asset_id`, ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var contractID, name string
		if err := rows.Scan(&contractID, &name); err != nil {
			return nil, err
		}
		out[contractID] = append(out[contractID], name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Legacy fallback: rows whose only asset link is the asset_id mirror.
	legacy, err := r.db.QueryContext(ctx,
		`SELECT c.id, COALESCE(a.name, c.asset_id)
		 FROM contracts c
		 LEFT JOIN assets a ON a.id = c.asset_id
		 WHERE c.id IN (`+placeholders+`) AND c.asset_id <> ''
		   AND NOT EXISTS (SELECT 1 FROM contract_assets ca WHERE ca.contract_id = c.id)
		 ORDER BY c.id`, ids...)
	if err != nil {
		return nil, err
	}
	defer legacy.Close()
	for legacy.Next() {
		var contractID, name string
		if err := legacy.Scan(&contractID, &name); err != nil {
			return nil, err
		}
		out[contractID] = append(out[contractID], name)
	}
	return out, legacy.Err()
}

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

// ListContractAssetsWithNames batch-loads the ordered asset-link snapshots
// together with each asset's display name for the app contract list (issue
// #158). Two batch IN queries run regardless of page size: stored links, then
// a legacy fallback for contracts written before contract_assets existed
// (synthesized Position 0 with the archive's current rent, Amount 0). Contracts
// without any asset link have no map entry.
func (r *Reader) ListContractAssetsWithNames(ctx context.Context, contractIDs []string) (map[string][]model.ContractAsset, error) {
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
		`SELECT ca.contract_id, ca.asset_id, ca.position, ca.rent_scheme,
		        ca.monthly_rent, ca.daily_rent, ca.annual_rent, ca.amount,
		        COALESCE(a.name, ca.asset_id)
		 FROM contract_assets ca
		 LEFT JOIN assets a ON a.id = ca.asset_id
		 WHERE ca.contract_id IN (`+placeholders+`)
		 ORDER BY ca.contract_id, ca.position, ca.asset_id`, ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var contractID string
		var a model.ContractAsset
		if err := rows.Scan(&contractID, &a.AssetID, &a.Position, &a.RentScheme,
			&a.MonthlyRent, &a.DailyRent, &a.AnnualRent, &a.Amount, &a.AssetName); err != nil {
			return nil, err
		}
		if a.RentScheme == "" {
			a.RentScheme = model.RentSchemeNaturalMonth
		}
		out[contractID] = append(out[contractID], a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	legacy, err := r.db.QueryContext(ctx,
		`SELECT c.id, c.asset_id, COALESCE(a.rent_scheme, 'natural_month'),
		        COALESCE(a.monthly_rent, 0), COALESCE(a.daily_rent, 0),
		        COALESCE(a.annual_rent, 0), COALESCE(a.name, c.asset_id)
		 FROM contracts c
		 LEFT JOIN assets a ON a.id = c.asset_id
		 WHERE c.id IN (`+placeholders+`) AND c.asset_id <> ''
		   AND NOT EXISTS (SELECT 1 FROM contract_assets ca WHERE ca.contract_id = c.id)
		 ORDER BY c.id`, ids...)
	if err != nil {
		return nil, err
	}
	defer legacy.Close()
	for legacy.Next() {
		var contractID string
		var a model.ContractAsset
		if err := legacy.Scan(&contractID, &a.AssetID, &a.RentScheme,
			&a.MonthlyRent, &a.DailyRent, &a.AnnualRent, &a.AssetName); err != nil {
			return nil, err
		}
		if a.RentScheme == "" {
			a.RentScheme = model.RentSchemeNaturalMonth
		}
		out[contractID] = append(out[contractID], a)
	}
	return out, legacy.Err()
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
