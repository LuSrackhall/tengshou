-- 档案「本方」标记（te-piwjf）。
--
-- 统一档案实体同时服务合同甲方（本方）与乙方（相对方）。is_self 标记我方
-- 主体（出租方），新建合同时作为甲方优先带出；甲方仍从同一档案列表选择，
-- 不新增独立实体。存量档案默认 0（非本方），行为不变。
ALTER TABLE parties ADD COLUMN is_self INTEGER NOT NULL DEFAULT 0;
