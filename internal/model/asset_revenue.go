package model

// AssetRevenueRow is one asset's contract-signed receivable aggregate row
// (WI-01). TotalContractedCents is the only amount source (contract_assets
// snapshot, integer cents); TotalContractedText is its fixed two-decimal yuan
// rendering. HasSnapshot distinguishes a real snapshot from a legacy fallback:
// NoSnapshotOnly means the asset has no stored snapshot in the filtered scope
// and its amount stays zero; SnapshotCount counts the stored snapshots.
type AssetRevenueRow struct {
	AssetID              string `json:"asset_id"`
	AssetName            string `json:"asset_name"`
	TotalContractedCents int64  `json:"total_contracted_cents"`
	TotalContractedText  string `json:"total_contracted_text"`
	ActiveContractCount  int    `json:"active_contract_count"`
	HasSnapshot          bool   `json:"has_snapshot"`
	NoSnapshotOnly       bool   `json:"no_snapshot_only"`
	SnapshotCount        int    `json:"snapshot_count"`
	LegacySnapshotCount  int    `json:"legacy_snapshot_count,omitempty"`
	LatestLeaseStart     string `json:"latest_lease_start,omitempty"`
	LatestLeaseEnd       string `json:"latest_lease_end,omitempty"`
	LatestContractNo     string `json:"latest_contract_no,omitempty"`
	LatestContractID     string `json:"latest_contract_id,omitempty"`
	DaysRemaining        *int   `json:"days_remaining,omitempty"`
	LeaseStatus          string `json:"lease_status,omitempty"`
	ExpiryState          string `json:"expiry_state,omitempty"`
	Enabled              bool   `json:"enabled"`
	CurrentLeaseEnd      string `json:"current_lease_end,omitempty"`
	CurrentContractNo    string `json:"current_contract_no,omitempty"`
}
