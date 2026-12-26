<script setup lang="ts">
// 履约看板顶部汇总卡（S5 / DASH-2、DASH-3）：租期 / 收款 / 待办三组维度计数
// 与金额。计数在轴过滤之前由服务端按 year/q 范围算好，点击卡片只切换该维度
// 的筛选 chip，其它维度的数字保持不变。
import type { LeaseState, PaymentState, PerformanceAction, PerformanceSummary } from "../../api/types";
import { money } from "../../ui/format";
import {
  LEASE_STATES,
  PAYMENT_STATES,
  PERFORMANCE_ACTIONS,
  actionStateLabel,
  actionStateTone,
  leaseStateLabel,
  leaseStateTone,
  paymentStateLabel,
  paymentStateTone,
} from "./format";

const props = defineProps<{
  summary: PerformanceSummary;
  leaseStates: LeaseState[];
  paymentStates: PaymentState[];
  actions: PerformanceAction[];
}>();

const emit = defineEmits<{
  "toggle-lease": [state: LeaseState];
  "toggle-payment": [state: PaymentState];
  "toggle-action": [action: PerformanceAction];
}>();
</script>

<template>
  <section id="dashboardSummary" class="perf-summary" aria-label="履约看板汇总">
    <div class="perf-group" data-group="lease">
      <h3>租期状态</h3>
      <div class="perf-cards">
        <button
          v-for="state in LEASE_STATES"
          :key="state"
          type="button"
          class="perf-card"
          :class="[`tone-${leaseStateTone(state)}`, { active: leaseStates.includes(state) }]"
          :data-lease-state="state"
          :aria-pressed="leaseStates.includes(state)"
          @click="emit('toggle-lease', state)"
        >
          <span class="perf-card-label">{{ leaseStateLabel(state) }}</span>
          <span class="perf-card-count">{{ props.summary.lease_counts[state] ?? 0 }}</span>
        </button>
      </div>
    </div>
    <div class="perf-group" data-group="payment">
      <h3>收款状态</h3>
      <div class="perf-cards">
        <button
          v-for="state in PAYMENT_STATES"
          :key="state"
          type="button"
          class="perf-card"
          :class="[`tone-${paymentStateTone(state)}`, { active: paymentStates.includes(state) }]"
          :data-payment-state="state"
          :aria-pressed="paymentStates.includes(state)"
          @click="emit('toggle-payment', state)"
        >
          <span class="perf-card-label">{{ paymentStateLabel(state) }}</span>
          <span class="perf-card-count">{{ props.summary.payment_counts[state] ?? 0 }}</span>
        </button>
      </div>
    </div>
    <div class="perf-group" data-group="action">
      <h3>待办</h3>
      <div class="perf-cards">
        <button
          v-for="action in PERFORMANCE_ACTIONS"
          :key="action"
          type="button"
          class="perf-card"
          :class="[`tone-${actionStateTone(action)}`, { active: actions.includes(action) }]"
          :data-action-state="action"
          :aria-pressed="actions.includes(action)"
          @click="emit('toggle-action', action)"
        >
          <span class="perf-card-label">{{ actionStateLabel(action) }}</span>
          <span class="perf-card-count">{{ props.summary.action_counts[action] ?? 0 }}</span>
        </button>
      </div>
    </div>
    <div class="perf-group" data-group="amounts">
      <h3>金额</h3>
      <div class="perf-amounts">
        <div class="perf-amount" data-amount="receivable">
          <span>合同应收总额</span><b>{{ money(props.summary.amounts.receivable) }}</b>
        </div>
        <div class="perf-amount" data-amount="due-receivable">
          <span>到期应收总额</span><b>{{ money(props.summary.amounts.due_receivable) }}</b>
        </div>
        <div class="perf-amount" data-amount="received">
          <span>已收总额</span><b>{{ money(props.summary.amounts.received) }}</b>
        </div>
        <div class="perf-amount" data-amount="month-received">
          <span>本月实收</span><b>{{ money(props.summary.amounts.month_received) }}</b>
        </div>
        <div class="perf-amount" data-amount="outstanding">
          <span>欠款总额</span><b>{{ money(props.summary.amounts.outstanding) }}</b>
        </div>
        <div class="perf-amount" data-amount="prepaid">
          <span>预收总额</span><b>{{ money(props.summary.amounts.prepaid) }}</b>
        </div>
        <div class="perf-amount" data-amount="deposit-received">
          <span>押金实收</span><b>{{ money(props.summary.amounts.deposit_received) }}</b>
        </div>
        <div class="perf-amount" data-amount="rented-monthly-rent">
          <span>在租资产月租金合计</span><b>{{ money(props.summary.amounts.rented_monthly_rent) }}</b>
        </div>
      </div>
    </div>
  </section>
</template>
