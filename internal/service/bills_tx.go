package service

// WI-03 事务 SQL 助手：在独立写连接上执行 BEGIN IMMEDIATE，使多语句写入与变更记录
// 在同一 SQLite 事务内提交或整体回滚（store.Store 内部连接池为单连接且不导出 WithTx，
// 直接借用会死锁）。调用方均须持有 s.writeLock()。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func (s *Service) txExec(ctx context.Context, fn func(conn *sql.Conn) (any, error)) (any, error) {
	v := url.Values{}
	v.Add("_pragma", "busy_timeout(5000)")
	v.Add("_pragma", "foreign_keys(1)")
	dsn := "file:" + filepath.ToSlash(s.st.Path()) + "?" + v.Encode()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开写事务连接: %w", err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()

	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("获取写事务连接: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, fmt.Errorf("开启写事务: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()

	out, err := fn(conn)
	if err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return nil, fmt.Errorf("提交写事务: %w", err)
	}
	committed = true
	return out, nil
}

func upsertAppMeta(ctx context.Context, conn *sql.Conn, key, value string) error {
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO app_meta (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return fmt.Errorf("写入应用元数据 %s: %w", key, err)
	}
	return nil
}

func readAppMetaTx(ctx context.Context, conn *sql.Conn, key string) (string, error) {
	var val string
	err := conn.QueryRowContext(ctx, `SELECT value FROM app_meta WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("读取应用元数据 %s: %w", key, err)
	}
	return val, nil
}

func saveContractOverrideTx(ctx context.Context, conn *sql.Conn, contractID string, rules BillingRules) error {
	rulesJSON, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("编码合同计费规则: %w", err)
	}
	now := model.Now().UTC().Format(time.RFC3339Nano)
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO contract_billing (contract_id, rules_json, rate_cents, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (contract_id) DO UPDATE SET
			rules_json = excluded.rules_json,
			rate_cents = excluded.rate_cents,
			updated_at = excluded.updated_at`,
		contractID, string(rulesJSON), rules.RateCents, now); err != nil {
		return fmt.Errorf("写入合同计费规则: %w", err)
	}
	return nil
}

func activeBillPeriodExistsTx(ctx context.Context, conn *sql.Conn, contractID, start, end string) (bool, error) {
	var n int
	err := conn.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM bills
		WHERE contract_id = ? AND period_start = ? AND period_end = ? AND status = ?`,
		contractID, start, end, BillStatusGenerated).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("检查账单周期重复: %w", err)
	}
	return n > 0, nil
}

// nextBillNoTx allocates the next BZ-YYYY-NNNN number for the year of
// periodStart using max(high water mark, max stored suffix) + 1. The caller
// must be inside a transaction.
func nextBillNoTx(ctx context.Context, conn *sql.Conn, periodStart string) (string, error) {
	year := strconv.Itoa(model.Now().Year())
	if len(periodStart) >= 4 {
		if _, err := strconv.Atoi(periodStart[:4]); err == nil {
			year = periodStart[:4]
		}
	}
	prefix := "BZ-" + year + "-"
	key := billSeqKeyPrefix + prefix

	rawMark, err := readAppMetaTx(ctx, conn, key)
	if err != nil {
		return "", err
	}
	highWater := 0
	if trimmed := strings.TrimSpace(rawMark); trimmed != "" {
		if n, err := strconv.Atoi(trimmed); err == nil && n > 0 {
			highWater = n
		}
	}
	var maxStored int
	if err := conn.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(CAST(SUBSTR(bill_no, ?) AS INTEGER)), 0)
		FROM bills WHERE bill_no LIKE ?`, len(prefix)+1, prefix+"%").Scan(&maxStored); err != nil {
		return "", fmt.Errorf("查询年度最大账单号: %w", err)
	}
	maxSeq := highWater
	if maxStored > maxSeq {
		maxSeq = maxStored
	}
	for i := maxSeq + 1; i < maxSeq+10000; i++ {
		if i > billSeqMax {
			return "", business("conflict", "%s 年度账单编号已用尽", year)
		}
		candidate := fmt.Sprintf("%s%04d", prefix, i)
		var exists int
		if err := conn.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM bills WHERE bill_no = ?`, candidate).Scan(&exists); err != nil {
			return "", fmt.Errorf("检查账单编号占用: %w", err)
		}
		if exists == 0 {
			if err := upsertAppMeta(ctx, conn, key, strconv.Itoa(i)); err != nil {
				return "", err
			}
			return candidate, nil
		}
	}
	return "", fmt.Errorf("分配账单编号失败：年度 %s 候选区间耗尽", year)
}

func insertBillTx(
	ctx context.Context, conn *sql.Conn, contractID, billNo string,
	periodIndex int, start, end string, amountCents int64,
	detailJSON, snapshotJSON, note string,
) (*store.Bill, error) {
	id, err := model.NewID("bil")
	if err != nil {
		return nil, err
	}
	nowTime := model.Now().UTC()
	now := nowTime.Format(time.RFC3339Nano)
	_, err = conn.ExecContext(ctx, `
		INSERT INTO bills (id, contract_id, bill_no, period_index, period_start, period_end,
			amount_cents, detail_json, rule_snapshot_json, status, note, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, contractID, billNo, periodIndex, start, end, amountCents,
		detailJSON, snapshotJSON, BillStatusGenerated, note, now, now)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "UNIQUE constraint failed") {
			if strings.Contains(msg, "bills.bill_no") {
				return nil, fmt.Errorf("%w: %s", store.ErrDuplicateBillNo, billNo)
			}
			return nil, business("duplicate", "账单周期 [%s, %s] 已存在未作废账单，不可重复生成", start, end)
		}
		return nil, fmt.Errorf("写入账单: %w", err)
	}
	return &store.Bill{
		ID: id, ContractID: contractID, BillNo: billNo,
		PeriodIndex: periodIndex, PeriodStart: start, PeriodEnd: end,
		AmountCents: amountCents, DetailJSON: detailJSON, RuleSnapshotJSON: snapshotJSON,
		Status: BillStatusGenerated, Note: note, CreatedAt: nowTime, UpdatedAt: nowTime,
	}, nil
}

