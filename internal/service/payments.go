package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// PaymentInput is the payload for recording one payment or refund (S4 /
// REQ-008). The receipt number is always assigned by the server; payments are
// immutable afterwards (void and re-record instead).
type PaymentInput struct {
	ContractID       string  `json:"contract_id"`
	Direction        string  `json:"direction"`
	Category         string  `json:"category"`
	PaidOn           string  `json:"paid_on"`
	Amount           float64 `json:"amount"`
	Method           string  `json:"method"`
	Note             string  `json:"note"`
	RelatedPaymentID string  `json:"related_payment_id"`
}

// PaymentMethods are the fixed optional payment-method options
// (requirements 7.9). Empty is allowed; anything else is rejected.
var PaymentMethods = []string{"现金", "微信", "支付宝", "银行转账", "其他"}

// Receipt numbering (PAY-2 / requirements 7.7): receipts are numbered
// SJ-<book>-<seq> in one continuous book sequence. The book never resets on
// the new year; a full book (999999 receipts) rolls to the next book and the
// book digits grow without limit (2→3→4→…). Numbers are never reused, voided
// or not.
const (
	receiptNoPrefix     = "SJ-"
	receiptSeqMax       = 999999
	receiptBookKey      = "receipt_current_book"
	receiptSeqKeyPrefix = "receipt_no_seq:"
	receiptAllocRetries = 5
)

