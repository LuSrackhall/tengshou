-- 主体多证件（te-x3jvk）：证件从「无类型单值」升为「带类型 0..n 条」。
--
-- 1. party_documents：每主体 0..n 条带类型证件（居民身份证 / 统一社会信用
--    代码 / 护照 / 港澳台通行证 / 外国人永居证 / 军官证 / 其他）。类型是内置
--    枚举，模板绑定 party_a.doc.<类型> 按类型取号，解决「信用代码栏与身份证
--    栏不得串」的问题。
-- 2. 不变式：每主体至多一条主证件（is_primary=1，部分唯一索引保证）；号码去
--    空白后非空；删除主体时证件行级联删除。
-- 3. parties.rep_party_id：单位负责人（法定代表人 / 个体工商户经营者）指向
--    kind=person 的档案，可空；非 person 引用在服务层拒绝，档案删除时置空。
-- 4. 回填：现有非空 id_number → 一条主证件；类型按档案类型推断
--    （person → id_card，organization → credit_code）。空证件号不建行，与
--    「存量档案可编辑、不强制证件号」的现状一致。
-- 5. parties.id_number 保留为主证件号码的派生冗余列：写路径同步维护，读取兼
--    容，旧绑定 party_a.id_number 与旧客户端继续可用。

CREATE TABLE party_documents (
    id         TEXT PRIMARY KEY,
    party_id   TEXT NOT NULL REFERENCES parties (id) ON DELETE CASCADE,
    doc_type   TEXT NOT NULL,
    doc_number TEXT NOT NULL,
    is_primary INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_party_documents_party ON party_documents (party_id);
CREATE INDEX IF NOT EXISTS idx_party_documents_type_number
    ON party_documents (doc_type, doc_number);
-- 每主体至多一条主证件。
CREATE UNIQUE INDEX IF NOT EXISTS idx_party_documents_primary
    ON party_documents (party_id) WHERE is_primary = 1;

ALTER TABLE parties ADD COLUMN rep_party_id TEXT NOT NULL DEFAULT '';

INSERT INTO party_documents (id, party_id, doc_type, doc_number, is_primary, created_at, updated_at)
SELECT
    'pdoc_' || id,
    id,
    CASE kind WHEN 'organization' THEN 'credit_code' ELSE 'id_card' END,
    trim(id_number),
    1,
    created_at,
    updated_at
FROM parties
WHERE trim(id_number) <> '';

-- 内核「证件号」字段语义调整：不再直接编辑，改为证件列表派生的主证件号。
UPDATE field_definitions
SET note = '主证件号（派生）', updated_at = '2026-12-01T00:00:00Z'
WHERE entity = 'party' AND key = 'id_number';
