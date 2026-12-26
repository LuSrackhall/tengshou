// 计费规则与账单契约（issue #105 / 包 4 / REQ-001、REQ-010、REQ-011、REQ-015）。
//
// 来源（与 Go 侧逐字段核对）：
//   internal/service/billing_rules.go BillingRules / DayToMonthRules /
//                                    BillDetailLine / RuleSnapshot
//   internal/service/bills.go         BillingRulesView / ContractBillingView /
//                                    BillingRulesInput / GenerateBillsInput /
//                                    BillView / BillList
//   internal/httpapi/billingapi.go    HTTP 路由、错误码与金额只读约束
//
// 字段名与 Go JSON tag 完全一致；omitempty 的字段在这里是可选属性。
// 金额一律为整数分（number），账单金额由服务端计费引擎计算，前端不可手改。

/** 计费单位：month=月租，day=日租，night=间夜。 */
export type BillingUnit = "month" | "day" | "night";

/** 月租口径：calendar=自然月，contract=合同月。 */
export type BillingMonthBasis = "calendar" | "contract";

/** 不足整月折算分母：actual=当月实际天数，30=固定 30 天。 */
export type ProrateDenominator = "actual" | "30";

/** 退租日边界：head_only=退租当日不计（算头不算尾），head_tail=退租当日计。 */
export type BillingBoundary = "head_only" | "head_tail";

/** 规则来源：global=全局默认（或内置默认），contract=合同级覆盖，builtin=未保存全局默认。 */
export type BillingRuleSource = "global" | "contract" | "builtin";

/**
 * rate_cents 预填来源：contract_field=合同级租金字段命中（精确）；
 * assets_monthly=资产签约月租合计（精确）；assets_estimated=含年租平摊月均
 * （估算/合计口径）；assets_unconvertible=有资产签约快照但无法折算为单一固定月租。
 */
export type BillingPrefillState =
  | "contract_field"
  | "assets_monthly"
  | "assets_estimated"
  | "assets_unconvertible";

/** 账单状态：generated=已生成（有效），voided=已作废。 */
export type BillStatus = "generated" | "voided";

/** 账单生成方式：whole=整段一张，monthly=按月批量。 */
export type GenerateBillsMode = "whole" | "monthly";

/** 日租/间夜转月租配置：开启后先按 month_days 天折整月、余数按日/间夜计。 */
export interface DayToMonthRules {
  enabled: boolean;
  month_days: number;
}

/** 7 项计费规则与默认单价（service.BillingRules）。 */
export interface BillingRules {
  unit: BillingUnit;
  month_basis: BillingMonthBasis;
  prorate_denominator: ProrateDenominator;
  boundary: BillingBoundary;
  day_to_month: DayToMonthRules;
  termination_prorate: boolean;
  /** 单价（整数分）；>0 为有效计费单价。 */
  rate_cents: number;
}

/** 规则部分覆盖（service.BillingRulesInput 的 JSON 形态，支持嵌套或平铺日转月字段）。 */
export interface BillingRulesInput {
  unit?: BillingUnit;
  month_basis?: BillingMonthBasis;
  prorate_denominator?: ProrateDenominator;
  boundary?: BillingBoundary;
  day_to_month?: Partial<DayToMonthRules>;
  day_to_month_enabled?: boolean;
  month_days?: number;
  termination_prorate?: boolean;
  rate_cents?: number;
}

/** GET/PUT /settings/billing-rules 响应（service.BillingRulesView）。 */
export interface BillingRulesView {
  rules: BillingRules;
  source: BillingRuleSource | string;
}

/** GET/PUT /contracts/{id}/billing 响应（service.ContractBillingView）。 */
export interface ContractBillingView {
  contract_id: string;
  rules: BillingRules;
  source: BillingRuleSource | string;
  /** REQ-014 从合同字段识别出的建议单价（整数分）；未识别到为 0。 */
  prefill_cents: number;
  prefill_found: boolean;
  /** 预填来源与口径（omitempty，无来源时省略；旧响应无此字段）。 */
  prefill_state?: BillingPrefillState;
  updated_at?: string;
}

/**
 * 账单明细行（service.BillDetailLine）：规则行、整月部分、折算部分、
 * 末期尾差调整等逐行计算过程；amount_cents 为该行金额（分）。
 */
export interface BillDetailLine {
  /** 如 rule / month / prorate / tail_adjustment 等；具体取值由引擎按规则输出。 */
  kind: string;
  label: string;
  days?: number;
  denominator?: number;
  rate_cents?: number;
  amount_cents: number;
}

/** 生成时冻结的规则快照（service.RuleSnapshot）：后续改规则不影响已生成账单。 */
export interface RuleSnapshot {
  rules: BillingRules;
  source: string;
  period_start: string;
  period_end: string;
  lines: BillDetailLine[];
  total_cents: number;
}

/** 单张账单（service.BillView）：detail 与 rule_snapshot 已解析为结构化对象。 */
export interface Bill {
  id: string;
  contract_id: string;
  /** 账单编号 BZ-YYYY-NNNN（年度=周期起始年）。 */
  bill_no: string;
  period_index: number;
  period_start: string;
  period_end: string;
  /** 账单金额（整数分），由引擎计算，不可手改。 */
  amount_cents: number;
  detail: BillDetailLine[];
  rule_snapshot: RuleSnapshot;
  status: BillStatus;
  note: string;
  created_at: string;
  updated_at: string;
}

/** service.BillView 别名，便于按视图语义引用。 */
export type BillView = Bill;

/** 账单列表信封（service.BillList）。 */
export interface BillList {
  items: Bill[];
  total: number;
}

/**
 * POST /contracts/{id}/bills 请求体（service.GenerateBillsInput）。
 * contract_id 由路径提供；不接受 amount/amount_cents 等手工金额字段。
 */
export interface GenerateBillsInput {
  mode?: GenerateBillsMode;
  /** YYYY-MM-DD；缺省取合同起租日。 */
  start?: string;
  /** YYYY-MM-DD；缺省取合同有效最后计费日。 */
  end?: string;
  /** 显式单价（整数分，>0）；未传时先取有效规则再尝试 REQ-014 预填。 */
  rate_cents?: number;
  rules?: Record<string, unknown>;
  rule_overrides?: Record<string, unknown>;
  /** 生成同时把本次有效规则持久化为合同级覆盖。 */
  persist_rules?: boolean;
  save_contract_override?: boolean;
  note?: string;
}

/** GET /contracts/{id}/bills 查询参数。 */
export interface ListBillsQuery {
  /** 默认包含作废（传 "1" 或省略）；传 "0" 只返回未作废账单。 */
  include_voided?: "1" | "0";
}

/** 单账单响应包装（GET /bills/{id} 与 POST /bills/{id}/void）。 */
export type BillResponse = import("./common").ItemResponse<Bill>;
