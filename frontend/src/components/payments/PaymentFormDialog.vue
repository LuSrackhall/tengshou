<script setup lang="ts">
// 记一笔收款 / 退款（S4 / PAY-1、PAY-4）。合同可搜索选择（编号 / 租户 /
// 资产），选中后带出应收 / 已收 / 欠款或应退；退款必须选一笔原收款收据，
// 并显示其剩余可退金额（服务端仍会兜底校验）。保存后由父组件打开收据
// 打印；收据号由服务端分配，表单不收集。
//
// 两个入口：收款 Tab 的「新建收款」（无预选）与合同收款区块 / 收据行的
// 「退款」（预选合同与原收据）。
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import {
  createPayment,
  getContract,
  getPayment,
  listContracts,
} from "../../api/endpoints";
import type {
  Contract,
  ContractDetail,
  PaymentCategory,
  PaymentDirection,
  PaymentView,
} from "../../api/types";
import { PAYMENT_METHODS } from "../../api/types";
import { errorMessage, refreshAfterWrite, toast } from "../../bridge/app";
import { todayISO } from "../contracts/lease";
import {
  amountText,
  categoryLabel,
  paymentStateLabel,
  paymentStateClass,
  refundableAmount,
} from "./format";

const props = withDefaults(
  defineProps<{
    contractId?: string;
    /** 退款入口：被退款的原收款收据。 */
    refundOf?: PaymentView | null;
  }>(),
  { contractId: "", refundOf: null },
);

const emit = defineEmits<{
  close: [];
  saved: [payment: PaymentView];
}>();

const contractId = ref(props.contractId);
const detail = ref<ContractDetail | null>(null);
const loadingDetail = ref(false);

const search = ref("");
const results = ref<Contract[]>([]);
const searching = ref(false);
let searchTimer: ReturnType<typeof setTimeout> | undefined;
let searchSeq = 0;

const direction = ref<PaymentDirection>(
  props.refundOf ? "out" : "in",
);
const category = ref<PaymentCategory>(
  props.refundOf?.category ?? "rent",
);
const paidOn = ref(todayISO());
const amount = ref<string>("");
const method = ref("");
const note = ref("");
const relatedId = ref(props.refundOf?.id ?? "");

const saving = ref(false);
const errorText = ref("");

const summary = computed(() => detail.value?.payment_summary ?? null);
const payments = computed<PaymentView[]>(() => detail.value?.payments ?? []);
const selectedContract = computed(() => detail.value?.contract ?? null);
const contractLabel = computed(() => {
  const contract = selectedContract.value;
  if (!contract) {
    return "";
  }
  return `${contract.contract_no} · ${contract.title}`;
});
const tenantName = computed(() => detail.value?.party_b?.name ?? "");

/** 可作退款原件的收据：收款方向、未作废、与所选科目一致。 */
const refundCandidates = computed(() =>
  payments.value.filter(
    (payment) =>
      payment.direction === "in" &&
      !payment.voided &&
      payment.category === category.value,
  ),
);
const relatedPayment = computed(
  () =>
    refundCandidates.value.find((payment) => payment.id === relatedId.value) ??
    null,
);
const relatedRemaining = computed(() => {
  if (!relatedPayment.value) {
    return 0;
  }
  return refundableAmount(relatedPayment.value, payments.value);
});

watch(search, () => {
  if (searchTimer !== undefined) {
    clearTimeout(searchTimer);
  }
  searchTimer = setTimeout(() => {
    searchTimer = undefined;
    void searchContracts();
  }, 250);
});

// 切到退款而原收据不再属于当前科目时清空选择。
watch(category, () => {
  if (
    relatedId.value &&
    !refundCandidates.value.some((payment) => payment.id === relatedId.value)
  ) {
    relatedId.value = "";
  }
});

async function searchContracts(): Promise<void> {
  const keyword = search.value.trim();
  if (keyword === "") {
    results.value = [];
    return;
  }
  const seq = ++searchSeq;
  searching.value = true;
  try {
    const data = await listContracts({ q: keyword, limit: 20 });
    if (seq === searchSeq) {
      results.value = data.items ?? [];
    }
  } catch (error) {
    if (seq === searchSeq) {
      toast(errorMessage(error), true);
    }
  } finally {
    if (seq === searchSeq) {
      searching.value = false;
    }
  }
}

