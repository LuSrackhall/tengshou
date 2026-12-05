package model

import "time"

// 收款方向（S4 / REQ-008 PAY-1）：in=收款，out=退款。
const (
	PaymentDirectionIn  = "in"
	PaymentDirectionOut = "out"
)

// 收款科目：租金 / 押金 / 其他。合同收款状态只统计租金净额，押金单独统计
// （PAY-5）。
const (
	PaymentCategoryRent    = "rent"    // 租金
	PaymentCategoryDeposit = "deposit" // 押金
	PaymentCategoryOther   = "other"   // 其他
)

// 合同收款状态（由服务端按收款记录派生，不落库）：
// unpaid=未收，partial=部分收，paid=已收齐（应收=0 视为无需收款），
// overpaid=多收应退。
const (
	PaymentStateUnpaid   = "unpaid"
	PaymentStatePartial  = "partial"
	PaymentStatePaid     = "paid"
	PaymentStateOverpaid = "overpaid"
)

// Payment is one receipt: a payment received (direction=in) or a refund paid
// back (direction=out) against a contract. Receipt numbers are assigned by the
// server in one continuous book sequence and are never reused; a voided row
// keeps its number and is only marked voided (PAY-2).
type Payment struct {
	ID         string  `json:"id"`
	ContractID string  `json:"contract_id"`
	ReceiptNo  string  `json:"receipt_no"`
	Direction  string  `json:"direction"`
	Category   string  `json:"category"`
	PaidOn     string  `json:"paid_on"`
	Amount     float64 `json:"amount"`
	// Method is one of 现金 / 微信 / 支付宝 / 银行转账 / 其他, or empty
	// (选填).
	Method string `json:"method,omitempty"`
	Note   string `json:"note,omitempty"`
	// RelatedPaymentID links a refund to the original receipt it refunds.
	RelatedPaymentID string    `json:"related_payment_id,omitempty"`
	Voided           bool      `json:"voided"`
	VoidedAt         string    `json:"voided_at,omitempty"`
	VoidNote         string    `json:"void_note,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// PaymentView is a payment joined with the contract and party names needed by
// the receipt print (收款单位/交款人/合同编号).
type PaymentView struct {
	Payment
	ContractNo string `json:"contract_no"`
	PartyAName string `json:"party_a_name,omitempty"`
	PartyBName string `json:"party_b_name,omitempty"`
	// VoidedLabel is 作废 for voided receipts so every receipt copy can show
	// the stamp without re-deriving it.
	VoidedLabel string `json:"voided_label,omitempty"`
}

// PaymentSummary is the derived collection state of one contract (PAY-5/PAY-6).
// Receivable follows the contract: the full amount, or the stored termination
// receivable once terminated. RentReceived / DepositReceived are net amounts
// (payments minus refunds, voided excluded); rents drive Outstanding / Overpaid
// and State, deposits are reported separately.
type PaymentSummary struct {
	Receivable      float64 `json:"receivable"`
	RentReceived    float64 `json:"rent_received"`
	DepositReceived float64 `json:"deposit_received"`
	Outstanding     float64 `json:"outstanding"`
	Overpaid        float64 `json:"overpaid"`
	State           string  `json:"state"`
}

// PaymentFilter selects payments for the collection list. DateFrom / DateTo
// bound paid_on inclusively (YYYY-MM-DD); Query matches receipt number,
// contract number or tenant name.
type PaymentFilter struct {
	ContractID    string
	Category      string
	Direction     string
	DateFrom      string
	DateTo        string
	Query         string
	IncludeVoided bool
	Limit         int
	Offset        int
}

// Normalize clamps pagination to safe bounds.
func (f *PaymentFilter) Normalize() {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 500 {
		f.Limit = 500
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
}
