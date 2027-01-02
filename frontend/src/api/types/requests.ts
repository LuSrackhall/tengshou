// 写入类接口的请求体与列表查询参数。
//
// 来源（与 Go 侧逐字段核对）：
//   internal/service/parties.go     PartyInput
//   internal/service/assets.go      AssetInput
//   internal/service/contracts.go   ContractInput
//   internal/service/fields.go      FieldInput（更新是部分更新）
//   internal/service/seals.go       SealInput
//   internal/service/renewal.go     RenewalDraft
//   internal/httpapi/templateapi.go templateImportRequest / preview / generate /
//                                   preflight / batch 请求结构
//   internal/httpapi/appapi.go      filter() / contracts 查询参数
//   internal/httpapi/signapi.go     createSignSessionInput
//
// 规则：Go 侧的非指针字段在这里可按可选处理（缺省即零值）；更新接口
// 只覆盖显式提交的字段。

import type {
  ChangeEntity,
  ChangeSource,
  ListQuery,
  YearCount,
} from "./common";
import type { DocumentKind, DocumentStatus } from "./documents";
import type { AssetType, LeaseStatus, RentScheme } from "./assets";
import type {
  ContractPricingMode,
  ContractStatus,
  FieldDefinition,
  FieldEntity,
  FieldType,
  PartyDocType,
  PartyKind,
  Placement,
  TemplateKind,
  TerminationReason,
} from "./records";

// ---------- 相对方 ----------

/** PartyInput：保存档案（新建/更新共用）。 */
export interface PartyInput {
  id?: string;
  kind: PartyKind;
  name: string;
  /** 兼容单值：省略 documents 时作为默认类型的主证件号码。 */
  id_number?: string;
  /** 带类型证件列表；提供时整体替换。新建至少一条且恰有一条主证件。 */
  documents?: PartyDocumentInput[];
  /** 单位负责人档案 id（仅单位；必须指向个人档案）；空串清除。 */
  rep_party_id?: string;
  /** 本方档案（我方主体，通常作为合同甲方）；省略按 false 处理。 */
  is_self?: boolean;
  /** 普通字段（电话、地址、备注等）也通过 data 提交。 */
  data?: Record<string, unknown>;
}

/** 证件写入项：id 仅用于回传既有证件（保持稳定标识）。 */
export interface PartyDocumentInput {
  id?: string;
  type: PartyDocType;
  number: string;
  primary: boolean;
}

// ---------- 房产 ----------

/** AssetInput：保存资产档案（新建/更新共用）；只有名称是内核字段。 */
export interface AssetInput {
  id?: string;
  asset_type?: AssetType;
  name: string;
  /** 资产字段值（地址、房号、面积、备注等普通字段也在其中）；空值清除该键。 */
  data?: Record<string, unknown>;
  /** 不传时保持原启用状态（停用/启用是显式动作）。 */
  enabled?: boolean;
  /** 月租计价方案（S1）；省略保持原值，新建默认 natural_month。 */
  rent_scheme?: RentScheme;
  /** 三种方案金额（元，非负，服务端保留两位小数）；省略保持原值。 */
  monthly_rent?: number;
  daily_rent?: number;
  annual_rent?: number;
}

// ---------- 合同 ----------

/** ContractAssetInput：写入面的资产关联（S2）。只收 asset_id；租金快照
 * 与金额由服务端从资产档案读取，客户端无法伪造。 */
export interface ContractAssetInput {
  asset_id: string;
}

/** ContractInput：保存合同；编号留空时由服务端分配。 */
export interface ContractInput {
  id?: string;
  contract_no?: string;
  year: number;
  title: string;
  party_a_id?: string;
  party_b_id?: string;
  /** 租赁资产档案 id（第一件资产的兼容镜像；留空的历史合同保持原值）。 */
  asset_id?: string;
  /** 合同资产关联：省略保持原关联；[] 清空；非空按顺序替换。
   * 未声明 pricing_mode 时，新建非空自动切换为按资产自动计价（pricing_mode=assets）。 */
  assets?: ContractAssetInput[];
  /** 计价口径声明（manual / assets）：仅新建生效；续签省略时继承来源合同口径，
   * 其余省略沿用旧推断（非空 assets → assets）；更新忽略并保持已存口径。 */
  pricing_mode?: ContractPricingMode;
  /** 押金（元），非负，默认 0；不进入合同金额、应收与欠款。 */
  deposit?: number;
  /** 相对方名称；用于无档案时的提示。 */
  party_b?: string;
  status?: ContractStatus;
  signed_on?: string;
  lease_start?: string;
  lease_end?: string;
  /** 状态为 terminated 时必填；离开该状态时后端清空。 */
  terminated_on?: string;
  termination_reason?: TerminationReason;
  termination_note?: string;
  /** 续签起租日早于原合同到期日时，确认后置 true 重新保存。 */
  renewal_termination_confirm?: boolean;
  amount?: number;
  template_id?: string;
  /** 仅新建时生效的续签来源。 */
  source_contract_id?: string;
  data?: Record<string, unknown>;
  /** 允许依据 party_b 名称自动建档。 */
  create_party?: boolean;
}

