// 台账核心实体契约：相对方、合同、字段定义、公章、模板。
//
// 来源（与 Go 侧逐字段核对）：
//   internal/model/model.go      Party / Contract / FieldDefinition / Seal /
//                                Placement / Template / TemplateUsage / ContractDetail
//   internal/httpapi/appapi.go   GET /parties/{id}、GET /contracts/{id} 的返回包装
//
// 字段名与 Go JSON tag 完全一致；omitempty 的字段在这里是可选属性。

import type { ISODateTime } from "./common";
import type { Asset, RentScheme } from "./assets";
import type { OutputDocument, Signature } from "./documents";
import type { PaymentSummary, PaymentView } from "./payments";

// ---------- 相对方 ----------

export type PartyKind = "person" | "organization";

/** 证件类型：内置枚举（对应 Go model.PartyDoc* 常量）。 */
export type PartyDocType =
  | "id_card"
  | "credit_code"
  | "passport"
  | "hk_mo_permit"
  | "tw_permit"
  | "residence_permit"
  | "military_id"
  | "other";

/** 主体的一张带类型证件；每主体至多一条 primary。 */
export interface PartyDocument {
  id: string;
  type: PartyDocType;
  number: string;
  primary: boolean;
}

export interface Party {
  id: string;
  kind: PartyKind;
  name: string;
  /** 主证件号码的派生列（证件列表中 primary 的号码）；旧调用方兼容用。 */
  id_number?: string;
  /** 带类型证件列表（居民身份证 / 统一社会信用代码 / …）。 */
  documents?: PartyDocument[];
  /** 单位负责人：指向 kind=person 的档案；个人档案为空。 */
  rep_party_id?: string;
  /** 本方档案（我方主体，通常作为合同甲方）；存量档案迁移后为 false。 */
  is_self?: boolean;
  /** 用户自定义字段的值，键为字段定义的 key（电话、地址、备注等普通字段也在这里）。 */
  data: Record<string, unknown>;
  /** v0.2 档案升级：证件照（压缩后的 JPG）相对数据目录的路径与摘要。 */
  id_front_path?: string;
  id_front_sha256?: string;
  id_back_path?: string;
  id_back_sha256?: string;
  /** 档案级签名资产 id；一次采集后可直接套印到后续合同（档案复用）。 */
  signature_id?: string;
  /** 档案级公章（企业公章）资产 id（seal_assets）；合同模板按档案取用。 */
  seal_asset_id?: string;
  /** 档案公章来源：lan_enroll / app_upload。 */
  seal_source?: string;
  /** 档案级签名章（私章）图片资产 id（signature_assets），可替代手写签名。 */
  signature_seal_id?: string;
  /** 档案签名章来源：lan_enroll / app_upload。 */
  signature_seal_source?: string;
  created_at: ISODateTime;
  updated_at: ISODateTime;
}

/** 证件照面别（对应 Go model.PartyPhotoFront / PartyPhotoBack）。 */
export type PartyPhotoSide = "front" | "back";

// ---------- 合同 ----------

export type ContractStatus = "draft" | "active" | "terminated" | "archived";

/** 终止原因（service 存储值）。renewal 由续签联动写入。 */
export type TerminationReason = "early" | "void" | "other" | "renewal";

/** 只读到期提醒：30 天内到期 / 已到期未续签；不影响状态与房产占用。 */
export type ContractExpiryState = "expiring" | "expired";

/** 计价方式（S2 / REQ-003）：manual 手工金额（存量合同），assets 按资产自动计价。 */
export type ContractPricingMode = "manual" | "assets";

/**
 * 合同→资产关联快照（model.ContractAsset，S2）：签约时的租金快照与本次
 * 租期的全额应收。asset 仅在详情读取时填充（列表可能为空）。
 */
export interface ContractAsset {
  asset_id: string;
  /** 选择顺序（台账/表单按 position 排序）。 */
  position: number;
  rent_scheme: RentScheme;
  monthly_rent?: number;
  daily_rent?: number;
  annual_rent?: number;
  /** 该资产在本次租期内的全额应收（快照）。 */
  amount?: number;
  asset?: Asset;
  /** 只读展示字段：仅 app 列表读取时由服务端填充（omitempty），不持久化。 */
  asset_name?: string;
  months?: number;
  partial_days?: number;
  formula?: string;
}

