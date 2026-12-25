// 计费规则与账单端点（issue #105 / 包 4）：
//
//   GET  /settings/billing-rules         全局默认计费规则
//   PUT  /settings/billing-rules         保存全局默认计费规则（部分字段合并）
//   GET  /contracts/{id}/billing         合同生效计费规则与来源、rate_cents 预填
//   PUT  /contracts/{id}/billing         保存合同级计费规则覆盖（部分字段合并）
//   GET  /contracts/{id}/bills           合同账单列表（默认含已作废）
//   POST /contracts/{id}/bills           生成账单（整段 whole / 按月 monthly）
//   GET  /bills/{id}                     单张账单明细与冻结规则快照
//   POST /bills/{id}/void                作废账单（号码与快照保留，可重新生成）

import {
  encodePathSegment,
  get,
  post,
  put,
  type RequestOptions,
} from "../client";
import type {
  BillList,
  BillResponse,
  BillingRulesInput,
  BillingRulesView,
  ContractBillingView,
  GenerateBillsInput,
  ListBillsQuery,
} from "../types";

const enc = encodePathSegment;

/** GET /settings/billing-rules：全局默认计费规则。 */
export function getBillingRules(
  options: RequestOptions = {},
): Promise<BillingRulesView> {
  return get("/settings/billing-rules", options);
}

/** PUT /settings/billing-rules：保存全局默认计费规则。 */
export function updateBillingRules(
  input: BillingRulesInput,
  options: RequestOptions = {},
): Promise<BillingRulesView> {
  return put("/settings/billing-rules", input, options);
}

/** GET /contracts/{id}/billing：合同当前生效规则（含来源）与预填单价。 */
export function getContractBilling(
  contractID: string,
  options: RequestOptions = {},
): Promise<ContractBillingView> {
  return get(`/contracts/${enc(contractID)}/billing`, options);
}

/** PUT /contracts/{id}/billing：保存合同级规则覆盖。 */
export function updateContractBilling(
  contractID: string,
  input: BillingRulesInput,
  options: RequestOptions = {},
): Promise<ContractBillingView> {
  return put(`/contracts/${enc(contractID)}/billing`, input, options);
}

/** GET /contracts/{id}/bills：合同账单列表（默认含作废；include_voided="0" 过滤作废）。 */
export function listContractBills(
  contractID: string,
  query: ListBillsQuery = {},
  options: RequestOptions = {},
): Promise<BillList> {
  return get(`/contracts/${enc(contractID)}/bills`, { ...options, query });
}

/** POST /contracts/{id}/bills：生成整段或按月账单；金额由服务端引擎计算。 */
export function generateContractBills(
  contractID: string,
  input: GenerateBillsInput,
  options: RequestOptions = {},
): Promise<BillList> {
  return post(`/contracts/${enc(contractID)}/bills`, input, options);
}

/** GET /bills/{id}：单张账单详情（含明细行与冻结快照）。 */
export function getBill(
  id: string,
  options: RequestOptions = {},
): Promise<BillResponse> {
  return get(`/bills/${enc(id)}`, options);
}

/** POST /bills/{id}/void：作废账单，保留号码与快照。 */
export function voidBill(
  id: string,
  note = "",
  options: RequestOptions = {},
): Promise<BillResponse> {
  return post(`/bills/${enc(id)}/void`, { note }, options);
}
