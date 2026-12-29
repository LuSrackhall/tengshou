// 外壳/各域共用的 window 事件契约（迁移期 app.js 派发的事件保持不变）。
//
// app.js 退役后由 shell/realtime.ts、shell/tabs.ts 与 bridge/app.ts 派发：
//   tengshou:change       一条变更（detail 是变更记录的紧凑子集）
//   tengshou:data-changed 需要重取的实体列表（detail.entities，空数组表示全部）
//   tengshou:tab-change   主 tab 切换（detail.tab）
//   tengshou:locate-entity 全局搜索结果定位（detail.kind / detail.id）
//   tengshou:open-*       跨域打开表单/对话框的最小桥
//   tengshou:open-party-form 设置页 → 档案表单（选择/修改本单位）

export const DATA_CHANGED_EVENT = "tengshou:data-changed";
export const CHANGE_EVENT = "tengshou:change";
export const TAB_CHANGE_EVENT = "tengshou:tab-change";
export const LOCATE_ENTITY_EVENT = "tengshou:locate-entity";
export const OPEN_CONTRACT_FORM_EVENT = "tengshou:open-contract-form";
export const OPEN_NEW_PAYMENT_FORM_EVENT = "tengshou:open-new-payment-form";
export const OPEN_BATCH_GENERATE_EVENT = "tengshou:open-batch-generate";
export const OPEN_TEMPLATE_EDITOR_EVENT = "tengshou:open-template-editor";
export const OPEN_TEMPLATE_IMPORT_EVENT = "tengshou:open-template-import";
export const OPEN_EXCEL_IMPORT_EVENT = "tengshou:open-excel-import";
export const OPEN_PARTY_FORM_EVENT = "tengshou:open-party-form";

export interface DataChangedDetail {
  entities: string[];
}

export type LocateEntityKind = "party" | "asset" | "contract";

export interface LocateEntityDetail {
  kind: LocateEntityKind;
  id: string;
}

/** 通知目标视图定位并高亮全局搜索选中的实体。 */
export function requestLocateEntity(detail: LocateEntityDetail): void {
  window.dispatchEvent(
    new CustomEvent<LocateEntityDetail>(LOCATE_ENTITY_EVENT, { detail }),
  );
}

/** 通知各 Vue 域重取自己的数据（等价于迁移前 app.js notifyDataChanged）。 */
export function notifyDataChanged(entities: string[]): void {
  window.dispatchEvent(
    new CustomEvent<DataChangedDetail>(DATA_CHANGED_EVENT, {
      detail: { entities },
    }),
  );
}