/** POST /contracts/price-preview：合同表单的计价预览请求（S2.9）。 */
export interface ContractPricePreviewInput {
  /** 草稿合同沿用已存关联并回退已存租期；已签约合同沿用快照。 */
  contract_id?: string;
  lease_start?: string;
  lease_end?: string;
  /** 提前终止结算预览：计费止于终止日（含）。 */
  terminated_on?: string;
  assets: ContractAssetInput[];
}

/** 预览的每件资产明细（展示用；金额由服务端计算）。 */
export interface ContractPricePreviewItem {
  asset_id: string;
  asset_name: string;
  rent_scheme: RentScheme;
  monthly_rent?: number;
  daily_rent?: number;
  annual_rent?: number;
  /** 完整自然月数（方案 B 日租折月恒为 0）。 */
  months: number;
  /** 残月计费天数合计（方案 B 为全部天数）。 */
  partial_days: number;
  amount: number;
  /** 可读计算明细，如「12 个月 × 3,000.00」；不参与计算。 */
  formula?: string;
}

/** POST /contracts/price-preview 的响应。 */
export interface ContractPricePreview {
  items: ContractPricePreviewItem[];
  amount: number;
  /** 非阻断提示（如资产停用、待补全租期后计算）。 */
  warnings: string[];
}

/** TerminationInput：台账「终止」动作的请求体（POST /contracts/{id}/terminate）。 */
export interface TerminationInput {
  terminated_on: string;
  reason: TerminationReason;
  note?: string;
}

/** 续签草稿（service.RenewalDraft）；只读，不落库。 */
export interface RenewalDraft {
  source: {
    id: string;
    contract_no: string;
    title: string;
    year: number;
    /** 来源合同当前状态；只有 active 才会触发续签联动。 */
    status: ContractStatus;
    lease_start?: string;
    lease_end?: string;
    /** 来源合同计价口径（服务端始终返回归一化后的值）；续签沿用该口径。 */
    pricing_mode: ContractPricingMode;
    /** 来源合同金额/押金与资产 ID 清单：只读基线，供续签差异确认。 */
    amount: number;
    deposit?: number;
    assets?: Array<{ asset_id: string }>;
  };
  input: ContractInput;
  /** 已从原合同带入的字段 key，供界面展示。 */
  reused: string[];
}

// ---------- 字段定义 ----------

/** FieldInput：新建字段的完整请求体。 */
export interface FieldInput {
  entity: FieldEntity;
  key: string;
  label: string;
  type: FieldType;
  required?: boolean;
  default_value?: string;
  options?: string[];
  /** 合同表单分组；空串表示未分组。更新时省略表示保持原值。 */
  group?: string;
  /** 资产字段的适用类型（entity=asset）：空串=全部类型，house=房产专属。 */
  applies_to?: string;
  in_ledger?: boolean;
  in_template?: boolean;
  sort_order?: number;
  note?: string;
  archived?: boolean;
}

/** 更新字段是部分更新；key 创建后不可修改。 */
export type FieldUpdateInput = Partial<Omit<FieldInput, "key">>;

// ---------- 公章 ----------

/** POST /seals：导入公章图片。 */
export interface SealImportInput {
  name: string;
  party_id?: string;
  note?: string;
  /** 图片内容的 base64（可带 data: 前缀）。 */
  file_base64: string;
}

/** PUT /seals/{id}：更新名称/所属单位/说明（空字段保持原值）。 */
export interface SealUpdateInput {
  name?: string;
  party_id?: string;
  note?: string;
}

/** POST /seals/{id}/replace：替换图片本体。 */
export interface SealReplaceInput {
  file_base64: string;
}

/** POST /seals/{id}/attach|detach 的请求体。 */
export interface SealContractsInput {
  contract_ids: string[];
}

// ---------- 模板 ----------

