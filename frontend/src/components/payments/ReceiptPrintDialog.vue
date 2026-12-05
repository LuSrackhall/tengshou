<script setup lang="ts">
// 收据打印（S4 / PAY-3）：一张 A4 纵向排三联——存根联（开票方留存）/
// 收据联（付款方收执）/记账联；虚线为裁切线。打印走浏览器 window.print，
// 规则在组件末尾的非 scoped @media print 块（参考 EnrollPosterDialog）。
//
// 版式按正规内部收款凭证：收款单位、交款人、合同编号、收款事由、金额
// 小写+中文大写（复用 contracts/moneyWords，与服务端同一算法）、收款
// 方式、日期、收据编号、签章与盖章位；注明「本收据为内部收款凭证，非
// 财政票据、非发票」。退款收据注明退款并关联原收据号；作废收据每联
// 显示「作废」，号码保留。
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { getPayment } from "../../api/endpoints";
import type { PaymentView } from "../../api/types";
import { moneyWords } from "../contracts/moneyWords";
import { amountText, purposeLabel } from "./format";

const props = withDefaults(
  defineProps<{ payment: PaymentView; relatedReceiptNo?: string }>(),
  { relatedReceiptNo: "" },
);

const emit = defineEmits<{ close: [] }>();

const COPIES = [
  { name: "存根联", hint: "开票方留存" },
  { name: "收据联", hint: "付款方收执" },
  { name: "记账联", hint: "记账凭证" },
] as const;

const relatedNo = ref(props.relatedReceiptNo);

const isRefund = computed(() => props.payment.direction === "out");
const purpose = computed(() =>
  purposeLabel(props.payment.direction, props.payment.category),
);
const amountSmall = computed(() => `¥${amountText(props.payment.amount)}`);
const amountLarge = computed(() => moneyWords(props.payment.amount) || "—");

onMounted(() => {
  if (!isRefund.value || relatedNo.value || !props.payment.related_payment_id) {
    return;
  }
  // 原收据号只用于打印文案；读取失败不影响收据主体，留空展示。
  void getPayment(props.payment.related_payment_id)
    .then((result) => {
      relatedNo.value = result.item.receipt_no;
    })
    .catch(() => undefined);
});

function printReceipt(): void {
  document.body.classList.add("printing-receipt");
  const cleanup = (): void => {
    document.body.classList.remove("printing-receipt");
    window.removeEventListener("afterprint", cleanup);
  };
  window.addEventListener("afterprint", cleanup);
  window.print();
  // 部分浏览器取消打印时不触发 afterprint，定时兜底。
  window.setTimeout(cleanup, 60_000);
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    emit("close");
  }
}

onMounted(() => document.addEventListener("keydown", onKeydown));
onBeforeUnmount(() => {
  document.removeEventListener("keydown", onKeydown);
  document.body.classList.remove("printing-receipt");
});
</script>

