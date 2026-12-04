-- 资产月租计价方案（S1 / REQ-001 ASSET-1）：每件资产三选一，默认标准月租。
--
-- 1. rent_scheme：natural_month 标准月租（默认）/ daily_to_month 日租折月 /
--    annual_average 年租平摊。
-- 2. 三种金额列都允许 0：历史资产不强制补价，自动计价合同签约前再按所选
--    方案要求金额 > 0（S2）。
-- 3. 现有资产自动成为标准月租 0 元，无需回填。

ALTER TABLE assets ADD COLUMN rent_scheme TEXT NOT NULL DEFAULT 'natural_month'
  CHECK (rent_scheme IN ('natural_month', 'daily_to_month', 'annual_average'));
ALTER TABLE assets ADD COLUMN monthly_rent REAL NOT NULL DEFAULT 0;
ALTER TABLE assets ADD COLUMN daily_rent REAL NOT NULL DEFAULT 0;
ALTER TABLE assets ADD COLUMN annual_rent REAL NOT NULL DEFAULT 0;
