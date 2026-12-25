package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

const (
	defaultAssetRevenueRankingLimit = 50
	maxAssetRevenueRankingLimit     = 500
)

// AssetRevenueInput carries the filters for the read-only asset revenue view.
// Year is a raw string so an invalid value is rejected here instead of being
// silently collapsed to zero by query parsing; an empty string means all years.
type AssetRevenueInput struct {
	AssetID      string
	Query        string
	Year         string
	LeaseStart   string
	LeaseEnd     string
	Status       string
	LeaseStatus  string
	Limit        int
	Offset       int
	RankingLimit int
}

// AssetRevenueValidationError reports an invalid filter value with a stable
// machine code and a user-facing Chinese message (HTTP 400).
type AssetRevenueValidationError struct {
	Code    string
	Message string
}

func (e *AssetRevenueValidationError) Error() string { return e.Message }

// AssetRevenueSummary is computed from the full filtered set (not the page).
// Ranking is the top slice of the same sorted set used for items.
type AssetRevenueSummary struct {
	TotalContractedCents int64                   `json:"total_contracted_cents"`
	TotalContractedText  string                  `json:"total_contracted_text"`
	AssetCount           int                     `json:"asset_count"`
	HasSnapshotCount     int                     `json:"has_snapshot_count"`
	NoSnapshotCount      int                     `json:"no_snapshot_count"`
	Ranking              []model.AssetRevenueRow `json:"ranking"`
}

// AssetRevenueResult is the full response envelope for the asset revenue view.
type AssetRevenueResult struct {
	Items   []model.AssetRevenueRow `json:"items"`
	Total   int                     `json:"total"`
	Limit   int                     `json:"limit"`
	Offset  int                     `json:"offset"`
	Summary AssetRevenueSummary     `json:"summary"`
	Filter  AssetRevenueFilterEcho  `json:"filter"`
}

// AssetRevenueFilterEcho echoes the effective filters after validation.
type AssetRevenueFilterEcho struct {
	AssetID     string `json:"asset_id,omitempty"`
	Q           string `json:"q,omitempty"`
	Year        int    `json:"year,omitempty"`
	LeaseStart  string `json:"lease_start,omitempty"`
	LeaseEnd    string `json:"lease_end,omitempty"`
	Status      string `json:"status,omitempty"`
	LeaseStatus string `json:"lease_status,omitempty"`
}

var assetRevenueYearDigits = regexp.MustCompile(`^[0-9]+$`)