async function loadDetail(id: string): Promise<void> {
  loadingDetail.value = true;
  errorText.value = "";
  try {
    detail.value = await getContract(id);
    contractId.value = id;
    results.value = [];
    search.value = "";
  } catch (error) {
    detail.value = null;
    errorText.value = errorMessage(error);
  } finally {
    loadingDetail.value = false;
  }
}

function pickContract(event: Event): void {
  const value = (event.target as HTMLSelectElement).value;
  if (value) {
    void loadDetail(value);
  }
}

function clearContract(): void {
  detail.value = null;
  contractId.value = "";
  relatedId.value = "";
}

function useMaxRefundable(): void {
  if (relatedRemaining.value > 0) {
    amount.value = relatedRemaining.value.toFixed(2);
  }
}

async function submit(): Promise<void> {
  if (saving.value) {
    return;
  }
  if (!contractId.value) {
    errorText.value = "请先选择收款所属合同";
    return;
  }
  if (!paidOn.value) {
    errorText.value = "请填写收款日期";
    return;
  }
  const amountValue = Number(amount.value);
  if (!Number.isFinite(amountValue) || amountValue <= 0) {
    errorText.value = "金额必须大于 0";
    return;
  }
  if (direction.value === "out" && !relatedId.value) {
    errorText.value = "退款必须选择一笔原收款收据";
    return;
  }
  saving.value = true;
  errorText.value = "";
  try {
    const result = await createPayment({
      contract_id: contractId.value,
      direction: direction.value,
      category: category.value,
      paid_on: paidOn.value,
      amount: amountValue,
      method: method.value,
      note: note.value.trim(),
      related_payment_id:
        direction.value === "out" ? relatedId.value : "",
    });
    toast(
      direction.value === "out"
        ? `退款已记录，收据号 ${result.item.receipt_no}`
        : `收款已记录，收据号 ${result.item.receipt_no}`,
    );
    await refreshAfterWrite();
    // POST 返回的只是收款记录本身；收据打印还需要合同编号与双方名称，
    // 用 GET /payments/{id} 取带联表字段的完整视图（失败时退回裸记录）。
    let view = result.item;
    try {
      view = (await getPayment(result.item.id)).item;
    } catch {
      /* transient: 打印仍可用，合同号/交款人显示占位符 */
    }
    emit("saved", view);
    emit("close");
  } catch (error) {
    saving.value = false;
    errorText.value = errorMessage(error);
  }
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    emit("close");
  }
}

onMounted(() => {
  document.addEventListener("keydown", onKeydown);
  if (contractId.value) {
    void loadDetail(contractId.value);
  }
});

onBeforeUnmount(() => {
  document.removeEventListener("keydown", onKeydown);
  if (searchTimer !== undefined) {
    clearTimeout(searchTimer);
  }
});
</script>

