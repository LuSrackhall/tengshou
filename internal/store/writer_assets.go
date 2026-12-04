package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// PutAsset inserts or updates a property archive row. Data is stored as a JSON
// object (empty object when nil) and carries every asset field value, the
// default address / room number / area / note included.
func (s *Store) PutAsset(ctx context.Context, a *model.Asset) error {
	if a == nil {
		return fmt.Errorf("asset is nil")
	}
	if a.ID == "" {
		id, err := model.NewID("ast")
		if err != nil {
			return err
		}
		a.ID = id
	}
	if a.AssetType == "" {
		a.AssetType = model.AssetTypeHouse
	}
	if a.RentScheme == "" {
		a.RentScheme = model.RentSchemeNaturalMonth
	}
	now := model.Now()
	if a.CreatedAt.IsZero() {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	data, err := json.Marshal(nonNil(a.Data))
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO assets (id, asset_type, name, data_json, enabled,
			rent_scheme, monthly_rent, daily_rent, annual_rent, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			asset_type = excluded.asset_type, name = excluded.name,
			data_json = excluded.data_json,
			enabled = excluded.enabled,
			rent_scheme = excluded.rent_scheme,
			monthly_rent = excluded.monthly_rent,
			daily_rent = excluded.daily_rent,
			annual_rent = excluded.annual_rent,
			updated_at = excluded.updated_at`,
		a.ID, a.AssetType, a.Name, string(data),
		boolInt(a.Enabled), a.RentScheme, a.MonthlyRent, a.DailyRent, a.AnnualRent,
		formatTime(a.CreatedAt), formatTime(a.UpdatedAt))
	if err != nil {
		return fmt.Errorf("put asset: %w", err)
	}
	return nil
}

// DeleteAsset removes an asset row.
func (s *Store) DeleteAsset(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM assets WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete asset: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