// ListAssetRevenue validates and normalizes the filter, aggregates the
// read-only asset revenue rows, sorts them, and builds the summary, ranking
// and page envelopes from the same filtered row set.
func (s *Service) ListAssetRevenue(ctx context.Context, in AssetRevenueInput) (AssetRevenueResult, error) {
	year := 0
	if raw := strings.TrimSpace(in.Year); raw != "" {
		if !assetRevenueYearDigits.MatchString(raw) {
			return AssetRevenueResult{}, &AssetRevenueValidationError{
				Code: "invalid_year", Message: "年度必须是 1～9999 的整数",
			}
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 9999 {
			return AssetRevenueResult{}, &AssetRevenueValidationError{
				Code: "invalid_year", Message: "年度必须是 1～9999 的整数",
			}
		}
		year = n
	}

	leaseStart := strings.TrimSpace(in.LeaseStart)
	if leaseStart != "" && !validAssetRevenueDate(leaseStart) {
		return AssetRevenueResult{}, &AssetRevenueValidationError{
			Code: "invalid_lease_start", Message: "lease_start 必须是 YYYY-MM-DD 格式的有效日期",
		}
	}
	leaseEnd := strings.TrimSpace(in.LeaseEnd)
	if leaseEnd != "" && !validAssetRevenueDate(leaseEnd) {
		return AssetRevenueResult{}, &AssetRevenueValidationError{
			Code: "invalid_lease_end", Message: "lease_end 必须是 YYYY-MM-DD 格式的有效日期",
		}
	}
	if leaseStart != "" && leaseEnd != "" && leaseStart > leaseEnd {
		return AssetRevenueResult{}, &AssetRevenueValidationError{
			Code: "invalid_lease_range", Message: "租期起始日期不能晚于结束日期",
		}
	}

	switch in.Status {
	case "", "enabled", "disabled":
	default:
		return AssetRevenueResult{}, &AssetRevenueValidationError{
			Code: "invalid_status", Message: "status 只能是 enabled 或 disabled",
		}
	}
	switch in.LeaseStatus {
	case "", model.LeaseStatusRented, model.LeaseStatusVacant:
	default:
		return AssetRevenueResult{}, &AssetRevenueValidationError{
			Code: "invalid_lease_status", Message: "lease_status 只能是 rented 或 vacant",
		}
	}

	assetID := strings.TrimSpace(in.AssetID)
	query := strings.TrimSpace(in.Query)

	rows, err := s.rd.ListAssetRevenueRows(ctx, store.AssetRevenueFilter{
		AssetID:     assetID,
		Query:       query,
		Year:        year,
		LeaseStart:  leaseStart,
		LeaseEnd:    leaseEnd,
		Status:      in.Status,
		LeaseStatus: in.LeaseStatus,
	})
	if err != nil {
		return AssetRevenueResult{}, fmt.Errorf("查询资产收益: %w", err)
	}

	ordered := append([]model.AssetRevenueRow{}, rows...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.HasSnapshot != b.HasSnapshot {
			return a.HasSnapshot
		}
		if a.TotalContractedCents != b.TotalContractedCents {
			return a.TotalContractedCents > b.TotalContractedCents
		}
		if a.AssetName != b.AssetName {
			return a.AssetName < b.AssetName
		}
		return a.AssetID < b.AssetID
	})

	summary := AssetRevenueSummary{AssetCount: len(ordered)}
	for _, row := range ordered {
		summary.TotalContractedCents += row.TotalContractedCents
		if row.HasSnapshot {
			summary.HasSnapshotCount++
		} else {
			summary.NoSnapshotCount++
		}
	}
	summary.TotalContractedText = assetRevenueCentsText(summary.TotalContractedCents)

	rankingLimit := in.RankingLimit
	if rankingLimit <= 0 {
		rankingLimit = defaultAssetRevenueRankingLimit
	}
	if rankingLimit > maxAssetRevenueRankingLimit {
		rankingLimit = maxAssetRevenueRankingLimit
	}
	if rankingLimit > len(ordered) {
		rankingLimit = len(ordered)
	}
	summary.Ranking = append([]model.AssetRevenueRow{}, ordered[:rankingLimit]...)

	page := model.ListFilter{Limit: in.Limit, Offset: in.Offset}
	page.Normalize()
	start := page.Offset
	if start > len(ordered) {
		start = len(ordered)
	}
	end := start + page.Limit
	if end > len(ordered) {
		end = len(ordered)
	}
	items := append([]model.AssetRevenueRow{}, ordered[start:end]...)

	return AssetRevenueResult{
		Items:   items,
		Total:   len(ordered),
		Limit:   page.Limit,
		Offset:  page.Offset,
		Summary: summary,
		Filter: AssetRevenueFilterEcho{
			AssetID:     assetID,
			Q:           query,
			Year:        year,
			LeaseStart:  leaseStart,
			LeaseEnd:    leaseEnd,
			Status:      in.Status,
			LeaseStatus: in.LeaseStatus,
		},
	}, nil
}

func validAssetRevenueDate(v string) bool {
	if len(v) != 10 {
		return false
	}
	parsed, err := time.Parse("2006-01-02", v)
	if err != nil {
		return false
	}
	return parsed.Format("2006-01-02") == v
}

func assetRevenueCentsText(cents int64) string {
	if cents < 0 {
		return "-" + assetRevenueCentsText(-cents)
	}
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}
