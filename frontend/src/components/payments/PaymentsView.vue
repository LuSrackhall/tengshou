<script setup lang="ts">
// 收款 Tab（S4 / PAY-1～PAY-3、PAY-5）：收据台账。工具栏按日期范围 / 科目 /
// 方向 / 关键词（收据号 / 合同号 / 租户）筛选，可选是否含作废；行操作提供
// 打印收据、退款（原收据）与作废。收据号由服务端按本册连续分配，界面只读。
//
// 数据窗口：新建收款后打开收据打印；外部（MCP/agent）写入经
// tengshou:data-changed 派发后数秒内刷新。
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { listPayments } from "../../api/endpoints";
import type {
  PaymentCategory,
  PaymentDirection,
  PaymentQuery,
  PaymentView,
} from "../../api/types";
import { errorMessage, subscribeOpenNewPayment, toast } from "../../bridge/app";
import { useListPagination } from "../../composables/useListPagination";
import ListPagination from "../common/ListPagination.vue";
import PaymentFormDialog from "./PaymentFormDialog.vue";
import ReceiptPrintDialog from "./ReceiptPrintDialog.vue";
import {
  amountText,
  categoryLabel,
  currentMonthRange,
  directionLabel,
} from "./format";
import { useReceiptActions } from "./useReceiptActions";

const payments = ref<PaymentView[]>([]);
const total = ref(0);
const amountTotal = ref(0);
const loaded = ref(false);
const dateFrom = ref("");
const dateTo = ref("");
const category = ref<PaymentCategory | "">("");
const direction = ref<PaymentDirection | "">("");
const search = ref("");
const includeVoided = ref(false);
const activeQuery = ref("");

const {
  page,
  totalPages,
  windowQuery,
  resetPage,
  goToPage,
  normalizeAfterFetch,
} = useListPagination(total);

let loadSeq = 0;
let reloadTimer: ReturnType<typeof setTimeout> | undefined;
let unsubOpenNewPayment: (() => void) | null = null;

const summary = computed(() => {
  const parts = [`共 ${total.value} 张收据 · 金额合计 ¥${amountText(amountTotal.value)}`];
  if (activeQuery.value) {
    parts.push(`搜索「${activeQuery.value}」`);
  }
  if (category.value) {
    parts.push(`科目：${categoryLabel(category.value)}`);
  }
  if (direction.value) {
    parts.push(direction.value === "in" ? "仅收款" : "仅退款");
  }
  if (includeVoided.value) {
    parts.push("含作废");
  }
  return parts.join(" · ");
});

/** 数据窗口等展示口径由本组件维护；收据动作与刷新接线在 useReceiptActions。 */
const {
  formRequest,
  printRequest,
  voiding,
  openCreate,
  openRefund,
  closeForm,
  onSaved,
  openPrint,
  closePrint,
  voidReceipt,
} = useReceiptActions({
  payments: () => payments.value,
  reload: () => void fetchData(),
});

function buildQuery(): PaymentQuery {
  const query: PaymentQuery = { ...windowQuery.value };
  if (dateFrom.value) {
    query.date_from = dateFrom.value;
  }
  if (dateTo.value) {
    query.date_to = dateTo.value;
  }
  if (category.value) {
    query.category = category.value;
  }
  if (direction.value) {
    query.direction = direction.value;
  }
  const keyword = activeQuery.value;
  if (keyword) {
    query.q = keyword;
  }
  if (includeVoided.value) {
    query.include_voided = "1";
  }
  return query;
}

async function fetchData(): Promise<void> {
  const seq = ++loadSeq;
  const query = buildQuery();
  try {
    const data = await listPayments(query);
    if (seq !== loadSeq) {
      return;
    }
    payments.value = data.items ?? [];
    total.value = data.total ?? payments.value.length;
    amountTotal.value = data.amount_total ?? 0;
    loaded.value = true;
    if (normalizeAfterFetch(query.limit)) {
      void fetchData();
      return;
    }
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

watch([dateFrom, dateTo, category, direction, includeVoided], () => {
  if (page.value !== 1) {
    resetPage();
  }
  scheduleFetch(150);
});

watch(search, () => {
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
  }
  reloadTimer = setTimeout(() => {
    reloadTimer = undefined;
    activeQuery.value = search.value.trim();
    if (page.value !== 1) {
      resetPage();
    }
    void fetchData();
  }, 250);
});

function onPageChange(p: number): void {
  goToPage(p);
  scheduleFetch(0);
}

function applyCurrentMonth(): void {
  const { dateFrom: from, dateTo: to } = currentMonthRange(new Date());
  dateFrom.value = from;
  dateTo.value = to;
}

onMounted(() => {
  void fetchData();
  unsubOpenNewPayment = subscribeOpenNewPayment(() => {
    openCreate();
  });
});

onBeforeUnmount(() => {
  unsubOpenNewPayment?.();
  unsubOpenNewPayment = null;
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
    reloadTimer = undefined;
  }
});
</script>

