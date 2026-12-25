<script setup lang="ts">
// 合同详情「账单」区块（REQ-011 / AC-7）：列出该合同的账单（期次/编号/周期/
// 金额/状态/生成时间），展开逐行展示明细（规则行、整月部分、折算部分、合计）
// 与生成时冻结的规则快照，提供「生成账单」与「作废」操作。
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { listContractBills, voidBill } from "../../api/endpoints";
import type { Bill, Contract, ContractDetail } from "../../api/types";
import { errorMessage, subscribeDataChanged, toast } from "../../bridge/app";
import { fmtDate } from "../../ui/format";
import GenerateBillDialog from "./GenerateBillDialog.vue";
import {
  billStatusLabel,
  billingRulesSummary,
  billingSourceLabel,
  moneyFromCents,
} from "./billingFormat";

const props = defineProps<{ contract: Contract; detail: ContractDetail }>();

const bills = ref<Bill[]>([]);
const loading = ref(true);
const errorText = ref("");
const expanded = ref<Record<string, boolean>>({});
const dialogOpen = ref(false);
const dialogSeq = ref(0);
const voidingId = ref("");
let unsubData: (() => void) | null = null;

const summaryText = computed(() => {
  const active = bills.value.filter((bill) => bill.status === "generated");
  const total = active.reduce((sum, bill) => sum + bill.amount_cents, 0);
  return `共 ${bills.value.length} 张账单 · 有效 ${active.length} 张 · 有效金额合计 ${moneyFromCents(total)}`;
});

async function load(): Promise<void> {
  try {
    const data = await listContractBills(props.contract.id);
    bills.value = data.items ?? [];
    errorText.value = "";
  } catch (error) {
    errorText.value = errorMessage(error);
  } finally {
    loading.value = false;
  }
}

function toggle(id: string): void {
  expanded.value = { ...expanded.value, [id]: !expanded.value[id] };
}

async function voidOne(bill: Bill): Promise<void> {
  if (voidingId.value) {
    return;
  }
  if (
    !window.confirm(
      `确定作废账单 ${bill.bill_no} 吗？作废后保留号码与规则快照，该周期可重新生成新账单。`,
    )
  ) {
    return;
  }
  voidingId.value = bill.id;
  try {
    await voidBill(bill.id);
    toast(`账单已作废：${bill.bill_no}`);
    await load();
  } catch (error) {
    toast(errorMessage(error), true);
  } finally {
    voidingId.value = "";
  }
}

function openDialog(): void {
  dialogSeq.value += 1;
  dialogOpen.value = true;
}

function closeDialog(): void {
  dialogOpen.value = false;
}

async function onGenerated(): Promise<void> {
  dialogOpen.value = false;
  await load();
}

function detailKindLabel(kind: string): string {
  switch (kind) {
    case "rule":
      return "规则行";
    case "full_month":
      return "整月部分";
    case "prorated":
      return "折算部分";
    case "daily":
      return "按日累计";
    case "termination_full_month":
      return "退租末期整月";
    case "tail_adjustment":
      return "尾差调整";
    case "total":
      return "合计";
    default:
      return kind;
  }
}

onMounted(() => {
  void load();
  unsubData = subscribeDataChanged((detail) => {
    if (
      detail.entities.length === 0 ||
      detail.entities.includes("bill") ||
      detail.entities.includes("contract")
    ) {
      void load();
    }
  });
});

onBeforeUnmount(() => {
  unsubData?.();
  unsubData = null;
});
</script>

