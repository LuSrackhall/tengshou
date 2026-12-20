package model

import (
	"math"
	"time"
)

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

// PaymentList is the collection-list envelope. AmountTotal sums the full
// filtered set (not the current page) in yuan; the generic List[T] stays
// untouched for every other endpoint.
type PaymentList struct {
	Items  []PaymentView `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
	// 筛选结果金额合计（全量筛选结果，不是当前页）
	AmountTotal float64 `json:"amount_total"`
}

// PaymentSummary is the derived collection state of one contract (PAY-5/PAY-6).
// Receivable follows the contract: the full amount, or the stored termination
// receivable once terminated. DueReceivable is the part already due by today
// (natural-month periods at period start for assets-priced contracts; equal to
// Receivable for manual and legacy contracts). RentReceived / DepositReceived
// are net amounts (payments minus refunds, voided excluded); rents drive
// Outstanding / Prepaid / Overpaid and State, deposits are reported separately.
type PaymentSummary struct {
	Receivable      float64 `json:"receivable"`
	DueReceivable   float64 `json:"due_receivable"`
	RentReceived    float64 `json:"rent_received"`
	DepositReceived float64 `json:"deposit_received"`
	Outstanding     float64 `json:"outstanding"`
	Prepaid         float64 `json:"prepaid"`
	Overpaid        float64 `json:"overpaid"`
	State           string  `json:"state"`
}

// NewPaymentSummary derives the collection summary from integer cents. Due is
// capped at the receivable; outstanding only covers the due part, prepaid is
// net rent ahead of due but within the contract, and overpaid is anything
// beyond the contract (prepaid stays zero there).
func NewPaymentSummary(receivableCents, dueCents, rentCents, depositCents int64) PaymentSummary {
	if receivableCents < 0 {
		receivableCents = 0
	}
	if dueCents < 0 {
		dueCents = 0
	}
	if dueCents > receivableCents {
		dueCents = receivableCents
	}
	var outstanding, prepaid, overpaid int64
	if dueCents > rentCents {
		outstanding = dueCents - rentCents
	}
	if rentCents > dueCents && rentCents <= receivableCents {
		prepaid = rentCents - dueCents
	}
	if rentCents > receivableCents {
		overpaid = rentCents - receivableCents
	}
	state := PaymentStatePaid
	switch {
	case rentCents > receivableCents:
		state = PaymentStateOverpaid
	case rentCents == 0 && dueCents > 0:
		state = PaymentStateUnpaid
	case rentCents < dueCents:
		state = PaymentStatePartial
	}
	return PaymentSummary{
		Receivable:      centsToYuan(receivableCents),
		DueReceivable:   centsToYuan(dueCents),
		RentReceived:    centsToYuan(rentCents),
		DepositReceived: centsToYuan(depositCents),
		Outstanding:     centsToYuan(outstanding),
		Prepaid:         centsToYuan(prepaid),
		Overpaid:        centsToYuan(overpaid),
		State:           state,
	}
}

// ContractReceivableCents is the contract receivable in cents: the stored
// termination receivable once settled (falling back to the full amount for
// rows terminated before settlement existed), the full amount otherwise. The
// pointer decides, not the status: archiving keeps the stored settlement, so
// an archived row must not regress to the full contract amount.
func ContractReceivableCents(c Contract) int64 {
	amount := c.Amount
	if c.TerminationReceivable != nil {
		amount = *c.TerminationReceivable
	}
	return int64(math.Round(amount * 100))
}

func centsToYuan(c int64) float64 { return float64(c) / 100 }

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
