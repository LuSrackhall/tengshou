// 收款与收据契约（S4 / REQ-008）。
//
// 来源（与 Go 侧逐字段核对）：
//   internal/model/payments.go   Payment / PaymentView / PaymentSummary /
//                                PaymentFilter
//   internal/service/payments.go PaymentInput / PaymentMethods
//   internal/service/contract_lifecycle.go TerminationSettlement
//
// 字段名与 Go JSON tag 完全一致；omitempty 的字段在这里是可选属性。

import type { ISODateTime, List } from "./common";

/** 收款方向：in=收款，out=退款。 */
export type PaymentDirection = "in" | "out";

/** 收款科目：租金 / 押金 / 其他。合同收款状态只统计租金净额，押金单独统计。 */
export type PaymentCategory = "rent" | "deposit" | "other";

/**
 * 合同收款状态（服务端派生）：未收 / 部分收 / 已收齐（应收=0 视为无需收款）/
 * 多收应退。
 */
export type PaymentState = "unpaid" | "partial" | "paid" | "overpaid";

/** 可选收款方式（service.PaymentMethods）；空串表示未填写（选填）。 */
export const PAYMENT_METHODS = [
  "现金",
  "微信",
  "支付宝",
  "银行转账",
  "其他",
] as const;

export type PaymentMethod = (typeof PAYMENT_METHODS)[number];

/**
 * 一张收据：收款（direction=in）或退款（direction=out）。收据号由服务端按
 * 本册连续编号分配，永不重用；收据不可编辑，只能作废后重开。
 */
export interface Payment {
  id: string;
  contract_id: string;
  /** 收据号，如 SJ-01-000001（前缀-本册-6 位序号）。 */
  receipt_no: string;
  direction: PaymentDirection;
  category: PaymentCategory;
  /** 收款日期 YYYY-MM-DD。 */
  paid_on: string;
  amount: number;
  method?: PaymentMethod | string;
  note?: string;
  /** 退款关联的原收款收据 id。 */
  related_payment_id?: string;
  voided: boolean;
  voided_at?: string;
  void_note?: string;
  created_at: ISODateTime;
  updated_at: ISODateTime;
}

/** 收据 + 打印所需合同号与收发双方名称（model.PaymentView）。 */
export interface PaymentView extends Payment {
  contract_no: string;
  party_a_name?: string;
  party_b_name?: string;
  /** 已作废收据为「作废」，便于三联每联直接显示。 */
  voided_label?: string;
}

/** 收款列表信封：分页字段 + 全量筛选结果的金额合计（model.PaymentList）。 */
export interface PaymentList extends List<PaymentView> {
  /** 筛选结果金额合计（收款 − 退款，排除作废；不受分页影响）。 */
  amount_total: number;
}

/** 合同收款摘要（model.PaymentSummary）：金额均为净额（收款 − 退款，不含作废）。 */
export interface PaymentSummary {
  /** 合同应收：合同金额，或已终止合同的结算应收。 */
  receivable: number;
  /** 到期应收：截至今日按自然月期初到期的应收；手工与历史合同等于合同应收。 */
  due_receivable: number;
  /** 租金净收（不含押金）；驱动欠款/预收/应退与状态。 */
  rent_received: number;
  /** 押金净收（单独统计，不并入应收）。 */
  deposit_received: number;
  /** 欠款 = max(0, 到期应收 − 租金净收)；未来未到期租金不计入。 */
  outstanding: number;
  /** 预收 = 租金净收超过到期应收但未超过合同应收的部分；多收应退时预收为 0。 */
  prepaid: number;
  /** 应退 = max(0, 租金净收 − 合同应收)。 */
  overpaid: number;
  state: PaymentState;
}

/** 记一笔收款 / 退款（service.PaymentInput）。收据号由服务端分配。 */
export interface PaymentInput {
  contract_id: string;
  direction: PaymentDirection;
  category: PaymentCategory;
  paid_on: string;
  amount: number;
  method?: string;
  note?: string;
  /** 仅退款（direction=out）必填：被退的原收款收据 id。 */
  related_payment_id?: string;
}

/** 收款列表查询（model.PaymentFilter 的 HTTP 形态）。 */
export interface PaymentQuery {
  contract_id?: string;
  category?: PaymentCategory;
  direction?: PaymentDirection;
  /** paid_on 下限/上限（含），YYYY-MM-DD。 */
  date_from?: string;
  date_to?: string;
  /** 关键词：收据号 / 合同号 / 租户名。 */
  q?: string;
  /** 传 "1" 时包含作废收据。 */
  include_voided?: "1";
  limit?: number;
  offset?: number;
}

/** 终止结算预览（service.TerminationSettlement，PAY-7）。 */
export interface SettlementPreview {
  contract_id: string;
  contract_no: string;
  pricing_mode?: string;
  terminated_on: string;
  /** 全租期合同金额。 */
  contract_amount: number;
  /** 截至终止日（含当天）的应收。 */
  receivable: number;
  /** 租金净收。 */
  received: number;
  /** 应补缴。 */
  outstanding: number;
  /** 应退。 */
  refund_due: number;
  /** 押金已收（参考，不并入应收）。 */
  deposit_received: number;
  /** 双方两清（应补缴与应退都为 0）。 */
  settled: boolean;
}
