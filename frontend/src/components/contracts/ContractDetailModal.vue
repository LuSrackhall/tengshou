<script setup lang="ts">
// 合同只读详情视图（issue #261）：点击台账合同编号后展示权威只读摘要，
// 不渲染任何表单控件与写入/管理操作；底部仅「关闭」与「编辑合同」。
import { computed, onBeforeUnmount, onMounted } from "vue";
import type { Contract, ContractDetail, FieldDefinition, Party } from "../../api/types";
import { terminationReasonLabel } from "../../ui/format";
import { buildDetailSummary } from "./detailSummary";
import { contractFieldValue } from "./format";

const props = defineProps<{
  contract: Contract;
  detail: ContractDetail | null;
  fields: FieldDefinition[];
  parties: Party[];
}>();

const emit = defineEmits<{
  close: [];
  edit: [contract: Contract];
}>();

const summary = computed(() =>
  buildDetailSummary(props.contract, props.detail, props.fields, props.parties),
);

function extraValue(field: FieldDefinition): string {
  const text = contractFieldValue(summary.value.display, field, props.parties).text;
  return text === "" || text === "undefined" || text === "NaN" ? "—" : text;
}

function onKeydown(event: KeyboardEvent): void {
  // 仅关闭自身；编辑弹窗与详情弹窗互斥，不会两次响应同一次按键。
  if (event.key === "Escape") {
    event.stopPropagation();
    emit("close");
  }
}

onMounted(() => {
  window.addEventListener("keydown", onKeydown, true);
});

onBeforeUnmount(() => {
  window.removeEventListener("keydown", onKeydown, true);
});
</script>

<template>
  <Teleport to="body">
    <div class="modal-backdrop">
      <div
        class="modal wide"
        role="dialog"
        aria-modal="true"
        data-contract-detail="readonly"
        :aria-label="`查看合同 · ${summary.display.contract_no}`"
      >
        <div class="modal-head">
          <h2>查看合同 · {{ summary.display.contract_no }}</h2>
          <button type="button" class="close" aria-label="关闭" @click="emit('close')">×</button>
        </div>
        <div class="modal-body">
          <section class="contract-detail-summary">
            <div class="detail-hero">
              <span class="mono detail-no">{{ summary.display.contract_no }}</span>
              <span class="badge" :class="summary.display.status">{{ summary.statusText }}</span>
              <span v-if="summary.expiryText" class="badge expiry" :class="summary.display.expiry_state">
                {{ summary.expiryText }}
              </span>
              <span class="detail-signed">签订日期：{{ summary.signedOn }}</span>
            </div>
            <p class="detail-title">{{ summary.title }}</p>
            <dl class="detail-grid">
              <div><dt>租赁期</dt><dd>{{ summary.leaseText }}</dd></div>
              <div>
                <dt>合同金额</dt>
                <dd>{{ summary.amountText }}<span v-if="summary.amountAuto" class="badge auto">自动</span></dd>
              </div>
              <div><dt>相对方</dt><dd>{{ summary.partyBName }}</dd></div>
              <div><dt>甲方</dt><dd>{{ summary.partyAName }}</dd></div>
              <div><dt>租赁资产</dt><dd>{{ summary.assetText }}</dd></div>
              <div><dt>押金</dt><dd>{{ summary.depositText }}</dd></div>
            </dl>
            <div v-if="summary.display.status === 'terminated'" class="detail-termination">
              <span>终止日期：{{ summary.display.terminated_on || "—" }}</span>
              <span v-if="summary.display.termination_reason">终止原因：{{ terminationReasonLabel(summary.display.termination_reason) }}</span>
              <span v-if="summary.display.termination_note">备注：{{ summary.display.termination_note }}</span>
            </div>
          </section>
          <section v-if="summary.extraFields.length" class="detail-extra">
            <h3>其他约定</h3>
            <dl class="detail-grid">
              <div v-for="field in summary.extraFields" :key="field.key">
                <dt>{{ field.label }}</dt>
                <dd>{{ extraValue(field) }}</dd>
              </div>
            </dl>
          </section>
        </div>
        <div class="modal-foot">
          <button type="button" id="contractDetailCloseBtn" @click="emit('close')">关闭</button>
          <button type="button" class="primary" data-action="edit" @click="emit('edit', summary.display)">编辑合同</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.contract-detail-summary {
  padding: 16px 18px;
  border: 1px solid var(--line);
  border-radius: 12px;
  background: color-mix(in srgb, var(--ink) 2%, var(--card));
}
.detail-hero { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.detail-no { font-size: 15px; font-weight: 700; }
.detail-signed { color: var(--muted); font-size: 13px; }
.detail-title { margin: 10px 0 14px; font-size: 15px; font-weight: 600; }
.detail-grid {
  display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px 18px; margin: 0;
}
.detail-grid dt { color: var(--muted); font-size: 12px; margin-bottom: 4px; }
.detail-grid dd { margin: 0; font-size: 13.5px; line-height: 1.5; white-space: normal; word-break: break-word; }
.detail-grid .badge.auto { margin-left: 6px; }
.detail-termination {
  display: flex; gap: 16px; flex-wrap: wrap; margin-top: 14px;
  padding-top: 12px; border-top: 1px solid var(--line); font-size: 13px; color: var(--muted);
}
.detail-extra { margin-top: 18px; }
.detail-extra h3 { font-size: 14px; margin: 0 0 12px; }
</style>