/** POST /templates/import：上传 .docx 或 .pdf。 */
export interface TemplateImportInput {
  /** 留空时由文件名推导。 */
  name?: string;
  file_name: string;
  /** 文件内容的 base64（可带 data: 前缀）。 */
  file_base64: string;
}

/** PUT /templates/{id}/mapping：保存标定框并生成新版本。 */
export interface TemplateMappingInput {
  placements: Placement[];
  is_active?: boolean;
  /** 字段值白底遮盖开关；省略时沿用当前版本的设置。 */
  mask_field_values?: boolean;
}

/** POST /templates/{id}/preview。 */
export interface TemplatePreviewInput {
  contract_id?: string;
  /** true 时使用内置样例数据，不读取真实合同。 */
  sample?: boolean;
}

/** POST /templates/{id}/preflight。 */
export interface TemplatePreflightInput {
  contract_id: string;
}

/** POST /templates/{id}/generate。 */
export interface TemplateGenerateInput {
  contract_id: string;
  /** 预览返回的摘要，必须回传。 */
  preview_sha256?: string;
  /** initial | regenerate；空串表示由服务端判断（存量界面即传空串）。 */
  kind?: DocumentKind | "";
  source_document_id?: string;
  allow_stale_signature?: boolean;
}

/** POST /templates/{id}/batch/preview。 */
export interface BatchPreviewInput {
  contract_ids?: string[];
  /** contract_ids 为空时按年度/状态筛选。 */
  year?: number;
  status?: ContractStatus;
  limit?: number;
  /** 额外渲染一份样例数据 PDF。 */
  sample?: boolean;
}

/** 批量生成里的单份合同。 */
export interface BatchGenerateItemInput {
  contract_id: string;
  preview_sha256?: string;
  source_document_id?: string;
}

/** POST /templates/{id}/batch/generate。 */
export interface BatchGenerateInput {
  items: BatchGenerateItemInput[];
  kind?: DocumentKind;
  allow_stale_signature?: boolean;
}

// ---------- 查询参数 ----------

export type PartiesQuery = ListQuery;

export type AssetStatusFilter = "enabled" | "disabled";

/** 资产租赁状态筛选（S3 / REQ-007 ASSETVIEW-6）：在租 / 空置。 */
export type AssetLeaseStatusFilter = LeaseStatus;

export type AssetsQuery = ListQuery & {
  status?: AssetStatusFilter;
  /** 租赁状态筛选，与启用/停用（status）叠加。 */
  lease_status?: AssetLeaseStatusFilter;
};

export type ContractsQuery = ListQuery & {
  year?: number;
  status?: ContractStatus;
  party_id?: string;
  /** 签订月份筛选（YYYY-MM），与年度/状态/关键词以 AND 叠加；空/省略为全部月份。 */
  signed_month?: string;
};

export type DocumentsQuery = ListQuery & {
  contract_id?: string;
  template_id?: string;
  batch_id?: string;
  status?: DocumentStatus;
};

export type TemplatesQuery = ListQuery & {
  kind?: TemplateKind;
};

export type SealsQuery = ListQuery & {
  party_id?: string;
};

export type FieldsQuery = {
  /** 传 "1" 时包含已归档字段（服务端只识别字符串 "1"）。 */
  archived?: "1";
  entity?: FieldEntity;
};

export type ChangeLogQuery = {
  entity?: ChangeEntity;
  entity_id?: string;
  source?: ChangeSource;
  /** 游标模式：返回该变更 id 之后的新记录，忽略其它过滤条件。 */
  after?: string;
  limit?: number;
  offset?: number;
};

/** GET /excel/ledger 的筛选参数（与合同列表一致）。 */
export type ExcelLedgerQuery = {
  year?: number;
  status?: ContractStatus;
  q?: string;
  /** 签订月份筛选（YYYY-MM），与年度/状态/关键词以 AND 叠加；空/省略为全部月份。 */
  signed_month?: string;
};

// ---------- 查询响应（少量内联包装） ----------

/** GET /contracts/years。 */
export interface ContractYearsResponse {
  years: YearCount[];
}

/** GET /fields 未指定 entity 时按实体分组返回。 */
export interface FieldsByEntityResponse {
  contract: FieldDefinition[];
  party: FieldDefinition[];
  asset: FieldDefinition[];
}

/** GET /seals/{id}/contracts。 */
export interface SealContractsResponse {
  contract_ids: string[];
}

/** POST /seals/{id}/attach。 */
export interface SealAttachResponse {
  attached: number;
}

/** POST /seals/{id}/detach。 */
export interface SealDetachResponse {
  detached: number;
}
