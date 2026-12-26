package model

// 履约/收款看板（S5 / REQ-009 DASH-1～DASH-7）：三个正交维度都在读取时
// 派生、不落库。
//
//   - 租期状态：performing 履行中 / expiring 即将到期 / expired 已到期未续签 /
//     terminated 已终止（终止只来自 status=terminated，归档合同不进看板）；
//   - 收款状态沿用 S4 的 PaymentState*（unpaid/partial/paid/overpaid，应收=0
//     视为已收齐）；
//   - 待办：collect 待收款 / renew 待续签 / renew_and_collect 待续签+待收款 /
//     none 无。
const (
	LeaseStatePerforming = "performing" // 履行中
	LeaseStateExpiring   = "expiring"   // 即将到期
	LeaseStateExpired    = "expired"    // 已到期未续签
	LeaseStateTerminated = "terminated" // 已终止

	PerformanceActionCollect         = "collect"           // 待收款
	PerformanceActionRenew           = "renew"             // 待续签
	PerformanceActionRenewAndCollect = "renew_and_collect" // 待续签+待收款
	PerformanceActionNone            = "none"              // 无
)

// 看板阈值（DASH-4）：默认「即将到期」30 天，用户可在 1～3650 天之间自设；
// 阈值只影响看板的租期状态与颜色，不改变台账的倒计时数值。
const (
	DefaultDashboardThresholdDays = 30
	MaxDashboardThresholdDays     = 3650
)

// PerformanceFilter selects dashboard rows. 状态切片为空表示该维度不过滤；
// ThresholdDays 只影响「即将到期」边界与颜色。
type PerformanceFilter struct {
	Year          int
	Query         string
	LeaseStates   []string
	PaymentStates []string
	Actions       []string
	ThresholdDays int
	Limit         int
	Offset        int
}

// Normalize clamps pagination to safe bounds (与其余列表接口一致).
func (f *PerformanceFilter) Normalize() {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 500 {
		f.Limit = 500
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	if f.ThresholdDays <= 0 {
		f.ThresholdDays = DefaultDashboardThresholdDays
	}
	if f.ThresholdDays > MaxDashboardThresholdDays {
		f.ThresholdDays = MaxDashboardThresholdDays
	}
}

// ContractPerformance is one dashboard row: the contract (whose
// days_remaining stays the always-visible COUNT-1 countdown) plus the derived
// three-axis states and the S4 collection summary.
type ContractPerformance struct {
	Contract     Contract `json:"contract"`
	TenantName   string   `json:"tenant_name,omitempty"`
	AssetNames   []string `json:"asset_names"`
	LeaseState   string   `json:"lease_state"`
	PaymentState string   `json:"payment_state"`
	ActionState  string   `json:"action_state"`
	// PaymentSummary carries receivable / due_receivable / rent_received /
	// deposit_received / outstanding / prepaid / overpaid for the table
	// columns and matches the contract detail口径 exactly.
	PaymentSummary PaymentSummary `json:"payment_summary"`
}

// PerformanceAmounts aggregates money over the dashboard candidate set
// (year/query scope, before axis filters). DueReceivable only counts the part
// already due today; Prepaid is net rent ahead of due but within the contract.
// RentedMonthlyRent is a property of the asset archive like the S3 asset view:
// all rented assets folded to a monthly equivalent (A 月租 / B 日租×当月天数 /
// C 年租÷12).
type PerformanceAmounts struct {
	Receivable    float64 `json:"receivable"`
	DueReceivable float64 `json:"due_receivable"`
	Received      float64 `json:"received"`
	// MonthReceived 本月实收：本地业务日当前自然月内 paid_on 的未作废租金类
	// 收据的 direction=in 净额（收款 − 退款），押金与其他科目不计入。
	MonthReceived     float64 `json:"month_received"`
	Outstanding       float64 `json:"outstanding"`
	Prepaid           float64 `json:"prepaid"`
	DepositReceived   float64 `json:"deposit_received"`
	RentedMonthlyRent float64 `json:"rented_monthly_rent"`
}

// PerformanceSummary counts every axis on the year/query scope before axis
// filters; selecting one dimension never moves another dimension's cards.
// All four keys of each map are always present (zero included).
type PerformanceSummary struct {
	LeaseCounts   map[string]int     `json:"lease_counts"`
	PaymentCounts map[string]int     `json:"payment_counts"`
	ActionCounts  map[string]int     `json:"action_counts"`
	Amounts       PerformanceAmounts `json:"amounts"`
}

// PerformanceList is the dashboard response envelope.
type PerformanceList struct {
	Items   []ContractPerformance `json:"items"`
	Total   int                   `json:"total"`
	Limit   int                   `json:"limit"`
	Offset  int                   `json:"offset"`
	Summary PerformanceSummary    `json:"summary"`
}