// SavePayment records one payment or refund, allocating the next continuous
// receipt number under the service write lock. Refunds must reference a
// non-voided original receipt of the same contract and category, and may not
// exceed its remaining refundable amount (PAY-4).
func (s *Service) SavePayment(ctx context.Context, in PaymentInput) (model.Payment, error) {
	unlock := s.writeLock()
	defer unlock()

	validation := &ValidationErrors{}
	contractID := strings.TrimSpace(in.ContractID)
	contractNo := ""
	if contractID == "" {
		validation.add("contract_id", "合同", "请选择收款所属合同")
	} else if contract, err := s.rd.GetContract(ctx, contractID); err != nil {
		if isNotFound(err) {
			validation.add("contract_id", "合同", "合同不存在")
		} else {
			return model.Payment{}, err
		}
	} else {
		contractNo = contract.ContractNo
	}

	direction := strings.TrimSpace(in.Direction)
	if direction == "" {
		direction = model.PaymentDirectionIn
	}
	switch direction {
	case model.PaymentDirectionIn, model.PaymentDirectionOut:
	default:
		validation.add("direction", "方向", "请选择 收款 / 退款")
	}

	category := strings.TrimSpace(in.Category)
	if category == "" {
		category = model.PaymentCategoryRent
	}
	categoryOK := true
	switch category {
	case model.PaymentCategoryRent, model.PaymentCategoryDeposit, model.PaymentCategoryOther:
	default:
		categoryOK = false
		validation.add("category", "科目", "科目请选择 租金 / 押金 / 其他")
	}

	paidOn, ok := normalizeDate(in.PaidOn)
	if !ok || paidOn == "" {
		validation.add("paid_on", "收款日期", "日期不能为空，格式应为 YYYY-MM-DD")
	}

	amountCents := int64(0)
	switch {
	case math.IsNaN(in.Amount) || math.IsInf(in.Amount, 0) || in.Amount <= 0:
		validation.add("amount", "金额", "金额必须大于 0")
	case in.Amount > 1_000_000_000:
		validation.add("amount", "金额", "金额过大")
	default:
		amountCents = int64(math.Round(in.Amount * 100))
		if amountCents <= 0 {
			validation.add("amount", "金额", "金额必须大于 0")
		}
	}

	method := strings.TrimSpace(in.Method)
	if method != "" && !validPaymentMethod(method) {
		validation.add("method", "收款方式", "收款方式请选择 现金 / 微信 / 支付宝 / 银行转账 / 其他")
	}
	note := truncateRunes(strings.TrimSpace(in.Note), 500)

	relatedID := strings.TrimSpace(in.RelatedPaymentID)
	var related model.PaymentView
	if direction == model.PaymentDirectionOut {
		if relatedID == "" {
			validation.add("related_payment_id", "原收据", "退款必须关联一笔原收款收据")
		} else if original, err := s.rd.GetPayment(ctx, relatedID); err != nil {
			if isNotFound(err) {
				validation.add("related_payment_id", "原收据", "原收款收据不存在")
			} else {
				return model.Payment{}, err
			}
		} else {
			related = original
			switch {
			case original.Direction != model.PaymentDirectionIn:
				validation.add("related_payment_id", "原收据", "只能关联收款方向的收据")
			case original.Voided:
				validation.add("related_payment_id", "原收据", "原收据已作废，不能退款")
			case contractID != "" && original.ContractID != contractID:
				validation.add("related_payment_id", "原收据", "退款必须关联同一合同的收据")
			case categoryOK && original.Category != category:
				validation.add("related_payment_id", "原收据", "退款科目必须与原收据一致")
			}
		}
	} else if relatedID != "" {
		validation.add("related_payment_id", "原收据", "只有退款可以关联原收据")
	}
	if err := validation.errOrNil(); err != nil {
		return model.Payment{}, err
	}

	if direction == model.PaymentDirectionOut {
		refunded, err := s.rd.SumRefundedCents(ctx, related.ID)
		if err != nil {
			return model.Payment{}, fmt.Errorf("统计原收据已退金额: %w", err)
		}
		originalCents := int64(math.Round(related.Amount * 100))
		if refunded+amountCents > originalCents {
			return model.Payment{}, business("invalid_refund",
				"退款金额超过原收据 %s 的可退余额（原收据 %s 元，已退 %s 元）",
				related.ReceiptNo, formatMoneyValue(related.Amount), formatMoneyValue(CentsToMoney(refunded)))
		}
	}

	var payment model.Payment
	for attempt := 0; attempt < receiptAllocRetries; attempt++ {
		receiptNo, book, seq, previousBook, err := s.allocateReceiptNo(ctx)
		if err != nil {
			return model.Payment{}, err
		}
		payment = model.Payment{
			ContractID:       contractID,
			ReceiptNo:        receiptNo,
			Direction:        direction,
			Category:         category,
			PaidOn:           paidOn,
			Amount:           CentsToMoney(amountCents),
			Method:           method,
			Note:             note,
			RelatedPaymentID: relatedID,
		}
		err = s.st.InsertPayment(ctx, &payment)
		if errors.Is(err, store.ErrDuplicateReceiptNo) {
			continue
		}
		if err != nil {
			return model.Payment{}, err
		}
		s.finishReceiptAllocation(ctx, &payment, book, seq, previousBook)
		summary := fmt.Sprintf("记录收款 %s：合同 %s，%s %s 元",
			payment.ReceiptNo, contractNo, PaymentCategoryLabel(category), formatMoneyValue(payment.Amount))
		if direction == model.PaymentDirectionOut {
			summary = fmt.Sprintf("记录退款 %s：合同 %s，%s %s 元（原收据 %s）",
				payment.ReceiptNo, contractNo, PaymentCategoryLabel(category),
				formatMoneyValue(payment.Amount), related.ReceiptNo)
		}
		if method != "" {
			summary += "（方式：" + method + "）"
		}
		s.logChange(ctx, model.ChangeEntityPayment, payment.ID, model.ChangeActionCreate,
			summary, paymentChanges(&payment))
		return payment, nil
	}
	return model.Payment{}, fmt.Errorf("分配收据号失败：连续 %d 次与已有号码冲突", receiptAllocRetries)
}

