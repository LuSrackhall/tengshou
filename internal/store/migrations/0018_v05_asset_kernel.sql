-- v0.5 资产字段内核重划（te-pqv67）：资产内核只保留有系统逻辑的字段，
-- 房产专属与通用字段全部下沉为普通动态字段（built_in=0，可改 / 可归档 /
-- 可删除）。
--
-- 1. field_definitions：资产「地址 / 房号 / 面积」下沉为普通字段并限定
--    适用类型 house（房产专属默认字段）；「备注」下沉为普通字段、适用
--    全部资产类型（applies_to 为空）。
-- 2. assets：按 SQLite 官方 12 步流程重建，删除 address / room_no /
--    area_sqm / note 四列；四者的值改存 data_json。用户确认本机无数据
--    需保留，因此不做旧值回填。
-- 迁移在关闭外键检查的会话里执行（store.migrate 负责开关并在结束后做外键
-- 校验）。contracts.asset_id 是普通列（无外键），重建 assets 不影响合同引用。

CREATE TABLE assets_kernel (
    id          TEXT PRIMARY KEY,
    asset_type  TEXT NOT NULL DEFAULT 'house' CHECK (asset_type <> ''),
    name        TEXT NOT NULL,
    data_json   TEXT NOT NULL DEFAULT '{}',
    enabled     INTEGER NOT NULL DEFAULT 1,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

INSERT INTO assets_kernel (id, asset_type, name, data_json, enabled, created_at, updated_at)
SELECT id, asset_type, name, data_json, enabled, created_at, updated_at
FROM assets;

DROP TABLE assets;
ALTER TABLE assets_kernel RENAME TO assets;

-- 重建 assets 上的全部索引（随旧表一起被删除）。
CREATE INDEX IF NOT EXISTS idx_assets_name ON assets (name);
CREATE INDEX IF NOT EXISTS idx_assets_type ON assets (asset_type, name);

-- 下沉为非系统字段：地址 / 房号 / 面积是房产专属默认字段，备注对所有
-- 资产类型通用。四者仍可编辑、归档、恢复与删除。
UPDATE field_definitions
SET built_in = 0, applies_to = 'house', updated_at = '2026-12-01T00:00:00Z'
WHERE entity = 'asset' AND key IN ('address', 'room_no', 'area_sqm');

UPDATE field_definitions
SET built_in = 0, updated_at = '2026-12-01T00:00:00Z'
WHERE entity = 'asset' AND key = 'note';
