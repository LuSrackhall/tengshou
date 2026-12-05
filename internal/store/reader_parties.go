package store

import (
	"context"
	"strings"
)

// PartyNamesByIDs batch-loads party display names for list views (履约看板
// 租户列, S5) without an N+1 read。Unknown ids simply have no map entry, so
// callers fall back to their own placeholder.
func (r *Reader) PartyNamesByIDs(ctx context.Context, partyIDs []string) (map[string]string, error) {
	out := map[string]string{}
	ids := make([]any, 0, len(partyIDs))
	seen := map[string]bool{}
	for _, id := range partyIDs {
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
		`SELECT id, name FROM parties WHERE id IN (`+placeholders+`)`, ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}
