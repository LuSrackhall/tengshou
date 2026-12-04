-- 多资产合同（S2 / REQ-002）：合同 ↔ 资产从单值列改为 1:N 关联表，
-- 并给合同补充计价模式、押金与终止结算金额。
--
-- 1. contract_assets 每行是「这份合同 × 这件资产」的签约快照：
--    rent_scheme 与三种租金取签约时的资产配置，amount 是该资产在本次
--    租期内的全额应收（分之外以元存储，2 位小数）。
-- 2. contracts.pricing_mode：manual 手工金额（存量合同一律如此，金额不
--    重算）或 assets 按资产自动计价。
-- 3. contracts.deposit：押金，默认 0，不进入合同金额/应收。
-- 4. contracts.termination_receivable：终止结算金额，NULL 表示未结算；
--    0 是合法结算金额（起租日当天终止）。
-- 5. 回填：每条旧合同的 asset_id 变成一条关联；租金取迁移时的资产配置
--    （通常为 0），金额留 0；旧合同 pricing_mode=manual，金额不改写。
-- 6. contracts.asset_id 保留为兼容列（保存时镜像第一件资产），新代码以
--    contract_assets 为准。

CREATE TABLE IF NOT EXISTS contract_assets (
    contract_id  TEXT NOT NULL REFERENCES contracts(id) ON DELETE CASCADE,
    asset_id     TEXT NOT NULL,
    position     INTEGER NOT NULL DEFAULT 0,
    rent_scheme  TEXT NOT NULL DEFAULT 'natural_month'
                 CHECK (rent_scheme IN ('natural_month', 'daily_to_month', 'annual_average')),
    monthly_rent REAL NOT NULL DEFAULT 0,
    daily_rent   REAL NOT NULL DEFAULT 0,
    annual_rent  REAL NOT NULL DEFAULT 0,
    amount       REAL NOT NULL DEFAULT 0,   -- 该资产在本次租期内的全额应收（快照）
    PRIMARY KEY (contract_id, asset_id)
);
CREATE INDEX IF NOT EXISTS idx_contract_assets_asset ON contract_assets (asset_id);

ALTER TABLE contracts ADD COLUMN pricing_mode TEXT NOT NULL DEFAULT 'manual'
  CHECK (pricing_mode IN ('manual', 'assets'));
ALTER TABLE contracts ADD COLUMN deposit REAL NOT NULL DEFAULT 0;
ALTER TABLE contracts ADD COLUMN termination_receivable REAL; -- NULL=未结算/非自动合同

INSERT OR IGNORE INTO contract_assets
    (contract_id, asset_id, position, rent_scheme, monthly_rent, daily_rent, annual_rent, amount)
SELECT c.id, c.asset_id, 0,
       COALESCE(a.rent_scheme, 'natural_month'),
       COALESCE(a.monthly_rent, 0),
       COALESCE(a.daily_rent, 0),
       COALESCE(a.annual_rent, 0),
       0
FROM contracts c
LEFT JOIN assets a ON a.id = c.asset_id
WHERE c.asset_id IS NOT NULL AND c.asset_id <> '';
