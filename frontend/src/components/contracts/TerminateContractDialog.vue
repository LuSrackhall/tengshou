<script setup lang="ts">
// 台账行内「终止」对话框（te-x54oj）：终止日期与原因必填，备注可选。
// 终止是主动行为；到期只做提醒，不会自动改状态或释放房产。
//
// S4 / PAY-7：日期变化时防抖调用结算预览，提交前显示截至终止日（含当天）
// 的应收、已收与应补缴 / 应退 / 已结清；押金已收只作参考、不并入应收。
// 预览与真正终止时服务端留存的结算金额同一口径。
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { getContractSettlement, terminateContract } from "../../api/endpoints";
import type {
  Contract,
  SettlementPreview,
  TerminationReason,
} from "../../api/types";
import { errorMessage, refreshAfterWrite, toast } from "../../bridge/app";
import { amountText } from "../payments/format";
import { settlementConclusionText } from "./settlement";
import { todayISO } from "./lease";

const props = defineProps<{ contract: Contract }>();

const emit = defineEmits<{
  close: [];
  terminated: [contract: Contract];
}>();

const REASONS: Array<{ value: TerminationReason; label: string }> = [
  { value: "early", label: "提前退租" },
  { value: "void", label: "作废" },
  { value: "other", label: "其他" },
];

const terminatedOn = ref(todayISO());
const reason = ref<TerminationReason>("early");
const note = ref("");
const saving = ref(false);
const errorText = ref("");

const preview = ref<SettlementPreview | null>(null);
const previewLoading = ref(false);
const previewError = ref("");
let previewSeq = 0;
let previewTimer: ReturnType<typeof setTimeout> | undefined;

async function loadPreview(): Promise<void> {
  const date = terminatedOn.value;
  if (!date) {
    preview.value = null;
    previewError.value = "";
    return;
  }
  const seq = ++previewSeq;
  previewLoading.value = true;
  try {
    const result = await getContractSettlement(props.contract.id, date);
    if (seq !== previewSeq) {
      return;
    }
    preview.value = result;
    previewError.value = "";
  } catch (error) {
    if (seq !== previewSeq) {
      return;
    }
    preview.value = null;
    previewError.value = errorMessage(error);
  } finally {
    if (seq === previewSeq) {
      previewLoading.value = false;
    }
  }
}

watch(terminatedOn, () => {
  if (previewTimer !== undefined) {
    clearTimeout(previewTimer);
  }
  previewTimer = setTimeout(() => {
    previewTimer = undefined;
    void loadPreview();
  }, 250);
});

async function submit(): Promise<void> {
  if (saving.value) {
    return;
  }
  if (!terminatedOn.value) {
    errorText.value = "请填写终止日期";
    return;
  }
  if (!reason.value) {
    errorText.value = "请选择终止原因";
    return;
  }
  saving.value = true;
  errorText.value = "";
  const date = terminatedOn.value;
  try {
    const result = await terminateContract(props.contract.id, {
      terminated_on: date,
      reason: reason.value,
      note: note.value.trim(),
    });
    try {
      const settled = await getContractSettlement(props.contract.id, date);
      toast(`合同 ${props.contract.contract_no} 已终止：${settlementConclusionText(settled)}`);
    } catch (error) {
      const receivable = result.item.termination_receivable ?? 0;
      toast(
        `合同 ${props.contract.contract_no} 已终止（应收 ¥${amountText(receivable)}）；结算明细加载失败：${errorMessage(error)}，请在合同收款区块查看`,
        true,
      );
    }
    await refreshAfterWrite();
    emit("terminated", result.item);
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
  void loadPreview();
});
onBeforeUnmount(() => {
  document.removeEventListener("keydown", onKeydown);
  if (previewTimer !== undefined) {
    clearTimeout(previewTimer);
  }
});
</script>

<template>
  <Teleport to="body">
    <div class="modal-backdrop">
      <div class="modal" role="dialog" aria-modal="true" id="terminateContractDialog">
        <div class="modal-head">
          <h2>终止合同 · {{ contract.contract_no }}</h2>
          <button type="button" class="close" aria-label="关闭" @click="emit('close')">×</button>
        </div>
        <div class="modal-body">
          <div v-if="errorText" class="form-errors">{{ errorText }}</div>
          <p class="help">
            终止后合同保留在台账并显示「已终止」，房产恢复空置；到期提醒不会自动终止合同。
          </p>
          <div class="form-grid">
            <div class="field">
              <label for="terminateContractDate">终止日期<span class="req">*</span></label>
              <input id="terminateContractDate" v-model="terminatedOn" type="date">
            </div>
            <div class="field">
              <label for="terminateContractReason">终止原因<span class="req">*</span></label>
              <select id="terminateContractReason" v-model="reason">
                <option v-for="item in REASONS" :key="item.value" :value="item.value">
                  {{ item.label }}
                </option>
              </select>
            </div>
            <div class="field full">
              <label for="terminateContractNote">备注</label>
              <input
                id="terminateContractNote"
                v-model="note"
                type="text"
                placeholder="可选，例如退租原因或沟通情况"
              >
            </div>
          </div>

          <section id="terminationSettlementPreview" class="settlement-preview">
            <h3>结算预览（截至终止日，含当天）</h3>
            <div v-if="previewLoading" class="help">正在核算…</div>
            <div v-else-if="previewError" class="help warn">{{ previewError }}</div>
            <div v-else-if="preview" class="settlement-grid">
              <span>应收</span>
              <strong class="money">¥{{ amountText(preview.receivable) }}</strong>
              <span>已收（租金净额）</span>
              <strong class="money">¥{{ amountText(preview.received) }}</strong>
              <template v-if="preview.outstanding > 0">
                <span class="settlement-due">应补缴</span>
                <strong class="money settlement-due">¥{{ amountText(preview.outstanding) }}</strong>
              </template>
              <template v-else-if="preview.refund_due > 0">
                <span class="settlement-refund">应退</span>
                <strong class="money settlement-refund">¥{{ amountText(preview.refund_due) }}</strong>
              </template>
              <template v-else>
                <span class="settlement-settled">已结清</span>
                <strong class="settlement-settled">无需补缴或退款</strong>
              </template>
              <span>押金已收（参考）</span>
              <strong class="money">¥{{ amountText(preview.deposit_received) }}</strong>
            </div>
            <p class="help">
              押金单独统计、不并入应收；押金退还请另开退款收据。确认后服务端按同一口径重新核算并留存结算金额。
            </p>
          </section>
        </div>
        <div class="modal-foot">
          <button type="button" @click="emit('close')">取消</button>
          <button type="button" class="primary" :disabled="saving" @click="submit">确认终止</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.settlement-preview {
  margin-top: 16px;
  padding: 10px 14px;
  border: 1px solid var(--line);
  border-radius: 10px;
}
.settlement-preview h3 {
  font-size: 14px;
  margin: 0 0 8px;
}
.settlement-grid {
  display: grid;
  grid-template-columns: auto auto;
  gap: 4px 24px;
  justify-content: start;
  font-size: 13.5px;
  margin-bottom: 6px;
}
.settlement-grid .money {
  text-align: right;
}
.settlement-due {
  color: var(--danger);
  font-weight: 600;
}
.settlement-refund {
  color: var(--warn);
  font-weight: 600;
}
.settlement-settled {
  color: var(--accent, #1f6f4a);
  font-weight: 600;
}
.settlement-preview .help {
  margin: 4px 0 0;
}
</style>
