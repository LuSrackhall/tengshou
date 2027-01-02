<script setup lang="ts">
// 字段管理（阶段 1 迁移）：实体切换、归档过滤、字段台账表格与归档/恢复/删除。
// 结构与 app.js renderFields 的输出一致（toolbar / segmented / summary /
// data-table / actions 类名不变），数据走 frontend/src/api 的 typed 端点；
// 「键」列默认隐藏，由工具栏「显示字段键」开关即时控制（第 2 列，不持久化）。
//
// 删除只移除字段定义：已录入的历史值留在 data 中，之后用同键重建字段会
// 再次看到旧值（确认文案里写明）。内置（系统）字段不能删除。
//
// 跨域联动：字段由本组件自取，合同表单与模板标定等域各自通过 typed 端点
// 读取当前字段；本域写操作后调用 refreshAfterWrite()，经 bridge/app.ts 派发
// tengshou:data-changed，档案等已迁移域据此立即刷新。
// 外部写入（MCP/curl）经 shell/realtime.ts 的 SSE/轮询后同样派发该事件，
// 本组件重取。
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import {
  archiveField as archiveFieldRequest,
  deleteField as deleteFieldRequest,
  listFields,
  updateField,
} from "../../api/endpoints";
import type { FieldDefinition, FieldEntity, FieldsByEntityResponse } from "../../api/types";
import {
  errorMessage,
  refreshAfterWrite,
  subscribeDataChanged,
  toast,
} from "../../bridge/app";
import FieldFormModal from "./FieldFormModal.vue";
import {
  FIELD_TYPE_LABELS,
  appliesToLabel,
  entityLabel,
  isArchiveRequired,
  isSystemRequired,
} from "./labels";
import { currentTab, fieldsInitialEntity } from "../../shell/tabs";

const fieldsByEntity = ref<FieldsByEntityResponse>({ contract: [], party: [], asset: [] });
const entity = ref<FieldEntity>("contract");
const showArchived = ref(false);
// 「键」列默认隐藏：字段键是给模板/agent 用的机器标识，普通用户不需要看。
// 每次进入页面默认关闭，不做持久化。
const showKeys = ref(false);
const loaded = ref(false);
const formOpen = ref(false);
const editingField = ref<FieldDefinition | null>(null);

let loadSeq = 0;
let reloadTimer: ReturnType<typeof setTimeout> | undefined;
let unsubscribe: (() => void) | null = null;

const visibleFields = computed(() =>
  fieldsByEntity.value[entity.value].filter(
    (field) => showArchived.value || !field.archived,
  ),
);

/** 同实体全部字段键（含已归档），新建字段时供自动生成避让冲突。 */
const existingKeys = computed(() =>
  fieldsByEntity.value[entity.value].map((field) => field.key),
);

// 资产字段没有台账列与模板占位，资产实体不展示这两列；多一列「适用类型」
// 说明字段适用于哪些资产类型。
const showsLedgerColumns = computed(() => entity.value !== "asset");
const showsAppliesTo = computed(() => entity.value === "asset");
const columnCount = computed(() => {
  let count = 9; // 名称 类型 必填 默认值 台账 模板 排序 说明 操作
  if (showKeys.value) {
    count += 1;
  }
  if (!showsLedgerColumns.value) {
    count -= 2;
  }
  if (showsAppliesTo.value) {
    count += 1;
  }
  return count;
});

// 与 app.js renderFields 的 fieldSummary 文案一致（已归档计数只按过滤后的
// 列表统计：未勾选「显示已归档」时不追加已归档后缀）。
const summary = computed(() => {
  const visible = visibleFields.value;
  const active = visible.filter((field) => !field.archived).length;
  const archived = visible.filter((field) => field.archived).length;
  return (
    `${entityLabel(entity.value)}字段 ${active} 个` +
    (archived ? ` · 已归档 ${archived} 个` : "")
  );
});

async function fetchData(): Promise<void> {
  const seq = ++loadSeq;
  try {
    const data = await listFields({ archived: "1" });
    if (seq !== loadSeq) {
      return;
    }
    fieldsByEntity.value = {
      contract: data.contract ?? [],
      party: data.party ?? [],
      asset: data.asset ?? [],
    };
    loaded.value = true;
  } catch (error) {
    if (seq !== loadSeq) {
      return;
    }
    loaded.value = true;
    toast(errorMessage(error), true);
  }
}

function scheduleFetch(delay: number): void {
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
  }
  reloadTimer = setTimeout(() => {
    reloadTimer = undefined;
    void fetchData();
  }, delay);
}

function openCreate(): void {
  editingField.value = null;
  formOpen.value = true;
}

function openEdit(field: FieldDefinition): void {
  editingField.value = field;
  formOpen.value = true;
}

function closeForm(): void {
  formOpen.value = false;
}

