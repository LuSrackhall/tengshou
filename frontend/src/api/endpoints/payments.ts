// 收款与收据端点（S4）：
//
//   GET  /payments                     收款列表（合同/科目/方向/日期/关键词/含作废）
//   POST /payments                     记一笔收款或退款（收据号由服务端分配）
//   GET  /payments/{id}                单张收据（含打印所需的合同号与双方名称）
//   POST /payments/{id}/void           作废收据（号码保留）
//   GET  /contracts/{id}/settlement    终止结算预览（PAY-7）

import { encodePathSegment, get, post, type RequestOptions } from "../client";
import type {
  ItemResponse,
  PaymentInput,
  PaymentList,
  PaymentQuery,
  PaymentView,
  SettlementPreview,
} from "../types";

const enc = encodePathSegment;

/** GET /payments：收款 / 退款收据列表，最新在前。 */
export function listPayments(
  query: PaymentQuery = {},
  options: RequestOptions = {},
): Promise<PaymentList> {
  return get("/payments", { ...options, query });
}

/** POST /payments：记录收款或退款；返回新收据（含服务端分配的收据号）。 */
export function createPayment(
  input: PaymentInput,
  options: RequestOptions = {},
): Promise<ItemResponse<PaymentView>> {
  return post("/payments", input, options);
}

/** GET /payments/{id}：单张收据（收款打印）。 */
export function getPayment(
  id: string,
  options: RequestOptions = {},
): Promise<ItemResponse<PaymentView>> {
  return get(`/payments/${enc(id)}`, options);
}

/** POST /payments/{id}/void：作废收据；号码保留、不可复用。 */
export function voidPayment(
  id: string,
  note: string,
  options: RequestOptions = {},
): Promise<ItemResponse<PaymentView>> {
  return post(`/payments/${enc(id)}/void`, { note }, options);
}

/** GET /contracts/{id}/settlement：截至终止日（含当天）的结算预览。 */
export function getContractSettlement(
  contractID: string,
  terminatedOn: string,
  options: RequestOptions = {},
): Promise<SettlementPreview> {
  return get(`/contracts/${enc(contractID)}/settlement`, {
    ...options,
    query: { terminated_on: terminatedOn },
  });
}