<template>
  <Teleport to="body">
    <div id="receiptPrintHost" class="modal-backdrop">
      <div
        id="receiptPrintDialog"
        class="modal receipt-modal"
        role="dialog"
        aria-modal="true"
      >
        <div class="modal-head">
          <h2>打印收据 · {{ payment.receipt_no }}</h2>
          <button type="button" class="close" aria-label="关闭" @click="emit('close')">×</button>
        </div>
        <div class="modal-body">
          <p v-if="payment.voided" class="receipt-void-banner">
            本收据已作废：号码保留、不可复用；三联均标注「作废」。
          </p>
          <p v-else class="help">
            一张 A4 纵向排三联（存根联 / 收据联 / 记账联），沿虚线裁开分别留存。收据为内部收款凭证，非财政票据、非发票。
          </p>
          <div id="receiptSheet" class="receipt-sheet">
            <section
              v-for="copy in COPIES"
              :key="copy.name"
              class="receipt-copy"
              :data-copy="copy.name"
            >
              <header class="receipt-head">
                <span class="receipt-copy-label">{{ copy.name }}（{{ copy.hint }}）</span>
                <span class="receipt-no">收据号：{{ payment.receipt_no }}</span>
              </header>
              <div v-if="payment.voided" class="receipt-void">作废</div>
              <div class="receipt-title">收款收据</div>
              <dl class="receipt-fields">
                <div class="receipt-row">
                  <span class="receipt-label">收款单位（甲方）</span>
                  <span class="receipt-value">{{ payment.party_a_name || "—" }}</span>
                  <span class="receipt-label">收款日期</span>
                  <span class="receipt-value">{{ payment.paid_on }}</span>
                </div>
                <div class="receipt-row">
                  <span class="receipt-label">交款人（乙方）</span>
                  <span class="receipt-value">{{ payment.party_b_name || "—" }}</span>
                  <span class="receipt-label">合同编号</span>
                  <span class="receipt-value">{{ payment.contract_no }}</span>
                </div>
                <div class="receipt-row">
                  <span class="receipt-label">收款事由</span>
                  <span class="receipt-value receipt-wide">
                    {{ purpose }}<template v-if="isRefund && relatedNo">，原收据号 {{ relatedNo }}</template>
                  </span>
                </div>
                <div class="receipt-row">
                  <span class="receipt-label">金额（小写）</span>
                  <span class="receipt-value receipt-money">{{ amountSmall }}</span>
                  <span class="receipt-label">金额（大写）</span>
                  <span class="receipt-value receipt-money">{{ amountLarge }}</span>
                </div>
                <div class="receipt-row">
                  <span class="receipt-label">收款方式</span>
                  <span class="receipt-value">{{ payment.method || "—" }}</span>
                  <span class="receipt-label">备注</span>
                  <span class="receipt-value">{{ payment.note || "—" }}</span>
                </div>
              </dl>
              <footer class="receipt-foot">
                <span>开票/收款人签章：____________</span>
                <span class="receipt-seal">单位盖章位</span>
              </footer>
              <p class="receipt-note">本收据为内部收款凭证，非财政票据、非发票。</p>
            </section>
          </div>
        </div>
        <div class="modal-foot">
          <button type="button" @click="emit('close')">关闭</button>
          <button type="button" id="receiptPrintBtn" class="primary" @click="printReceipt">打印收据</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.receipt-void-banner {
  background: color-mix(in srgb, var(--danger) 10%, transparent);
  border: 1px solid color-mix(in srgb, var(--danger) 35%, var(--line));
  border-radius: 10px;
  padding: 10px 14px;
  margin-bottom: 14px;
  color: var(--danger);
  font-size: 13.5px;
}
.receipt-sheet {
  width: 210mm;
  max-width: 100%;
  margin: 0 auto;
  background: #fff;
  color: #1f2328;
  border: 1px solid #d8ddda;
  border-radius: 6px;
  box-shadow: 0 12px 34px rgba(22, 34, 28, .12);
}
.receipt-copy {
  position: relative;
  padding: 7mm 10mm 5mm;
  border-top: 1px dashed #9aa39c;
}
.receipt-copy:first-child {
  border-top: 0;
}
.receipt-head {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  font-size: 12px;
  color: #5f6670;
}
.receipt-copy-label {
  font-weight: 700;
  letter-spacing: .06em;
}
.receipt-title {
  text-align: center;
  font-size: 17px;
  font-weight: 700;
  letter-spacing: .3em;
  margin: 2px 0 6px;
}
.receipt-void {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 46px;
  font-weight: 800;
  letter-spacing: .5em;
  color: color-mix(in srgb, var(--danger) 55%, transparent);
  pointer-events: none;
  transform: rotate(-14deg);
}
.receipt-fields {
  margin: 0;
  font-size: 12.5px;
}
.receipt-row {
  display: grid;
  grid-template-columns: 92px minmax(0, 1.6fr) 76px minmax(0, 1fr);
  gap: 2px 8px;
  padding: 2.5px 0;
  border-bottom: 1px dotted #d8ddda;
}
.receipt-label {
  color: #5f6670;
}
.receipt-value {
  min-height: 17px;
  word-break: break-all;
}
.receipt-wide {
  grid-column: 2 / -1;
}
.receipt-money {
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}
.receipt-foot {
  display: flex;
  justify-content: space-between;
  margin-top: 8px;
  font-size: 12px;
}
.receipt-seal {
  width: 30mm;
  height: 16mm;
  border: 1px dashed #b7bfb9;
  border-radius: 50%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: #8a938c;
}
.receipt-note {
  margin: 6px 0 0;
  font-size: 10.5px;
  color: #8a938c;
  text-align: center;
}
</style>

<style>
/* 打印时只保留收据本身（Teleport 到 body 的宿主）。 */
@media print {
  body.printing-receipt #app,
  body.printing-receipt .toast-host,
  body.printing-receipt > .modal-backdrop:not(#receiptPrintHost) {
    display: none !important;
  }
  body.printing-receipt #receiptPrintHost {
    position: static !important;
    display: block !important;
    padding: 0 !important;
    background: #fff !important;
    overflow: visible !important;
  }
  body.printing-receipt #receiptPrintHost .receipt-modal {
    width: auto !important;
    max-height: none !important;
    border: 0 !important;
    box-shadow: none !important;
    background: #fff !important;
  }
  body.printing-receipt #receiptPrintHost .modal-head,
  body.printing-receipt #receiptPrintHost .modal-foot,
  body.printing-receipt #receiptPrintHost .help,
  body.printing-receipt #receiptPrintHost .receipt-void-banner {
    display: none !important;
  }
  body.printing-receipt #receiptPrintHost .modal-body {
    padding: 0 !important;
    overflow: visible !important;
  }
  body.printing-receipt #receiptPrintHost .receipt-sheet {
    width: auto !important;
    border: 0 !important;
    border-radius: 0 !important;
    box-shadow: none !important;
  }
  @page {
    size: A4 portrait;
    margin: 8mm;
  }
}
</style>