<template>
  <section id="contractBills" class="form-section contract-bills">
    <div class="contract-bills-head">
      <h3>账单</h3>
      <span id="contractBillsSummary" class="summary-inline">{{ summaryText }}</span>
      <span class="spacer"></span>
      <button type="button" id="generateBillBtn" class="primary" @click="openDialog">
        生成账单
      </button>
    </div>
    <div v-if="errorText" class="form-errors">{{ errorText }}</div>
    <div class="table-wrap">
      <table id="contractBillsTable" class="data-table">
        <thead>
          <tr>
            <th>期次</th>
            <th>编号</th>
            <th>周期</th>
            <th>金额</th>
            <th>状态</th>
            <th>生成时间</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <template v-for="bill in bills" :key="bill.id">
            <tr :data-bill-no="bill.bill_no" :data-bill-status="bill.status">
              <td>{{ bill.period_index }}</td>
              <td class="bill-no">{{ bill.bill_no }}</td>
              <td>{{ bill.period_start }} ～ {{ bill.period_end }}</td>
              <td class="money">{{ moneyFromCents(bill.amount_cents) }}</td>
              <td>
                <span class="badge" :class="bill.status === 'voided' ? 'terminated' : 'active'">
                  {{ billStatusLabel(bill.status) }}
                </span>
              </td>
              <td>{{ fmtDate(bill.created_at) }}</td>
              <td>
                <div class="actions">
                  <button
                    type="button"
                    class="bill-detail-toggle"
                    :aria-expanded="Boolean(expanded[bill.id])"
                    @click="toggle(bill.id)"
                  >
                    {{ expanded[bill.id] ? "收起明细" : "展开明细" }}
                  </button>
                  <button
                    v-if="bill.status === 'generated'"
                    type="button"
                    class="danger"
                    :disabled="voidingId === bill.id"
                    @click="voidOne(bill)"
                  >
                    {{ voidingId === bill.id ? "作废中…" : "作废" }}
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="expanded[bill.id]" class="bill-detail-row">
              <td colspan="7">
                <div class="bill-detail">
                  <table class="data-table bill-detail-table">
                    <thead>
                      <tr>
                        <th>项目</th>
                        <th>天数</th>
                        <th>分母</th>
                        <th>单价</th>
                        <th>金额</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr v-for="(line, index) in bill.detail" :key="index" :data-kind="line.kind">
                        <td class="wrap">
                          <span class="detail-kind">{{ detailKindLabel(line.kind) }}</span>
                          {{ line.label }}
                        </td>
                        <td>{{ line.days ?? "—" }}</td>
                        <td>{{ line.denominator ?? "—" }}</td>
                        <td>{{ line.rate_cents ? moneyFromCents(line.rate_cents) : "—" }}</td>
                        <td class="money">
                          {{ line.kind === "rule" ? "—" : moneyFromCents(line.amount_cents) }}
                        </td>
                      </tr>
                    </tbody>
                  </table>
                  <p class="bill-snapshot-note">
                    规则快照（生成时冻结）：{{ billingRulesSummary(bill.rule_snapshot.rules) }}
                    （来源：{{ billingSourceLabel(bill.rule_snapshot.source) }}）
                  </p>
                  <p v-if="bill.note" class="hint">备注：{{ bill.note }}</p>
                </div>
              </td>
            </tr>
          </template>
          <tr v-if="!bills.length">
            <td class="empty" colspan="7">
              {{ loading ? "正在读取账单…" : "该合同还没有账单。点击「生成账单」按计费规则生成。" }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="help">
      账单金额由计费规则与明细计算得出，不可手改。明细逐行展示计算过程（规则行、整月部分、折算部分、合计）；规则快照在生成时冻结，后续改配置不影响已生成账单。
    </p>
  </section>
  <GenerateBillDialog
    v-if="dialogOpen"
    :key="dialogSeq"
    :contract="contract"
    @close="closeDialog"
    @generated="onGenerated"
  />
</template>

<style scoped>
.contract-bills {
  margin-top: 16px;
}
.contract-bills-head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
}
.contract-bills-head h3 {
  font-size: 15px;
}
.contract-bills-head .spacer {
  flex: 1;
}
.bill-no {
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}
.bill-detail {
  padding: 4px 0 8px;
}
.bill-detail-table {
  min-width: 0;
  font-size: 13px;
}
.detail-kind {
  display: inline-block;
  margin-right: 6px;
  font-weight: 600;
}
.bill-snapshot-note {
  margin: 8px 0 0;
  font-size: 12.5px;
  color: var(--muted);
}
</style>