func (s *Service) newChangeLog(ctx context.Context, entity, entityID, action, summary string, changes []model.FieldChange) model.ChangeLog {
	id, err := model.NewID("chg")
	if err != nil {
		id = "chg_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return model.ChangeLog{
		ID: id, Entity: entity, EntityID: entityID, Action: action,
		Actor: s.actorFor(ctx), Summary: summary, Changes: changes,
		CreatedAt: s.now().UTC(),
	}
}

func appendChangeLogTx(ctx context.Context, conn *sql.Conn, entry model.ChangeLog) error {
	if entry.Changes == nil {
		entry.Changes = []model.FieldChange{}
	}
	raw, err := json.Marshal(entry.Changes)
	if err != nil {
		return fmt.Errorf("编码变更记录: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO change_log (id, entity, entity_id, action, actor, summary, changes_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.Entity, entry.EntityID, entry.Action, entry.Actor,
		entry.Summary, string(raw), entry.CreatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("写入变更记录: %w", err)
	}
	return nil
}

func updateContractRowTx(ctx context.Context, conn *sql.Conn, c *model.Contract) error {
	data := c.Data
	if data == nil {
		data = map[string]any{}
	}
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("编码合同扩展字段: %w", err)
	}
	var terminationReceivable any
	if c.TerminationReceivable != nil {
		terminationReceivable = *c.TerminationReceivable
	}
	nowTime := model.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = nowTime
	}
	c.UpdatedAt = nowTime
	_, err = conn.ExecContext(ctx, `
		UPDATE contracts SET
			status = ?, terminated_on = ?, termination_reason = ?, termination_note = ?,
			termination_receivable = ?, updated_at = ?, data_json = ?
		WHERE id = ?`,
		c.Status, c.TerminatedOn, c.TerminationReason, c.TerminationNote,
		terminationReceivable, nowTime.Format(time.RFC3339Nano), string(dataJSON), c.ID)
	if err != nil {
		return fmt.Errorf("更新合同终止状态: %w", err)
	}
	return nil
}

