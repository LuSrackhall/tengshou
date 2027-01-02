<script setup lang="ts">
// 合同台账表格（从 ContractsView 拆出以守住单文件行数上限）：动态字段列、
// 状态徽标与到期提醒徽标、行操作（生成 PDF / 扫码签名 / 编辑 / 终止 / 删除）
// 以及批量勾选。数据与操作全部由父组件传入/承接。
import { computed } from "vue";
import type { Contract, FieldDefinition, Party } from "../../api/types";
import ContractCrossYearNotice from "./ContractCrossYearNotice.vue";
import { contractFieldValue } from "./format";
import { contractAmountSource } from "./sourceHints";

const props = defineProps<{
  contracts: Contract[];
  fields: FieldDefinition[];
  parties: Party[];
  selectedIds: string[];
  loaded: boolean;
  highlightedContractId?: string | null;
  searchTerm: string;
  yearFilter: string;
  statusFilterLabel: string;
  signedMonthFilter: string;
  hasAnyContracts: boolean;
}>();

const emit = defineEmits<{
  "toggle-select": [id: string];
  "toggle-all": [checked: boolean];
  edit: [contract: Contract];
  view: [contract: Contract];
  remove: [contract: Contract];
  sign: [contract: Contract];
  generate: [contract: Contract];
  terminate: [contract: Contract];
  "column-settings": [];
  "clear-search": [];
  "show-all-years": [];
  "clear-status-filter": [];
  "clear-signed-month-filter": [];
}>();

// 「当前筛选」行只渲染存在的条件，绝不出现「状态：」空值。
const filterSummary = computed(() => {
  const parts: string[] = [];
  if (props.yearFilter) {
    parts.push(`${props.yearFilter} 年度`);
  }
  if (props.statusFilterLabel) {
    parts.push(`状态：${props.statusFilterLabel}`);
  }
  if (props.signedMonthFilter) {
    parts.push(`签订月份：${props.signedMonthFilter}`);
  }
  return parts.join(" · ");
});

const visibleIds = computed(() => props.contracts.map((contract) => contract.id));
const selectedVisible = computed(
  () => visibleIds.value.filter((id) => props.selectedIds.includes(id)).length,
);
const allSelected = computed(
  () => visibleIds.value.length > 0 && selectedVisible.value === visibleIds.value.length,
);
const indeterminate = computed(
  () => selectedVisible.value > 0 && selectedVisible.value < visibleIds.value.length,
);

function isSelected(id: string): boolean {
  return props.selectedIds.includes(id);
}

function cellValue(contract: Contract, field: FieldDefinition) {
  return contractFieldValue(contract, field, props.parties);
}

function cellClass(contract: Contract, field: FieldDefinition): string {
  const value = cellValue(contract, field);
  if (value.badge) {
    // 状态列同时承载到期提醒徽标：空间紧张时允许换行，避免挤宽整张台账。
    return field.key === "status" ? "status-cell" : "";
  }
  return [
    value.mono ? "mono" : "",
    value.money ? "money" : "",
    value.wrap ? "wrap" : "",
    value.party ? "party-cell" : "",
    value.days ? `days-remaining ${value.days}` : "",
  ]
    .filter(Boolean)
    .join(" ");
}

function expiryLabel(contract: Contract): string {
  return contract.expiry_state === "expired" ? "已到期未续签" : "即将到期";
}

function amountAutoTitle(contract: Contract): string {
  return contractAmountSource(contract) || "金额由资产租金自动计算";
}

function onToggleAll(event: Event): void {
  emit("toggle-all", (event.target as HTMLInputElement).checked);
}

function onToggleSelect(id: string): void {
  emit("toggle-select", id);
}
</script>

