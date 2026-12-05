-- 收款与收据（S4 / REQ-008）：每笔收款/退款绑定一份合同，收据号由服务端
-- 按「本册 + 序号」连续分配（SJ-01-000001），跨年不重置、写满换下一本、
-- 号码永不复用；作废只置 voided=1 并保留号码，不提供删除。
--
-- 1. payments 对合同是 ON DELETE RESTRICT：有收款/退款记录的合同不能删除
--    （收据是财务凭证，只能终止或归档）；service 层另有预检给出中文提示。
-- 2. 退款（direction=out）通过 related_payment_id 关联同一合同、同一科目的
--    原收款收据；可退余额由服务层按未作废退款累计校验。
-- 3. receipt_no 为空的唯一索引不生效（部分索引），为将来无号登记留口；
--    正常保存的每笔收款都有服务端分配的号码。
-- 4. 收据号高水位存 app_meta：receipt_current_book 记当前本册号，
--    receipt_no_seq:SJ-<本册>- 记该本册已分配的最大序号。

CREATE TABLE IF NOT EXISTS payments (
    id                  TEXT PRIMARY KEY,
    contract_id         TEXT NOT NULL REFERENCES contracts(id) ON DELETE RESTRICT,
    receipt_no          TEXT NOT NULL DEFAULT '',
    direction           TEXT NOT NULL DEFAULT 'in'
                        CHECK (direction IN ('in', 'out')),
    category            TEXT NOT NULL DEFAULT 'rent'
                        CHECK (category IN ('rent', 'deposit', 'other')),
    paid_on             TEXT NOT NULL DEFAULT '',
    amount              REAL NOT NULL DEFAULT 0,
    method              TEXT NOT NULL DEFAULT '',
    note                TEXT NOT NULL DEFAULT '',
    related_payment_id  TEXT NOT NULL DEFAULT '',
    voided              INTEGER NOT NULL DEFAULT 0,
    voided_at           TEXT NOT NULL DEFAULT '',
    void_note           TEXT NOT NULL DEFAULT '',
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_payments_receipt_no
  ON payments (receipt_no) WHERE receipt_no <> '';
CREATE INDEX IF NOT EXISTS idx_payments_contract ON payments (contract_id, paid_on);
CREATE INDEX IF NOT EXISTS idx_payments_paid_on ON payments (paid_on);
CREATE INDEX IF NOT EXISTS idx_payments_related ON payments (related_payment_id);