export interface Contract {
  id: string;
  contract_no: string;
  year: number;
  title: string;
  template_id?: string;
  party_a_id?: string;
  party_b_id?: string;
  /** 租赁资产档案 id；v0.2 之前的历史合同可为空；多资产合同为第一件资产的镜像。 */
  asset_id?: string;
  /** 合同资产关联快照（S2）；列表接口可能不加载。 */
  assets?: ContractAsset[];
  /** 计价方式（S2）：省略按 manual 处理（存量合同）。 */
  pricing_mode?: ContractPricingMode;
  /** 押金（元）；不进入合同金额与应收。 */
  deposit?: number;
  /** 提前终止结算应收；省略表示未结算或手工合同。 */
  termination_receivable?: number;
  status: ContractStatus;
  /** 日期均为 YYYY-MM-DD。 */
  signed_on?: string;
  /** 租赁起止日；驱动房产占用（合同类型等普通字段在 data 中）。 */
  lease_start?: string;
  lease_end?: string;
  /** 终止信息；仅在 status 为 terminated 时有值。 */
  terminated_on?: string;
  termination_reason?: TerminationReason;
  termination_note?: string;
  /** 后端按租期到期日派生，只读。 */
  expiry_state?: ContractExpiryState;
  /**
   * 只读剩余天数（REQ-006 COUNT-1）：仅生效合同且填写了租赁到期日时存在；
   * = 到期日 − 今天（今天到期为 0，已过期为负数），逐日递减。终止/归档
   * 合同与无到期日的合同不带该字段。
   */
  days_remaining?: number;
  amount: number;
  /** 用户自定义字段的值，键为字段定义的 key。 */
  data: Record<string, unknown>;
  /** 续签草稿指向被续签的合同。 */
  source_contract_id?: string;
  created_at: ISODateTime;
  updated_at: ISODateTime;
}

/** 合同详情（model.ContractDetail）：合同 + 关联档案/模板/签名/公章/输出。 */
export interface ContractDetail {
  contract: Contract;
  party_a?: Party;
  party_b?: Party;
  /** 租赁资产档案（第一件关联资产；历史合同为空）。 */
  asset?: Asset;
  /** 按 position 排序的完整资产档案列表（多资产合同，S2）。 */
  assets?: Asset[];
  template?: Template;
  signatures: Signature[];
  seals: Seal[];
  documents: OutputDocument[];
  /** 收款摘要（S4/S5，随详情返回）：合同应收/到期应收/已收/欠款/预收/应退/押金已收与收款状态。 */
  payment_summary: PaymentSummary;
  /** 该合同的收据列表（最新在前，含作废）；可能为 null，展示用 ?? [] 兜底。 */
  payments: PaymentView[];
}

// ---------- 字段定义 ----------

export type FieldEntity = "contract" | "party" | "asset";

export type FieldType =
  | "text"
  | "longtext"
  | "number"
  | "money"
  | "date"
  | "select"
  | "bool"
  | "image"
  | "party"
  | "status";

export interface FieldDefinition {
  id: string;
  entity: FieldEntity;
  key: string;
  label: string;
  type: FieldType;
  required: boolean;
  default_value?: string;
  options?: string[];
  /** 合同表单分组；空/缺省表示未分组（按「其他约定」渲染）。内置字段由界面固定归组。 */
  group?: string;
  /** 资产字段的适用类型（entity=asset）：空/缺省=全部类型，house=房产专属。 */
  applies_to?: string;
  in_ledger: boolean;
  in_template: boolean;
  built_in: boolean;
  archived: boolean;
  sort_order: number;
  note?: string;
  created_at: ISODateTime;
  updated_at: ISODateTime;
}

// ---------- 公章 ----------

export interface Seal {
  id: string;
  party_id?: string;
  name: string;
  /** 相对数据目录的图片路径；图片本体不进数据库。 */
  asset_path: string;
  sha256: string;
  mime: string;
  width_px: number;
  height_px: number;
  note?: string;
  contract_count: number;
  created_at: ISODateTime;
  updated_at: ISODateTime;
}

// ---------- 模板 ----------

export type TemplateKind = "html" | "pdf";
export type PlacementType = "field" | "signature" | "seal";
export type PlacementParty = "party_a" | "party_b";
export type SealMode = "contract" | "seal";

/** PDF 模板上的一个标定框；坐标为 PDF 点，从页面左上角起算。 */
export interface Placement {
  id: string;
  /** 1 起的页码。 */
  page: number;
  x: number;
  y: number;
  w: number;
  h: number;
  type: PlacementType;
  /** 字段绑定的值键，如 contract.contract_no / party_b.name。 */
  field?: string;
  party?: PlacementParty;
  seal_mode?: SealMode;
  seal_id?: string;
  /** 0 表示默认字号（10.5pt）。 */
  font_size?: number;
  /** left（默认）/ center / right。 */
  align?: string;
}

export interface Template {
  id: string;
  name: string;
  version: number;
  kind?: TemplateKind;
  html?: string;
  variables: string[];
  is_active: boolean;
  /** 原始 .docx 资产路径（相对数据目录）。 */
  source_path?: string;
  /** 转换后的模板 PDF 资产路径（相对数据目录）。 */
  pdf_path?: string;
  page_count?: number;
  /** word | libreoffice。 */
  converter?: string;
  source_sha256?: string;
  pdf_sha256?: string;
  placements?: Placement[];
  /** 字段值白底遮盖：套印文字前先在标定框内铺白，遮住模板里的【】占位符。 */
  mask_field_values?: boolean;
  created_at: ISODateTime;
  updated_at: ISODateTime;
}

/** 模板家族的使用范围（model.TemplateUsage）。 */
export interface TemplateUsage {
  template_id: string;
  name: string;
  version: number;
  latest_version: number;
  family_versions: number;
  version_contracts: number;
  family_contracts: number;
  other_version_contracts: number;
  documents: number;
}