// generateTerminationBillTx is the non-locking helper called by TerminateContract
// inside its transaction (caller already holds s.writeLock()). It uses the same
// billing engine and freezes rule_snapshot_json for both termination_prorate
// true and false; no refund bills are created.
func (s *Service) generateTerminationBillTx(ctx context.Context, conn *sql.Conn, contract model.Contract) (*BillView, error) {
	if strings.TrimSpace(contract.LeaseStart) == "" || strings.TrimSpace(contract.LeaseEnd) == "" {
		return nil, nil
	}
	rules, source, err := resolveBillingRulesFromTx(ctx, conn, contract.ID)
	if err != nil {
		return nil, err
	}
	if rules.RateCents <= 0 {
		// No configured rate: termination still succeeds (REQ-018 baseline).
		return nil, nil
	}
	leaseStart := contract.LeaseStart
	leaseEnd := contract.LeaseEnd
	effectiveEnd, err := EffectiveBillingEnd(rules, leaseEnd, contract.TerminatedOn)
	if err != nil {
		return nil, err
	}
	if effectiveEnd < leaseStart {
		return nil, business("invalid_billing_period",
			"退租最后计费日 %s 早于起租日 %s，无法生成退租末期账单", effectiveEnd, leaseStart)
	}

	// Idempotency: skip if a generated bill already covers effectiveEnd.
	rows, err := conn.QueryContext(ctx, `
		SELECT period_start, period_end, amount_cents FROM bills
		WHERE contract_id = ? AND status = ?
		ORDER BY period_start ASC`, contract.ID, BillStatusGenerated)
	if err != nil {
		return nil, fmt.Errorf("查询合同已生成账单: %w", err)
	}
	type billedSpan struct {
		start, end string
		amount     int64
	}
	var spans []billedSpan
	for rows.Next() {
		var s0 billedSpan
		if err := rows.Scan(&s0.start, &s0.end, &s0.amount); err != nil {
			rows.Close()
			return nil, fmt.Errorf("读取已生成账单: %w", err)
		}
		spans = append(spans, s0)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历已生成账单: %w", err)
	}

	var priorCents int64
	lastBilledEnd := ""
	for _, sp := range spans {
		priorCents += sp.amount
		if sp.start <= effectiveEnd && sp.end >= effectiveEnd {
			return nil, nil
		}
		if sp.end > lastBilledEnd {
			lastBilledEnd = sp.end
		}
	}

	start := leaseStart
	if lastBilledEnd != "" {
		if lastBilledEnd >= effectiveEnd {
			return nil, nil
		}
		nextDay, err := shiftDate(lastBilledEnd, 1)
		if err != nil {
			return nil, err
		}
		start = nextDay
	}

	// Compute the remaining unbilled tail and absorb tail differences against
	// the one-shot total from lease_start (minus previously billed amounts).
	snap, err := CalculateBill(rules, start, effectiveEnd, true)
	if err != nil {
		return nil, err
	}
	snap.Source = source
	ref, err := CalculateBill(rules, leaseStart, effectiveEnd, true)
	if err != nil {
		return nil, err
	}
	applyTailAdjustment(snap, ref.TotalCents-priorCents)

	periodIndex := 1
	var maxIdx sql.NullInt64
	if err := conn.QueryRowContext(ctx,
		`SELECT MAX(period_index) FROM bills WHERE contract_id = ?`, contract.ID).Scan(&maxIdx); err != nil {
		return nil, fmt.Errorf("查询最大账单期次: %w", err)
	}
	if maxIdx.Valid {
		periodIndex = int(maxIdx.Int64) + 1
	}

	detailJSON, err := snap.DetailJSON()
	if err != nil {
		return nil, err
	}
	snapshotJSON, err := snap.SnapshotJSON()
	if err != nil {
		return nil, err
	}

	note := fmt.Sprintf("退租末期账单（终止日 %s，boundary=%s，termination_prorate=%v）",
		contract.TerminatedOn, rules.Boundary, rules.TerminationProrate)
	for attempt := 0; attempt < billAllocRetries; attempt++ {
		billNo, err := nextBillNoTx(ctx, conn, start)
		if err != nil {
			return nil, err
		}
		row, err := insertBillTx(ctx, conn, contract.ID, billNo, periodIndex,
			start, effectiveEnd, snap.TotalCents, detailJSON, snapshotJSON, note)
		if errors.Is(err, store.ErrDuplicateBillNo) {
			continue
		}
		if err != nil {
			return nil, err
		}
		view, err := billViewFromRow(*row)
		if err != nil {
			return nil, err
		}
		if err := appendChangeLogTx(ctx, conn, s.newChangeLog(ctx,
			ChangeEntityBill, view.ID, model.ChangeActionCreate,
			fmt.Sprintf("生成退租末期账单 %s：合同 %s，周期 %s～%s，金额 %s 元",
				view.BillNo, contract.ContractNo, view.PeriodStart, view.PeriodEnd, moneySpan(view.AmountCents)),
			billChanges(view))); err != nil {
			return nil, err
		}
		return &view, nil
	}
	return nil, fmt.Errorf("退租末期账单编号分配失败")
}

func resolveBillingRulesFromTx(ctx context.Context, conn *sql.Conn, contractID string) (BillingRules, string, error) {
	base := DefaultBillingRules()
	raw, err := readAppMetaTx(ctx, conn, billingRulesDefaultKey)
	if err != nil {
		return base, "", fmt.Errorf("读取全局计费规则: %w", err)
	}
	global, _, err := parseBillingRulesJSON(base, raw)
	if err != nil {
		return base, "", err
	}
	var cbRaw string
	err = conn.QueryRowContext(ctx,
		`SELECT rules_json FROM contract_billing WHERE contract_id = ?`, contractID).Scan(&cbRaw)
	if err == nil {
		effective, _, perr := parseBillingRulesJSON(global, cbRaw)
		return effective, "contract", perr
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return base, "", fmt.Errorf("读取合同计费规则: %w", err)
	}
	return global, "global", nil
}
