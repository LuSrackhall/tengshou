-- 资产档案字段架构（te-1b28c）：资产类型 + 动态字段，必填用户可配。
--
-- 1. field_definitions 允许实体 asset，并新增「适用资产类型」列 applies_to
--    （空串 = 全部类型，'house' = 房产专属）。SQLite 无法修改已有 CHECK
--    约束，按官方 12 步流程重建表；迁移在关闭外键检查的会话里执行
--    （store.migrate 负责开关并在结束后做外键校验）。
-- 2. assets 增加 data_json：自定义资产字段值按字段键存储；五个内置字段
--    （名称 / 房号 / 地址 / 面积 / 备注）继续绑定一等列，存量行不回填。
-- 3. 种入五个内置资产字段定义：名称系统必填且不可取消；其余四个的必填
--    由用户在「字段」页配置（默认可选，与迁移前行为一致）。
CREATE TABLE field_definitions_asset (
    id            TEXT PRIMARY KEY,
    entity        TEXT NOT NULL CHECK (entity IN ('contract', 'party', 'asset')),
    key           TEXT NOT NULL,
    label         TEXT NOT NULL,
    type          TEXT NOT NULL,
    required      INTEGER NOT NULL DEFAULT 0,
    default_value TEXT NOT NULL DEFAULT '',
    options_json  TEXT NOT NULL DEFAULT '[]',
    in_ledger     INTEGER NOT NULL DEFAULT 1,
    in_template   INTEGER NOT NULL DEFAULT 1,
    built_in      INTEGER NOT NULL DEFAULT 0,
    archived      INTEGER NOT NULL DEFAULT 0,
    sort_order    INTEGER NOT NULL DEFAULT 0,
    note          TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    group_name    TEXT NOT NULL DEFAULT '',
    applies_to    TEXT NOT NULL DEFAULT '',
    UNIQUE (entity, key)
);

INSERT INTO field_definitions_asset (
    id, entity, key, label, type, required, default_value, options_json,
    in_ledger, in_template, built_in, archived, sort_order, note,
    created_at, updated_at, group_name, applies_to
)
SELECT
    id, entity, key, label, type, required, default_value, options_json,
    in_ledger, in_template, built_in, archived, sort_order, note,
    created_at, updated_at, group_name, ''
FROM field_definitions;

DROP TABLE field_definitions;
ALTER TABLE field_definitions_asset RENAME TO field_definitions;

-- 重建 field_definitions 上的索引（随旧表一起被删除）。
CREATE INDEX IF NOT EXISTS idx_fields_entity ON field_definitions (entity, archived, sort_order);

ALTER TABLE assets ADD COLUMN data_json TEXT NOT NULL DEFAULT '{}';

INSERT INTO field_definitions
    (id, entity, key, label, type, required, default_value, options_json,
     in_ledger, in_template, built_in, archived, sort_order, note,
     created_at, updated_at, group_name, applies_to)
VALUES
    ('fd_asset_name',    'asset', 'name',     '名称',     'text',     1, '', '[]', 1, 1, 1, 0, 10, '', '2026-11-30T00:00:00Z', '2026-11-30T00:00:00Z', '', ''),
    ('fd_asset_room_no', 'asset', 'room_no',  '房号',     'text',     0, '', '[]', 1, 1, 1, 0, 20, '', '2026-11-30T00:00:00Z', '2026-11-30T00:00:00Z', '', ''),
    ('fd_asset_address', 'asset', 'address',  '地址',     'text',     0, '', '[]', 1, 1, 1, 0, 30, '', '2026-11-30T00:00:00Z', '2026-11-30T00:00:00Z', '', ''),
    ('fd_asset_area',    'asset', 'area_sqm', '面积（㎡）', 'number',  0, '', '[]', 1, 1, 1, 0, 40, '', '2026-11-30T00:00:00Z', '2026-11-30T00:00:00Z', '', ''),
    ('fd_asset_note',    'asset', 'note',     '备注',     'longtext', 0, '', '[]', 1, 1, 1, 0, 50, '', '2026-11-30T00:00:00Z', '2026-11-30T00:00:00Z', '', '');