<template>
  <Teleport to="body">
    <div class="modal-backdrop">
      <div id="paymentFormDialog" class="modal" role="dialog" aria-modal="true">
        <div class="modal-head">
          <h2>{{ direction === "out" ? "记一笔退款" : "记一笔收款" }}</h2>
          <button type="button" class="close" aria-label="关闭" @click="emit('close')">×</button>
        </div>
        <div class="modal-body">
          <div v-if="errorText" class="form-errors">{{ errorText }}</div>

          <div class="form-grid">
            <div class="field full">
              <label>合同<span class="req">*</span></label>
              <div v-if="selectedContract" class="pay-contract">
                <span class="pay-contract-label" id="paymentContractLabel">{{ contractLabel }}</span>
                <button
                  v-if="!props.contractId"
                  type="button"
                  class="pay-contract-clear"
                  @click="clearContract"
                >重新选择</button>
              </div>
              <template v-else>
                <input
                  id="paymentContractSearch"
                  v-model="search"
                  type="search"
                  placeholder="搜索合同编号 / 租户 / 资产"
                  autocomplete="off"
                >
                <select
                  v-if="results.length"
                  id="paymentContractSelect"
                  aria-label="选择合同"
                  @change="pickContract"
                >
                  <option value="">请选择合同（{{ results.length }} 条结果）</option>
                  <option v-for="item in results" :key="item.id" :value="item.id">
                    {{ item.contract_no }} · {{ item.title }}
                  </option>
                </select>
                <span v-else-if="searching" class="help">正在搜索合同…</span>
              </template>
              <span v-if="loadingDetail" class="help">正在读取合同收款信息…</span>
            </div>

            <div v-if="summary" class="full pay-summary" id="paymentContractSummary">
              <span>应收（合同）¥{{ amountText(summary.receivable) }}</span>
              <span>到期应收 ¥{{ amountText(summary.due_receivable) }}</span>
              <span>已收（租金）¥{{ amountText(summary.rent_received) }}</span>
              <span v-if="summary.outstanding > 0" class="pay-due">
                欠款 ¥{{ amountText(summary.outstanding) }}
              </span>
              <span v-else-if="summary.overpaid > 0" class="pay-refund">
                应退 ¥{{ amountText(summary.overpaid) }}
              </span>
              <span v-else-if="summary.prepaid > 0" class="pay-prepaid">
                预收 ¥{{ amountText(summary.prepaid) }}
              </span>
              <span v-else>已结清</span>
              <span>押金已收 ¥{{ amountText(summary.deposit_received) }}</span>
              <span class="badge" :class="paymentStateClass(summary.state)">
                {{ paymentStateLabel(summary.state) }}
              </span>
              <span v-if="tenantName" class="pay-tenant">交款人：{{ tenantName }}</span>
            </div>

            <div class="field">
              <label>方向<span class="req">*</span></label>
              <select id="paymentDirection" v-model="direction" :disabled="Boolean(props.refundOf)">
                <option value="in">收款</option>
                <option value="out">退款</option>
              </select>
            </div>
            <div class="field">
              <label>科目<span class="req">*</span></label>
              <select id="paymentCategory" v-model="category">
                <option value="rent">租金</option>
                <option value="deposit">押金</option>
                <option value="other">其他</option>
              </select>
            </div>
            <div class="field">
              <label for="paymentPaidOn">收款日期<span class="req">*</span></label>
              <input id="paymentPaidOn" v-model="paidOn" type="date">
            </div>
            <div class="field">
              <label for="paymentAmount">金额（元）<span class="req">*</span></label>
              <input
                id="paymentAmount"
                v-model="amount"
                type="number"
                min="0.01"
                step="0.01"
                placeholder="0.00"
              >
            </div>

            <div v-if="direction === 'out'" class="field full">
              <label for="paymentRelated">原收款收据<span class="req">*</span></label>
              <select id="paymentRelated" v-model="relatedId">
                <option value="">请选择同一合同、同科目的原收款收据</option>
                <option v-for="payment in refundCandidates" :key="payment.id" :value="payment.id">
                  {{ payment.receipt_no }} · {{ payment.paid_on }} · ¥{{ amountText(payment.amount) }}（可退 ¥{{ amountText(refundableAmount(payment, payments)) }}）
                </option>
              </select>
              <span v-if="relatedPayment" class="help">
                该收据剩余可退 ¥{{ amountText(relatedRemaining) }}。
                <button type="button" @click="useMaxRefundable">填入可退金额</button>
              </span>
              <span v-else-if="!refundCandidates.length" class="help warn">
                该合同没有可退的{{ categoryLabel(category) }}收款收据。
              </span>
            </div>

            <div class="field">
              <label for="paymentMethod">收款方式</label>
              <select id="paymentMethod" v-model="method">
                <option value="">未填写（选填）</option>
                <option v-for="item in PAYMENT_METHODS" :key="item" :value="item">{{ item }}</option>
              </select>
            </div>
            <div class="field">
              <label for="paymentNote">备注</label>
              <input
                id="paymentNote"
                v-model="note"
                type="text"
                maxlength="500"
                placeholder="可选，例如转账流水号"
              >
            </div>
          </div>
        </div>
        <div class="modal-foot">
          <button type="button" @click="emit('close')">取消</button>
          <button type="button" class="primary" id="paymentSaveBtn" :disabled="saving" @click="submit">
            {{ saving ? "保存中…" : "保存并打印收据" }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.pay-contract {
  display: flex;
  align-items: center;
  gap: 10px;
}
.pay-contract-label {
  font-weight: 600;
}
.pay-contract-clear {
  font-size: 12.5px;
}
.pay-summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 14px;
  padding: 8px 12px;
  border: 1px solid var(--line);
  border-radius: 10px;
  font-size: 13px;
  color: var(--muted);
}
.pay-summary .pay-due {
  color: var(--danger);
  font-weight: 600;
}
.pay-summary .pay-refund {
  color: var(--warn);
  font-weight: 600;
}
.pay-summary .pay-prepaid {
  color: var(--warn);
  font-weight: 600;
}
.pay-summary .pay-tenant {
  margin-left: auto;
}
</style>
