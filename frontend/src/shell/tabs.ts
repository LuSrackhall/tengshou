// 主 tab 的共享状态与切换入口。
//
// 取代迁移前 app.js 的 switchTab：更新激活态、派发 tengshou:tab-change，
// 已迁移域据此在重新显示时刷新（例如新手引导会重跑自检与模板体检）。
// 引导步骤的深链经 bridge/app.ts 的 switchTab() 落到这里。
//
// 顶栏按 业务 / 配置 / 系统 三组分区（te-zw0vr）：data-tab id 保持不变，
// 避免既有 E2E 选择器大面积改动；新手引导不再占常驻 tab，由顶栏「帮助」
// 入口与首装自动进入打开。

import { ref } from "vue";
import type { FieldEntity } from "../api/types";
import { TAB_CHANGE_EVENT } from "./events";

export const currentTab = ref("home");

/**
 * 进入「字段」页时一次性选中的字段实体页签。
 * switchTab("fields") 未显式指定时写入默认 "contract"；切到其它 tab 清空。
 * FieldsView 消费后立即清空，避免残留影响下一次默认入口。
 */
export const fieldsInitialEntity = ref<FieldEntity | null>(null);

export interface SwitchTabOptions {
  /** 仅 tab === "fields" 时生效：进入字段页后选中的字段实体页签。 */
  entity?: FieldEntity;
}

export interface TabDefinition {
  id: string;
  label: string;
}

export interface NavGroup {
  id: "business" | "config" | "system";
  label: string;
  tabs: readonly TabDefinition[];
}

/** 顶栏分组：层级只影响展示，tab id 与切换语义不变。 */
export const NAV_GROUPS: readonly NavGroup[] = [
  {
    id: "business",
    label: "业务",
    tabs: [
      { id: "home", label: "工作台" },
      { id: "contracts", label: "合同台账" },
      { id: "dashboard", label: "履约看板" },
      { id: "payments", label: "收款" },
      { id: "parties", label: "档案" },
      { id: "assets", label: "资产档案" },
    ],
  },
  {
    id: "config",
    label: "配置",
    tabs: [
      { id: "templates", label: "模板" },
      { id: "fields", label: "字段" },
      { id: "seals", label: "公章" },
    ],
  },
  {
    id: "system",
    label: "系统",
    tabs: [
      { id: "changelog", label: "变更记录" },
      { id: "data", label: "数据安全" },
      { id: "settings", label: "设置" },
    ],
  },
];

/** 平铺的常驻 tab（按分组顺序），供文案映射与遍历使用。 */
export const TABS: readonly TabDefinition[] = NAV_GROUPS.flatMap(
  (group) => group.tabs,
);

/** 新手引导：不占常驻 tab，仅由首装自动进入、顶栏「帮助」与深链打开。 */
export const ONBOARDING_TAB: TabDefinition = {
  id: "onboarding",
  label: "新手引导",
};

export function switchTab(tab: string, options: SwitchTabOptions = {}): void {
  fieldsInitialEntity.value =
    tab === "fields" ? (options.entity ?? "contract") : null;
  currentTab.value = tab;
  window.dispatchEvent(
    new CustomEvent(TAB_CHANGE_EVENT, { detail: { tab } }),
  );
}