<template>
  <ContractCrossYearNotice
    v-if="loaded && contracts.length > 0 && searchTerm && yearFilter"
    :year-filter="yearFilter"
    @show-all-years="emit('show-all-years')"
  />
  <div class="table-wrap">
    <table id="contractTable" class="data-table">
      <template v-if="loaded">
        <tbody v-if="!fields.length">
          <tr><td class="empty">没有可显示的台账列，可在「列设置」勾选列，或先在「字段」页新增字段。</td></tr>
        </tbody>
        <template v-else>
          <thead>
            <tr>
              <th class="select-col">
                <input
                  id="contractSelectAll"
                  type="checkbox"
                  title="全选当前台账合同"
                  aria-label="全选当前台账合同"
                  :checked="allSelected"
                  :indeterminate="indeterminate"
                  @change="onToggleAll"
                >
              </th>
              <th v-for="field in fields" :key="field.key">{{ field.label }}</th>
              <th>操作</th>
              <th class="ledger-columns-th">
                <button
                  type="button"
                  id="ledgerColumnsBtn"
                  class="ledger-columns-btn"
                  aria-label="列设置"
                  title="列设置"
                  @click="emit('column-settings')"
                >
                  <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
                    <path d="M6.55 3.53 L6.78 1.11 L9.22 1.11 L9.45 3.53 L10.13 3.81 L12.02 2.27 L13.73 3.98 L12.19 5.87 L12.47 6.55 L14.89 6.78 L14.89 9.22 L12.47 9.45 L12.19 10.13 L13.73 12.02 L12.02 13.73 L10.13 12.19 L9.45 12.47 L9.22 14.89 L6.78 14.89 L6.55 12.47 L5.87 12.19 L3.98 13.73 L2.27 12.02 L3.81 10.13 L3.53 9.45 L1.11 9.22 L1.11 6.78 L3.53 6.55 L3.81 5.87 L2.27 3.98 L3.98 2.27 L5.87 3.81 Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round" />
                    <circle cx="8" cy="8" r="2.2" fill="none" stroke="currentColor" stroke-width="1.2" />
                  </svg>
                </button>
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="contract in contracts"
              :key="contract.id"
              :data-id="contract.id"
              :class="{ located: highlightedContractId === contract.id }"
              @click="emit('edit', contract)"
            >
              <td class="select-col">
                <input
                  type="checkbox"
                  :data-select="contract.id"
                  :checked="isSelected(contract.id)"
                  :aria-label="`选择合同 ${contract.contract_no}`"
                  @click.stop
                  @change="onToggleSelect(contract.id)"
                >
              </td>
              <td v-for="field in fields" :key="field.key" :class="cellClass(contract, field)">
                <button
                  v-if="field.key === 'contract_no'"
                  type="button"
                  class="contract-no-link"
                  data-action="view"
                  :aria-label="`查看合同 ${contract.contract_no}`"
                  @click.stop="emit('view', contract)"
                >{{ cellValue(contract, field).text }}</button>
                <span v-else-if="cellValue(contract, field).badge" class="badge" :class="cellValue(contract, field).badge">
                  {{ cellValue(contract, field).text }}
                </span>
                <template v-else>{{ cellValue(contract, field).text }}</template>
                <span
                  v-if="cellValue(contract, field).auto"
                  class="badge auto"
                  :title="amountAutoTitle(contract)"
                  :aria-label="amountAutoTitle(contract)"
                >自动</span>
                <span
                  v-if="field.key === 'status' && contract.expiry_state"
                  class="badge expiry"
                  :class="contract.expiry_state"
                >{{ expiryLabel(contract) }}</span>
              </td>
              <td>
                <div class="actions">
                  <button type="button" data-action="generate" @click.stop="emit('generate', contract)">生成 PDF</button>
                  <button type="button" data-action="sign" @click.stop="emit('sign', contract)">扫码签名</button>
                  <button type="button" data-action="edit" @click.stop="emit('edit', contract)">编辑</button>
                  <button
                    v-if="contract.status === 'active'"
                    type="button"
                    data-action="terminate"
                    @click.stop="emit('terminate', contract)"
                  >终止</button>
                  <button type="button" class="danger" data-action="delete" @click.stop="emit('remove', contract)">删除</button>
                </div>
              </td>
            </tr>
            <tr v-if="!contracts.length">
              <td
                v-if="searchTerm"
                class="empty"
                data-contract-empty="search"
                :colspan="fields.length + 3"
              >
                <div class="contract-empty-guide">
                  <p>没有找到与「{{ searchTerm }}」匹配的合同。</p>
                  <p v-if="filterSummary">当前筛选：{{ filterSummary }}</p>
                  <p v-if="yearFilter">当前仅显示 {{ yearFilter }} 年度；其他年度的合同未参与本次搜索，可切换到「全部年度」后再查。</p>
                  <div class="actions">
                    <button
                      v-if="yearFilter"
                      type="button"
                      id="contractEmptyShowAllYearsBtn"
                      @click.stop="emit('show-all-years')"
                    >切换到「全部年度」</button>
                    <button
                      type="button"
                      id="contractEmptyClearSearchBtn"
                      @click.stop="emit('clear-search')"
                    >清空搜索</button>
                  </div>
                </div>
              </td>
              <td
                v-else-if="hasAnyContracts && (yearFilter || statusFilterLabel || signedMonthFilter)"
                class="empty"
                data-contract-empty="filter"
                :colspan="fields.length + 3"
              >
                <div class="contract-empty-guide">
                  <p>没有符合当前筛选条件的合同。</p>
                  <p v-if="filterSummary">当前筛选：{{ filterSummary }}</p>
                  <div class="actions">
                    <button
                      v-if="yearFilter"
                      type="button"
                      id="contractEmptyShowAllYearsBtn"
                      @click.stop="emit('show-all-years')"
                    >切换到「全部年度」</button>
                    <button
                      v-if="statusFilterLabel"
                      type="button"
                      id="contractEmptyClearStatusBtn"
                      @click.stop="emit('clear-status-filter')"
                    >清空状态筛选</button>
                    <button
                      v-if="signedMonthFilter"
                      type="button"
                      id="contractEmptyClearSignedMonthBtn"
                      @click.stop="emit('clear-signed-month-filter')"
                    >清空签订月份筛选</button>
                  </div>
                </div>
              </td>
              <td v-else class="empty" :colspan="fields.length + 3">还没有合同。可以新建，或下载 Excel 模板填写后导入。</td>
            </tr>
          </tbody>
        </template>
      </template>
    </table>
  </div>
</template>

<style scoped>
/* 合同编号详情入口：与整行编辑解耦，保留 mono 视觉且不增加单元格宽度
   （不得触发 contract-action-layout.ts 的 scrollWidth 裁切断言）。 */
.contract-no-link {
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  font-weight: 600;
  padding: 0;
  min-height: 0;
  border-radius: 0;
  white-space: inherit;
  text-decoration: underline;
  text-decoration-color: color-mix(in srgb, var(--accent) 45%, transparent);
  text-underline-offset: 3px;
}
.contract-no-link:hover {
  color: var(--accent);
  border-color: transparent;
  background: transparent;
}
/* .data-table td 继承 white-space: nowrap，空态引导必须显式重置才能换行
   （参照 app.css 的 .perf-table td.empty 先例）。 */
.contract-empty-guide { white-space: normal; }
.contract-empty-guide p { margin: 0 0 8px; line-height: 1.7; }
.contract-empty-guide .actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
  margin-top: 12px;
}
</style>