// VoidPayment voids one receipt. The number is retained (never reused) and
// the row is only marked voided. A receipt that still has non-voided refunds
// cannot be voided until they are voided first (PAY-4).
func (s *Service) VoidPayment(ctx context.Context, id, note string) (model.PaymentView, error) {
	unlock := s.writeLock()
	defer unlock()

	payment, err := s.rd.GetPayment(ctx, strings.TrimSpace(id))
	if err != nil {
		if isNotFound(err) {
			return model.PaymentView{}, business("not_found", "收据不存在")
		}
		return model.PaymentView{}, err
	}
	if payment.Voided {
		return model.PaymentView{}, business("conflict", "收据 %s 已作废，无需重复操作", payment.ReceiptNo)
	}
	refunds, err := s.rd.CountActiveRefunds(ctx, payment.ID)
	if err != nil {
		return model.PaymentView{}, fmt.Errorf("统计原收据的退款记录: %w", err)
	}
	if refunds > 0 {
		return model.PaymentView{}, business("conflict",
			"收据 %s 还有 %d 笔未作废退款，请先作废退款再作废原收据", payment.ReceiptNo, refunds)
	}
	voidNote := truncateRunes(strings.TrimSpace(note), 500)
	voidedAt := s.now().UTC().Format(time.RFC3339)
	if err := s.st.VoidPayment(ctx, payment.ID, voidedAt, voidNote); err != nil {
		if isNotFound(err) {
			return model.PaymentView{}, business("not_found", "收据不存在")
		}
		return model.PaymentView{}, err
	}
	updated, err := s.rd.GetPayment(ctx, payment.ID)
	if err != nil {
		return model.PaymentView{}, err
	}
	summary := fmt.Sprintf("作废收据 %s（合同 %s，%s %s 元）", payment.ReceiptNo,
		payment.ContractNo, PaymentCategoryLabel(payment.Category), formatMoneyValue(payment.Amount))
	if payment.Direction == model.PaymentDirectionOut {
		summary = fmt.Sprintf("作废退款收据 %s（合同 %s，%s %s 元）", payment.ReceiptNo,
			payment.ContractNo, PaymentCategoryLabel(payment.Category), formatMoneyValue(payment.Amount))
	}
	if voidNote != "" {
		summary += "；备注：" + voidNote
	}
	s.logChange(ctx, model.ChangeEntityPayment, payment.ID, model.ChangeActionUpdate,
		summary, []model.FieldChange{{Field: "voided", Label: "作废", Old: "否", New: "是"}})
	return updated, nil
}

// ListPayments is the read surface of the collection tab.
func (s *Service) ListPayments(ctx context.Context, f model.PaymentFilter) (model.List[model.PaymentView], error) {
	return s.rd.ListPayments(ctx, f)
}

// GetPayment returns one receipt with contract and party names for printing.
func (s *Service) GetPayment(ctx context.Context, id string) (model.PaymentView, error) {
	view, err := s.rd.GetPayment(ctx, strings.TrimSpace(id))
	if err != nil {
		if isNotFound(err) {
			return model.PaymentView{}, business("not_found", "收据不存在")
		}
		return model.PaymentView{}, err
	}
	return view, nil
}

// PaymentSummaryForContract derives the collection state of one contract
// (PAY-5). The terminate dialog and the collection tab share this口径.
func (s *Service) PaymentSummaryForContract(ctx context.Context, contractID string) (model.PaymentSummary, error) {
	contract, err := s.rd.GetContract(ctx, contractID)
	if err != nil {
		if isNotFound(err) {
			return model.PaymentSummary{}, business("not_found", "合同不存在")
		}
		return model.PaymentSummary{}, err
	}
	return s.paymentSummaryForContract(ctx, contract, s.now().UTC())
}

// allocateReceiptNo picks the next receipt number of the current book. The
// book's high water mark and the highest stored number both count, so a
// deleted or restored row can never let a number be reused. A full book
// (999999) advances the book; the book digits grow by one per 9→10 boundary
// without limit. Callers must hold the write lock.
func (s *Service) allocateReceiptNo(ctx context.Context) (receiptNo string, book, seq, previousBook int, err error) {
	book, err = s.readReceiptBook(ctx)
	if err != nil {
		return "", 0, 0, 0, err
	}
	previousBook = book
	for {
		prefix := fmt.Sprintf("%s%02d-", receiptNoPrefix, book)
		maxStored, err := s.rd.MaxReceiptSeqForBook(ctx, prefix)
		if err != nil {
			return "", 0, 0, 0, err
		}
		highWater, err := s.readReceiptSeq(ctx, receiptSeqKeyPrefix+prefix)
		if err != nil {
			return "", 0, 0, 0, err
		}
		maxSeq := maxStored
		if highWater > maxSeq {
			maxSeq = highWater
		}
		if maxSeq >= receiptSeqMax {
			book++
			continue
		}
		seq = maxSeq + 1
		return fmt.Sprintf("%s%06d", prefix, seq), book, seq, previousBook, nil
	}
}

