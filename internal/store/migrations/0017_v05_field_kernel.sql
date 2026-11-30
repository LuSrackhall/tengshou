-- v0.5 字段内核重划（te-kdall）：合同与相对方只保留有系统逻辑的内核字段，
-- 其余字段下沉为普通动态字段（built_in=0，可改 / 可归档 / 可删除）。
--
-- 1. field_definitions：合同「合同类型」与相对方「电话 / 地址 / 备注」下沉为
--    普通字段；合同类型保留原 sort_order=40，分组置「基本信息」，避免掉进
--    「其他约定」。v0.1 遗留的「生效日期 / 到期日期」字段定义删除。
-- 2. contracts：按 SQLite 官方 12 步流程重建，删除 valid_from / valid_to
--    两列；合同类型下沉后其值改存 data_json，原 type 列一并移除。
-- 3. parties：按同一流程重建，删除 phone / address / note 三列；三者的值
--    改存 data_json。用户确认本机无数据需保留，因此不做旧值回填。
-- 迁移在关闭外键检查的会话里执行（store.migrate 负责开关并在结束后做外键
-- 校验），重建时逐列拷贝，子表（签名 / 输出 PDF / 公章关联）引用保持不变。

CREATE TABLE contracts_kernel (
    id                 TEXT PRIMARY KEY,
    contract_no        TEXT NOT NULL DEFAULT '',
    year               INTEGER NOT NULL DEFAULT 0,
    title              TEXT NOT NULL,
    template_id        TEXT REFERENCES templates (id) ON DELETE SET NULL,
    party_a_id         TEXT REFERENCES parties (id) ON DELETE SET NULL,
    party_b_id         TEXT REFERENCES parties (id) ON DELETE SET NULL,
    asset_id           TEXT,
    status             TEXT NOT NULL DEFAULT 'draft'
                       CHECK (status IN ('draft', 'active', 'terminated', 'archived')),
    signed_on          TEXT NOT NULL DEFAULT '',
    lease_start        TEXT NOT NULL DEFAULT '',
    lease_end          TEXT NOT NULL DEFAULT '',
    amount             REAL NOT NULL DEFAULT 0,
    terminated_on      TEXT NOT NULL DEFAULT '',
    termination_reason TEXT NOT NULL DEFAULT '',
    termination_note   TEXT NOT NULL DEFAULT '',
    source_contract_id TEXT NOT NULL DEFAULT '',
    data_json          TEXT NOT NULL DEFAULT '{}',
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);

INSERT INTO contracts_kernel (
    id, contract_no, year, title, template_id, party_a_id, party_b_id, asset_id,
    status, signed_on, lease_start, lease_end, amount, terminated_on,
    termination_reason, termination_note, source_contract_id, data_json,
    created_at, updated_at
)
SELECT
    id, contract_no, year, title, template_id, party_a_id, party_b_id, asset_id,
    status, signed_on, lease_start, lease_end, amount, terminated_on,
    termination_reason, termination_note, source_contract_id, data_json,
    created_at, updated_at
FROM contracts;

DROP TABLE contracts;
ALTER TABLE contracts_kernel RENAME TO contracts;

-- 重建 contracts 上的全部索引（随旧表一起被删除）。
CREATE INDEX IF NOT EXISTS idx_contracts_party_a ON contracts (party_a_id);
CREATE INDEX IF NOT EXISTS idx_contracts_party_b ON contracts (party_b_id);
CREATE INDEX IF NOT EXISTS idx_contracts_template ON contracts (template_id);
CREATE INDEX IF NOT EXISTS idx_contracts_status ON contracts (status);
CREATE INDEX IF NOT EXISTS idx_contracts_created ON contracts (created_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_contracts_no ON contracts (contract_no) WHERE contract_no <> '';
CREATE INDEX IF NOT EXISTS idx_contracts_year ON contracts (year, created_at);
CREATE INDEX IF NOT EXISTS idx_contracts_source ON contracts (source_contract_id);
CREATE INDEX IF NOT EXISTS idx_contracts_asset ON contracts (asset_id, status);
CREATE INDEX IF NOT EXISTS idx_contracts_lease_end ON contracts (status, lease_end);

CREATE TABLE parties_kernel (
    id                      TEXT PRIMARY KEY,
    kind                    TEXT NOT NULL CHECK (kind IN ('person', 'organization')),
    name                    TEXT NOT NULL,
    id_number               TEXT NOT NULL DEFAULT '',
    data_json               TEXT NOT NULL DEFAULT '{}',
    id_front_path           TEXT NOT NULL DEFAULT '',
    id_front_sha256         TEXT NOT NULL DEFAULT '',
    id_back_path            TEXT NOT NULL DEFAULT '',
    id_back_sha256          TEXT NOT NULL DEFAULT '',
    signature_asset_id      TEXT NOT NULL DEFAULT '',
    seal_asset_id           TEXT NOT NULL DEFAULT '',
    seal_source             TEXT NOT NULL DEFAULT '',
    signature_seal_asset_id TEXT NOT NULL DEFAULT '',
    signature_seal_source   TEXT NOT NULL DEFAULT '',
    created_at              TEXT NOT NULL,
    updated_at              TEXT NOT NULL
);

INSERT INTO parties_kernel (
    id, kind, name, id_number, data_json, id_front_path, id_front_sha256,
    id_back_path, id_back_sha256, signature_asset_id, seal_asset_id,
    seal_source, signature_seal_asset_id, signature_seal_source,
    created_at, updated_at
)
SELECT
    id, kind, name, id_number, data_json, id_front_path, id_front_sha256,
    id_back_path, id_back_sha256, signature_asset_id, seal_asset_id,
    seal_source, signature_seal_asset_id, signature_seal_source,
    created_at, updated_at
FROM parties;

DROP TABLE parties;
ALTER TABLE parties_kernel RENAME TO parties;

-- 重建 parties 上的全部索引（随旧表一起被删除）。
CREATE INDEX IF NOT EXISTS idx_parties_name ON parties (name);
CREATE INDEX IF NOT EXISTS idx_parties_id_number ON parties (id_number);

-- 下沉为非系统字段：仍可编辑、归档、恢复与删除，但不再绑定内核逻辑。
UPDATE field_definitions
SET built_in = 0, group_name = '基本信息', updated_at = '2026-11-30T00:00:00Z'
WHERE entity = 'contract' AND key = 'type';

UPDATE field_definitions
SET built_in = 0, updated_at = '2026-11-30T00:00:00Z'
WHERE entity = 'party' AND key IN ('phone', 'address', 'note');

-- v0.1 遗留日期字段删除（租期 lease_start / lease_end 才是 v0.2 起的口径）。
DELETE FROM field_definitions
WHERE entity = 'contract' AND key IN ('valid_from', 'valid_to');
