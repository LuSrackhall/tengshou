-- 计费规则产品化（REQ-002/008/009）：账单实体与合同级规则覆盖。
--
-- 1. bills 以整数分存金额，rule_snapshot_json 在生成时冻结规则快照，
--    detail_json 存明细行数组；作废只置 status='voided'，保留号码与快照。
-- 2. 部分唯一索引保证同一合同同一计费周期至多一张有效账单；作废后可
--    重新生成同周期新记录。
-- 3. contract_billing 独立表存合同级覆盖，不改 contracts 内核；
--    ON DELETE RESTRICT 保证有计费规则的合同不可直接删除。
-- 4. app_meta 键 billing_rules_default 存全局规则 JSON，
--    billing_no_seq:BZ-YYYY- 存年度账单号高水位（沿用 contract_no_seq:
--    模式，删号不回收）。

CREATE TABLE IF NOT EXISTS bills (
    id                 TEXT PRIMARY KEY,
    contract_id        TEXT NOT NULL REFERENCES contracts(id) ON DELETE RESTRICT,
    bill_no            TEXT NOT NULL UNIQUE,
    period_index       INTEGER NOT NULL DEFAULT 0,
    period_start       TEXT NOT NULL,
    period_end         TEXT NOT NULL,
    amount_cents       INTEGER NOT NULL DEFAULT 0,
    detail_json        TEXT NOT NULL DEFAULT '[]',
    rule_snapshot_json TEXT NOT NULL DEFAULT '{}',
    status             TEXT NOT NULL DEFAULT 'generated'
                       CHECK (status IN ('generated', 'voided')),
    note               TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_bills_active_period
  ON bills (contract_id, period_start, period_end) WHERE status = 'generated';
CREATE INDEX IF NOT EXISTS idx_bills_contract_period
  ON bills (contract_id, period_start);
CREATE INDEX IF NOT EXISTS idx_bills_bill_no ON bills (bill_no);

CREATE TABLE IF NOT EXISTS contract_billing (
    contract_id TEXT PRIMARY KEY REFERENCES contracts(id) ON DELETE RESTRICT,
    rules_json  TEXT NOT NULL DEFAULT '{}',
    rate_cents  INTEGER NOT NULL DEFAULT 0,
    updated_at  TEXT NOT NULL
);
