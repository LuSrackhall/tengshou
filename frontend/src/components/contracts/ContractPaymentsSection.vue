<script setup lang="ts">
// 合同收款区块（S4 / PAY-6）：合同详情打开时展示应收 / 已收 / 欠款或应退 /
// 押金已收与收款状态，并列出该合同的收据，可「记一笔收款」、退款、作废与
// 打印。数据来自合同详情的 payment_summary / payments；收款写入后（本域或
// 外部 agent）经 tengshou:data-changed 重取合同详情，不需要关闭弹窗。
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { getContract, voidPayment } from "../../api/endpoints";
import type {
  ContractDetail,
  PaymentSummary,
  PaymentView,
} from "../../api/types";
import {
  errorMessage,
  refreshAfterWrite,
  subscribeDataChanged,
  toast,
} from "../../bridge/app";
import PaymentFormDialog from "../payments/PaymentFormDialog.vue";
import ReceiptPrintDialog from "../payments/ReceiptPrintDialog.vue";
import {
  amountText,
  categoryLabel,
  directionLabel,
  paymentStateLabel,
  paymentStateClass,
} from "../payments/format";

const props = defineProps<{ detail: ContractDetail }>();

const summary = ref<PaymentSummary>(props.detail.payment_summary);
const payments = ref<PaymentView[]>(props.detail.payments ?? []);
const formRequest = ref<{
  key: number;
  refundOf: PaymentView | null;
} | null>(null);
const printRequest = ref<{
  key: number;
  payment: PaymentView;
  relatedReceiptNo: string;
} | null>(null);
const voiding = ref("");
let unsubscribe: (() => void) | null = null;
let reloadTimer: ReturnType<typeof setTimeout> | undefined;

watch(
  () => props.detail,
  (detail) => {
    summary.value = detail.payment_summary;
    payments.value = detail.payments ?? [];
  },
);

const contractId = props.detail.contract.id;
const contractNo = props.detail.contract.contract_no;

function receiptNoOf(id: string): string {
  return payments.value.find((payment) => payment.id === id)?.receipt_no ?? "";
}

async function refresh(): Promise<void> {
  try {
    const detail = await getContract(contractId);
    summary.value = detail.payment_summary;
    payments.value = detail.payments ?? [];
  } catch {
    /* transient: keep the last summary; the next change event retries */
  }
}

function scheduleRefresh(delay: number): void {
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
  }
  reloadTimer = setTimeout(() => {
    reloadTimer = undefined;
    void refresh();
  }, delay);
}

function openCreate(): void {
  formRequest.value = { key: Date.now(), refundOf: null };
}

function openRefund(payment: PaymentView): void {
  formRequest.value = { key: Date.now(), refundOf: payment };
}

function closeForm(): void {
  formRequest.value = null;
}

function onSaved(payment: PaymentView): void {
  printRequest.value = {
    key: Date.now(),
    payment,
    relatedReceiptNo: payment.related_payment_id
      ? receiptNoOf(payment.related_payment_id)
      : "",
  };
  scheduleRefresh(0);
}

function openPrint(payment: PaymentView): void {
  printRequest.value = {
    key: Date.now(),
    payment,
    relatedReceiptNo: payment.related_payment_id
      ? receiptNoOf(payment.related_payment_id)
      : "",
  };
}

function closePrint(): void {
  printRequest.value = null;
}

async function voidReceipt(payment: PaymentView): Promise<void> {
  const confirmed = window.confirm(
    `确定作废收据 ${payment.receipt_no}（¥${amountText(payment.amount)}）吗？作废后号码保留、不可复用。`,
  );
  if (!confirmed || voiding.value) {
    return;
  }
  voiding.value = payment.id;
  try {
    const result = await voidPayment(payment.id, "");
    toast(`收据 ${result.item.receipt_no} 已作废`);
    await refreshAfterWrite();
    await refresh();
  } catch (error) {
    toast(errorMessage(error), true);
  } finally {
    voiding.value = "";
  }
}

onMounted(() => {
  unsubscribe = subscribeDataChanged((detail) => {
    const entities = detail.entities;
    if (
      entities.length === 0 ||
      entities.includes("payment") ||
      entities.includes("contract")
    ) {
      scheduleRefresh(150);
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
  <section id="contractPayments" class="form-section contract-payments">
    <div class="contract-payments-head">
      <h3>收款</h3>
      <button type="button" id="contractNewPaymentBtn" class="primary" @click="openCreate">
        记一笔收款
      </button>
    </div>
    <div class="contract-payments-summary" id="contractPaymentSummary">
      <span>应收 ¥{{ amountText(summary.receivable) }}</span>
      <span>已收（租金）¥{{ amountText(summary.rent_received) }}</span>
      <span v-if="summary.outstanding > 0" class="pay-due">
        欠款 ¥{{ amountText(summary.outstanding) }}
      </span>
      <span v-else-if="summary.overpaid > 0" class="pay-refund">
        应退 ¥{{ amountText(summary.overpaid) }}
      </span>
      <span v-else class="pay-settled">已结清</span>
      <span>押金已收 ¥{{ amountText(summary.deposit_received) }}</span>
      <span class="badge" :class="paymentStateClass(summary.state)">
        {{ paymentStateLabel(summary.state) }}
      </span>
    </div>
    <div class="table-wrap">
      <table id="contractPaymentTable" class="data-table">
        <thead>
          <tr>
            <th>收据号</th>
            <th>日期</th>
            <th>方向 / 科目</th>
            <th>金额</th>
            <th>方式</th>
            <th>状态</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="payment in payments" :key="payment.id" :data-receipt-no="payment.receipt_no">
            <td class="payment-receipt-no">{{ payment.receipt_no }}</td>
            <td>{{ payment.paid_on }}</td>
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
            <td class="empty" colspan="7">该合同还没有收款记录。</td>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="help">
      收据号按本册连续编号，跨年不重置、作废不复用；押金单独统计，不并入应收与欠款。合同 {{ contractNo }} 有收款记录后不能删除，只能终止或归档。
    </p>
  </section>
  <PaymentFormDialog
    v-if="formRequest"
    :key="formRequest.key"
    :contract-id="contractId"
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
.contract-payments {
  margin-top: 16px;
}
.contract-payments-head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
}
.contract-payments-head h3 {
  font-size: 15px;
  flex: 1;
}
.contract-payments-summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 14px;
  padding: 8px 12px;
  margin-bottom: 10px;
  border: 1px solid var(--line);
  border-radius: 10px;
  font-size: 13px;
  color: var(--muted);
}
.contract-payments-summary .pay-due {
  color: var(--danger);
  font-weight: 600;
}
.contract-payments-summary .pay-refund {
  color: var(--warn);
  font-weight: 600;
}
.contract-payments-summary .pay-settled {
  color: var(--accent, #1f6f4a);
  font-weight: 600;
}
.payment-receipt-no {
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}
</style>