async function restore(field: FieldDefinition): Promise<void> {
  try {
    await updateField(field.id, { archived: false });
    toast("字段已恢复");
    await refreshAfterWrite();
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

async function archive(field: FieldDefinition): Promise<void> {
  if (
    !window.confirm(
      `确定归档字段「${field.label}」吗？字段会从录入和 Excel 中隐藏，已录数据保留。`,
    )
  ) {
    return;
  }
  try {
    await archiveFieldRequest(field.id);
    toast("字段已归档");
    await refreshAfterWrite();
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

async function remove(field: FieldDefinition): Promise<void> {
  if (
    !window.confirm(
      `确定删除字段「${field.label}」吗？只删除字段定义，已录入的历史值保留；` +
        "以后新建同键字段会再次看到旧值。系统字段不能删除。",
    )
  ) {
    return;
  }
  try {
    await deleteFieldRequest(field.id);
    toast("字段已删除，历史值保留");
    await refreshAfterWrite();
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

// 每次进入「字段」页都回到默认隐藏（不做持久化）；页内切换实体不重置。
watch(currentTab, (tab) => {
  if (tab === "fields") {
    showKeys.value = false;
  }
});

// 「字段」页签预定位（来自 switchTab("fields", { entity })）：进入字段页时
// 一次性消费并立即清空，避免残留影响下一次从顶栏默认入口进入。
watch(fieldsInitialEntity, (target) => {
  if (!target) {
    return;
  }
  entity.value = target;
  fieldsInitialEntity.value = null;
});

onMounted(() => {
  void fetchData();
  unsubscribe = subscribeDataChanged((detail) => {
    const entities = detail.entities;
    if (entities.length === 0 || entities.includes("field")) {
      scheduleFetch(150);
    }
  });
});

onBeforeUnmount(() => {
  unsubscribe?.();
  unsubscribe = null;
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
    reloadTimer = undefined;
  }
});
</script>

<template>
  <div class="toolbar">
    <div class="segmented">
      <button
        type="button"
        id="fieldEntityContractTab"
        :class="{ active: entity === 'contract' }"
        @click="entity = 'contract'"
      >合同字段</button>
      <button
        type="button"
        id="fieldEntityPartyTab"
        :class="{ active: entity === 'party' }"
        @click="entity = 'party'"
      >相对方字段</button>
      <button
        type="button"
        id="fieldEntityAssetTab"
        :class="{ active: entity === 'asset' }"
        @click="entity = 'asset'"
      >资产字段</button>
    </div>
    <label class="inline">
      <input v-model="showArchived" type="checkbox"> 显示已归档
    </label>
    <label class="inline">
      <input v-model="showKeys" type="checkbox"> 显示字段键
    </label>
    <span class="spacer"></span>
    <button type="button" class="primary" @click="openCreate">新建字段</button>
  </div>
  <p class="hint">字段是您自己的：新增后立刻可用于录入表单、Excel 导入导出与模板占位符，无需重启或更新软件。旧数据始终保留。</p>
  <div class="summary">{{ loaded ? summary : "" }}</div>
  <div class="table-wrap">
    <table class="data-table">
      <template v-if="loaded">
        <thead>
          <tr>
            <th>名称</th>
            <th v-if="showKeys">键</th>
            <th>类型</th>
            <th v-if="showsAppliesTo">适用类型</th>
            <th>必填</th>
            <th>默认值</th>
            <th v-if="showsLedgerColumns">台账</th>
            <th v-if="showsLedgerColumns">模板</th>
            <th>排序</th>
            <th>说明</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="field in visibleFields"
            :key="field.id"
            :data-id="field.id"
            :class="{ 'archived-row': field.archived }"
            @click="openEdit(field)"
          >
            <td>
              {{ field.label }}{{ field.built_in ? " " : ""
              }}<span v-if="field.built_in" class="badge">系统字段·锁定</span>{{
                field.archived ? " " : ""
              }}<span v-if="field.archived" class="badge archived">已归档</span>
            </td>
            <td v-if="showKeys" class="mono">{{ field.key }}</td>
            <td>{{ FIELD_TYPE_LABELS[field.type] ?? field.type }}</td>
            <td v-if="showsAppliesTo">{{ appliesToLabel(field.applies_to) }}</td>
            <td>
              <template v-if="isSystemRequired(field)">
                是 <span class="badge">系统必填·不可取消</span>
              </template>
              <template v-else>
                {{ field.required ? "是" : "否" }}
                <span v-if="isArchiveRequired(field)" class="badge">新建档案必填</span>
              </template>
            </td>
            <td>{{ field.default_value || "—" }}</td>
            <td v-if="showsLedgerColumns">{{ field.in_ledger ? "是" : "否" }}</td>
            <td v-if="showsLedgerColumns">{{ field.in_template ? "是" : "否" }}</td>
            <td class="row-num">{{ field.sort_order }}</td>
            <td class="wrap">{{ field.note || "" }}</td>
            <td>
              <div class="actions">
                <button type="button" @click.stop="openEdit(field)">编辑</button>
                <button
                  v-if="!field.built_in && !field.archived"
                  type="button"
                  class="danger"
                  @click.stop="archive(field)"
                >归档</button>
                <button
                  v-if="!field.built_in && field.archived"
                  type="button"
                  @click.stop="restore(field)"
                >恢复</button>
                <button
                  v-if="!field.built_in"
                  type="button"
                  class="danger"
                  @click.stop="remove(field)"
                >删除</button>
              </div>
            </td>
          </tr>
          <tr v-if="!visibleFields.length">
            <td class="empty" :colspan="columnCount">还没有字段。</td>
          </tr>
        </tbody>
      </template>
    </table>
  </div>
  <FieldFormModal
    v-if="formOpen"
    :key="editingField?.id ?? 'new'"
    :field="editingField"
    :entity="entity"
    :existing-keys="existingKeys"
    @close="closeForm"
  />
</template>
