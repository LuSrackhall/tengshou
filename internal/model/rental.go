package model

// Pricing modes for a contract (S2 / REQ-002/REQ-003). A manual contract keeps
// the amount the user typed (every contract migrated from earlier versions is
// manual); an assets contract is priced by the billing engine from the
// per-asset snapshots stored on the contract.
const (
	PricingModeManual = "manual" // 手工金额（存量合同一律如此，金额不重算）
	PricingModeAssets = "assets" // 按资产自动计价
)

// ContractAsset is one contract→asset link with its signed rent snapshot
// (S2 / REQ-002 CONTRACT-4). The snapshot fields mirror the asset archive at
// signing time; later asset price edits never touch an existing contract.
// Amount is the asset's full receivable over the contract lease term, and
// Asset is filled at read time for detail views (lists may leave it nil).
// AssetName / Months / PartialDays / Formula are read-only display fields
// filled for the app contract list (omitempty, never persisted); detail views
// keep their original Asset field.
type ContractAsset struct {
	AssetID     string  `json:"asset_id"`
	Position    int     `json:"position"`
	RentScheme  string  `json:"rent_scheme"`
	MonthlyRent float64 `json:"monthly_rent,omitempty"`
	DailyRent   float64 `json:"daily_rent,omitempty"`
	AnnualRent  float64 `json:"annual_rent,omitempty"`
	Amount      float64 `json:"amount,omitempty"` // 快照全额应收
	Asset       *Asset  `json:"asset,omitempty"`  // 读取时填充（列表可为空）
	AssetName   string  `json:"asset_name,omitempty"`
	Months      int     `json:"months,omitempty"`
	PartialDays int     `json:"partial_days,omitempty"`
	Formula     string  `json:"formula,omitempty"`
}