<template>
  <div class="toolbar">
    <label class="inline">日期
      <input id="paymentDateFrom" v-model="dateFrom" type="date" aria-label="收款日期下限">
    </label>
    <span class="toolbar-sep">至</span>
    <input id="paymentDateTo" v-model="dateTo" type="date" aria-label="收款日期上限">
    <button type="button" id="paymentThisMonthBtn" @click="applyCurrentMonth">本月</button>
    <select id="paymentCategoryFilter" v-model="category" aria-label="科目筛选">
      <option value="">全部科目</option>
      <option value="rent">租金</option>
      <option value="deposit">押金</option>
      <option value="other">其他</option>
    </select>
    <select id="paymentDirectionFilter" v-model="direction" aria-label="方向筛选">
      <option value="">全部方向</option>
      <option value="in">收款</option>
      <option value="out">退款</option>
    </select>
    <input
      id="paymentSearch"
      v-model="search"
      type="search"
      placeholder="搜索收据号 / 合同号 / 租户"
      autocomplete="off"
    >
    <label class="inline payment-voided-toggle">
      <input id="paymentIncludeVoided" v-model="includeVoided" type="checkbox">
      含作废
    </label>
    <span class="spacer"></span>
    <button type="button" id="newPaymentBtn" class="primary" @click="openCreate">记一笔收款</button>
  </div>
  <div id="paymentSummary" class="summary">{{ loaded ? summary : "" }}</div>
  <p class="hint">收据号由系统按本册连续编号（如 SJ-01-000001），跨年不重置、作废不复用；收据是内部收款凭证，非财政票据、非发票。</p>
  <div class="table-wrap">
    <table id="paymentTable" class="data-table">
      <template v-if="loaded">
        <thead>
          <tr>
            <th>收据号</th>
            <th>收款日期</th>
            <th>合同编号</th>
            <th>交款人</th>
            <th>方向 / 科目</th>
            <th>金额</th>
            <th>方式</th>
            <th>状态</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="payment in payments" :key="payment.id" :data-id="payment.id" :data-receipt-no="payment.receipt_no">
            <td class="payment-receipt-no">{{ payment.receipt_no }}</td>
            <td>{{ payment.paid_on }}</td>
            <td>{{ payment.contract_no }}</td>
            <td>{{ payment.party_b_name || "—" }}</td>
            <td>
              <span class="badge" :class="payment.direction === 'out' ? 'draft' : 'active'">
                {{ directionLabel(payment.direction) }}
              </span>
              {{ categoryLabel(payment.category) }}
            </td>
            <td class="money">¥{{ amountText(payment.amount) }}</td>
            <td>{{ payment.method || "—" }}</td>
            <td>
              <span v-if="payment.voided" class="badge terminated">作废</span>
              <span v-else class="badge archived">正常</span>
            </td>
            <td>
              <div class="actions">
                <button type="button" @click.stop="openPrint(payment)">打印</button>
                <button
                  v-if="payment.direction === 'in' && !payment.voided"
                  type="button"
                  @click.stop="openRefund(payment)"
                >退款</button>
                <button
                  v-if="!payment.voided"
                  type="button"
                  class="danger"
                  :disabled="voiding === payment.id"
                  @click.stop="voidReceipt(payment)"
                >作废</button>
              </div>
            </td>
          </tr>
          <tr v-if="!payments.length">
            <td class="empty" colspan="9">没有符合条件的收据。点击「记一笔收款」开始。</td>
          </tr>
        </tbody>
      </template>
    </table>
  </div>
  <ListPagination
    :page="page"
    :total-pages="totalPages"
    :total="total"
    @update:page="onPageChange"
  />
  <PaymentFormDialog
    v-if="formRequest"
    :key="formRequest.key"
    :contract-id="formRequest.contractId"
    :refund-of="formRequest.refundOf"
    @close="closeForm"
    @saved="onSaved"
  />
  <ReceiptPrintDialog
    v-if="printRequest"
    :key="printRequest.key"
    :payment="printRequest.payment"
    :related-receipt-no="printRequest.relatedReceiptNo"
    @close="closePrint"
  />
</template>

<style scoped>
.toolbar-sep {
  font-size: 13px;
  color: var(--muted);
}
.payment-voided-toggle {
  white-space: nowrap;
}
.payment-receipt-no {
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}
</style>