// finishReceiptAllocation persists the book and high water mark after the row
// is stored, and audits a book switch. Failed meta writes are only logged: the
// max-stored scan is the backstop, so a stale mark cannot issue a duplicate.
func (s *Service) finishReceiptAllocation(ctx context.Context, payment *model.Payment, book, seq, previousBook int) {
	prefix := fmt.Sprintf("%s%02d-", receiptNoPrefix, book)
	if err := s.st.SetMeta(ctx, receiptSeqKeyPrefix+prefix, strconv.Itoa(seq)); err != nil {
		slog.Warn("写入收据序号高水位失败", "key", prefix, "error", err)
	}
	if err := s.st.SetMeta(ctx, receiptBookKey, strconv.Itoa(book)); err != nil {
		slog.Warn("写入收据本册号失败", "book", book, "error", err)
	}
	if book != previousBook {
		s.logChange(ctx, model.ChangeEntityPayment, payment.ID, model.ChangeActionCreate,
			fmt.Sprintf("收据本册切换至第 %02d 本（首张 %s）", book, payment.ReceiptNo), nil)
	}
}

// readReceiptBook reads the current receipt book; absent means book 01 and a
// malformed value degrades to book 01 with a warning.
func (s *Service) readReceiptBook(ctx context.Context) (int, error) {
	raw, err := s.rd.GetMeta(ctx, receiptBookKey)
	if err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < 1 {
		slog.Warn("收据本册号无法解析，按第 01 本继续", "value", raw)
		return 1, nil
	}
	return n, nil
}

// readReceiptSeq reads one book's high water mark; absent or malformed reads
// as zero (the max-stored scan remains the backstop).
func (s *Service) readReceiptSeq(ctx context.Context, key string) (int, error) {
	raw, err := s.rd.GetMeta(ctx, key)
	if err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		slog.Warn("收据序号高水位值无法解析", "key", key, "value", raw)
		return 0, nil
	}
	return n, nil
}

func validPaymentMethod(method string) bool {
	for _, candidate := range PaymentMethods {
		if method == candidate {
			return true
		}
	}
	return false
}

// PaymentCategoryLabel renders a payment category for audit summaries and
// receipts.
func PaymentCategoryLabel(category string) string {
	switch category {
	case model.PaymentCategoryRent:
		return "租金"
	case model.PaymentCategoryDeposit:
		return "押金"
	case model.PaymentCategoryOther:
		return "其他"
	default:
		return category
	}
}

// paymentChanges builds the field-level audit diff of one created receipt.
func paymentChanges(payment *model.Payment) []model.FieldChange {
	direction := "收款"
	if payment.Direction == model.PaymentDirectionOut {
		direction = "退款"
	}
	changes := []model.FieldChange{
		{Field: "receipt_no", Label: "收据号", New: payment.ReceiptNo},
		{Field: "direction", Label: "方向", New: direction},
		{Field: "category", Label: "科目", New: PaymentCategoryLabel(payment.Category)},
		{Field: "paid_on", Label: "收款日期", New: payment.PaidOn},
		{Field: "amount", Label: "金额", New: formatMoneyValue(payment.Amount)},
	}
	if payment.Method != "" {
		changes = append(changes, model.FieldChange{Field: "method", Label: "收款方式", New: payment.Method})
	}
	if payment.Note != "" {
		changes = append(changes, model.FieldChange{Field: "note", Label: "备注", New: payment.Note})
	}
	if payment.RelatedPaymentID != "" {
		changes = append(changes, model.FieldChange{Field: "related_payment_id", Label: "原收据", New: payment.RelatedPaymentID})
	}
	return changes
}
