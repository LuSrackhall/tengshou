<script setup lang="ts">
// 履约看板明细表（S5 / DASH-6）：每个维度一列，状态用短徽标，剩余天数一直
// 可见并按其紧急度着色（阈值来自看板设置）；整行可点击打开对应合同。
import { computed } from "vue";
import type { ContractPerformance } from "../../api/types";
import { money } from "../../ui/format";
import {
  actionStateLabel,
  actionStateTone,
  assetNamesText,
  dashboardDaysText,
  daysTone,
  leaseRangeText,
  leaseStateLabel,
  leaseStateTone,
  paymentStateLabel,
  paymentStateTone,
} from "./format";

const props = defineProps<{
  items: ContractPerformance[];
  loaded: boolean;
  threshold: number;
  hasActiveFilter: boolean;
  scopeTotal: number;
}>();

const emit = defineEmits<{
  open: [item: ContractPerformance];
  "clear-filters": [];
}>();

const unmatchedSuffix = computed(() =>
  props.scopeTotal > 0 ? `（共 ${props.scopeTotal} 份合同未匹配）` : "",
);
</script>

<template>
  <div class="table-wrap">
    <table id="dashboardTable" class="data-table perf-table">
      <template v-if="loaded">
        <thead>
          <tr>
            <th>合同编号</th>
            <th>租户</th>
            <th>资产</th>
            <th>租期</th>
            <th>剩余天数</th>
            <th>租期状态</th>
            <th>收款状态</th>
            <th>待办</th>
            <th>合同应收</th>
            <th>到期应收</th>
            <th>已收</th>
            <th>欠款 / 预收 / 应退</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="item in props.items"
            :key="item.contract.id"
            :data-id="item.contract.id"
            :data-contract-no="item.contract.contract_no"
            :data-lease-state="item.lease_state"
            :data-payment-state="item.payment_state"
            :data-action-state="item.action_state"
            @click="emit('open', item)"
          >
            <td class="mono">{{ item.contract.contract_no }}</td>
            <td>{{ item.tenant_name || "—" }}</td>
            <td>{{ assetNamesText(item.asset_names) }}</td>
            <td class="mono">{{ leaseRangeText(item.contract.lease_start, item.contract.lease_end) }}</td>
            <td
              class="days-remaining"
              :class="daysTone(item.contract.days_remaining, props.threshold)"
              :data-days="item.contract.days_remaining ?? ''"
            >{{ dashboardDaysText(item.contract.days_remaining) }}</td>
            <td>
              <span class="perf-badge lease" :class="leaseStateTone(item.lease_state)">
                {{ leaseStateLabel(item.lease_state) }}
              </span>
            </td>
            <td>
              <span class="perf-badge payment" :class="paymentStateTone(item.payment_state)">
                {{ paymentStateLabel(item.payment_state) }}
              </span>
            </td>
            <td>
              <span class="perf-badge action" :class="actionStateTone(item.action_state)">
                {{ actionStateLabel(item.action_state) }}
              </span>
            </td>
            <td class="money">{{ money(item.payment_summary.receivable) }}</td>
            <td class="money">{{ money(item.payment_summary.due_receivable) }}</td>
            <td class="money">{{ money(item.payment_summary.rent_received) }}</td>
            <td
              class="money"
              :class="{ danger: item.payment_summary.overpaid > 0 || item.payment_summary.outstanding > 0 }"
            >
              <template v-if="item.payment_summary.overpaid > 0">
                应退 {{ money(item.payment_summary.overpaid) }}
              </template>
              <template v-else-if="item.payment_summary.prepaid > 0">
                预收 {{ money(item.payment_summary.prepaid) }}
              </template>
              <template v-else>{{ money(item.payment_summary.outstanding) }}</template>
            </td>
          </tr>
          <tr v-if="!props.items.length">
            <td class="empty" colspan="12">
              <template v-if="props.hasActiveFilter">
                <span>没有符合当前筛选条件的合同{{ unmatchedSuffix }}</span>
                <button type="button" id="dashboardEmptyClearFilters" @click="emit('clear-filters')">
                  清除筛选条件
                </button>
              </template>
              <template v-else>还没有合同。请先在「合同台账」新建合同。</template>
            </td>
          </tr>
        </tbody>
      </template>
    </table>
  </div>
</template>
