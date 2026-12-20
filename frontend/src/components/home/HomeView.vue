<script setup lang="ts">
// 工作台首页（默认落地页）：一屏开始干活。
//
// 顶部 hero 的时段问候 + 两个大主按钮（新建合同 / 记一笔收款）；核心数字卡
// 对齐 getPerformanceDashboard 的 summary 与 bootstrap.stats；资产现状来自
// listAssets 的 lease_status；今日待办与最近合同点行经桥打开对应合同；
// 常用页签快捷入口。数据变更后 350ms 防抖自动重取，切回工作台立即刷新。
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { getBootstrap, getPerformanceDashboard, listAssets } from "../../api/endpoints";
import type { Asset, Bootstrap, ContractPerformance, PerformanceSummary } from "../../api/types";
import {
  errorMessage,
  openContractForm,
  openNewPaymentForm,
  subscribeDataChanged,
  switchTab,
  toast,
} from "../../bridge/app";
import { currentTab } from "../../shell/tabs";
import { money } from "../../ui/format";
import { actionStateLabel } from "../dashboard/format";

interface HomeKpi {
  key: string;
  label: string;
  value: string;
  raw: number;
  tone?: "accent" | "danger" | "warn";
}

const bootstrap = ref<Bootstrap | null>(null);
const summary = ref<PerformanceSummary | null>(null);
const items = ref<ContractPerformance[]>([]);
const assets = ref<Asset[]>([]);
const loaded = ref(false);

let loadSeq = 0;
let reloadTimer: ReturnType<typeof setTimeout> | undefined;
let unsubData: (() => void) | null = null;

const operator = computed(() => bootstrap.value?.operator?.trim() ?? "");
const isEmpty = computed(() => (bootstrap.value?.stats.contracts ?? 0) === 0);
const greeting = computed(() => {
  const raw = bootstrap.value?.now ? new Date(bootstrap.value.now) : new Date();
  const hour = Number.isNaN(raw.getTime()) ? new Date().getHours() : raw.getHours();
  const word =
    hour < 5 ? "夜深了" : hour < 11 ? "早上好" : hour < 13 ? "中午好" : hour < 18 ? "下午好" : "晚上好";
  return operator.value ? `${word}，${operator.value}` : word;
});

const kpis = computed<HomeKpi[]>(() => {
  const amounts = summary.value?.amounts;
  const counts = summary.value?.action_counts;
  const stats = bootstrap.value?.stats;
  return [
    { key: "due-receivable", label: "到期应收", value: money(amounts?.due_receivable ?? 0), raw: amounts?.due_receivable ?? 0, tone: "accent" },
    { key: "received", label: "已收", value: money(amounts?.received ?? 0), raw: amounts?.received ?? 0 },
    { key: "month-received", label: "本月实收", value: money(amounts?.month_received ?? 0), raw: amounts?.month_received ?? 0, tone: "accent" },
    { key: "outstanding", label: "欠款", value: money(amounts?.outstanding ?? 0), raw: amounts?.outstanding ?? 0, tone: "danger" },
    { key: "collect", label: "待收", value: String(counts?.collect ?? 0), raw: counts?.collect ?? 0, tone: "warn" },
    { key: "renew", label: "待续签", value: String(counts?.renew ?? 0), raw: counts?.renew ?? 0, tone: "warn" },
    { key: "renew-and-collect", label: "待续签+待收款", value: String(counts?.renew_and_collect ?? 0), raw: counts?.renew_and_collect ?? 0, tone: "danger" },
    { key: "expiring-contracts", label: "即将到期", value: String(stats?.expiring_contracts ?? 0), raw: stats?.expiring_contracts ?? 0, tone: "warn" },
    { key: "expired-contracts", label: "已到期未续签", value: String(stats?.expired_contracts ?? 0), raw: stats?.expired_contracts ?? 0, tone: "danger" },
  ];
});

const todoItems = computed(() => items.value.filter((item) => item.action_state !== "none"));
const recentItems = computed(() =>
  [...items.value]
    .sort((a, b) => (b.contract.created_at ?? "").localeCompare(a.contract.created_at ?? ""))
    .slice(0, 4),
);

const rentedCount = computed(() => assets.value.filter((asset) => asset.lease_status === "rented").length);
const vacantCount = computed(() => assets.value.filter((asset) => asset.lease_status === "vacant").length);
const rentedMonthlyRent = computed(() => summary.value?.amounts.rented_monthly_rent ?? 0);
const expiringAssets = computed(() =>
  assets.value
    .filter((asset) => typeof asset.days_remaining === "number")
    .sort((a, b) => (a.days_remaining ?? 0) - (b.days_remaining ?? 0))
    .slice(0, 4),
);

function daysText(days: number | undefined): string {
  if (days === undefined) return "—";
  if (days < 0) return `已过期 ${Math.abs(days)} 天`;
  if (days === 0) return "今天到期";
  return `剩 ${days} 天`;
}

function daysTone(days: number | undefined): string {
  if (days === undefined) return "";
  if (days < 0) return "overdue";
  if (days <= 7) return "soon";
  return "";
}

const quickLinks = [
  { tab: "contracts", label: "合同台账", hint: "查看与录入合同" },
  { tab: "dashboard", label: "履约看板", hint: "应收与履行状态" },
  { tab: "payments", label: "收款", hint: "收据与收款记录" },
  { tab: "assets", label: "资产档案", hint: "房产与租赁状态" },
];

async function fetchData(): Promise<void> {
  const seq = ++loadSeq;
  try {
    const [boot, board, assetList] = await Promise.all([
      getBootstrap(),
      getPerformanceDashboard({ limit: 500 }),
      listAssets({ limit: 500 }),
    ]);
    if (seq !== loadSeq) return;
    bootstrap.value = boot;
    summary.value = board.summary;
    items.value = board.items ?? [];
    assets.value = assetList.items ?? [];
    loaded.value = true;
  } catch (error) {
    if (seq !== loadSeq) return;
    loaded.value = true;
    toast(errorMessage(error), true);
  }
}

function scheduleFetch(delay: number): void {
  if (reloadTimer !== undefined) clearTimeout(reloadTimer);
  reloadTimer = setTimeout(() => {
    reloadTimer = undefined;
    void fetchData();
  }, delay);
}

function newContract(): void {
  switchTab("contracts");
  openContractForm(null);
}

function newPayment(): void {
  switchTab("payments");
  openNewPaymentForm();
}

function openContract(item: ContractPerformance): void {
  switchTab("contracts");
  openContractForm(item.contract);
}

function go(tab: string): void {
  switchTab(tab);
}

watch(currentTab, (tab) => {
  if (tab === "home") void fetchData();
});

onMounted(() => {
  void fetchData();
  unsubData = subscribeDataChanged((detail) => {
    if (currentTab.value !== "home") return;
    const entities = detail.entities;
    if (
      entities.length === 0 ||
      entities.includes("contract") ||
      entities.includes("payment") ||
      entities.includes("party") ||
      entities.includes("asset")
    ) {
      scheduleFetch(350);
    }
  });
});

onBeforeUnmount(() => {
  unsubData?.();
  unsubData = null;
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
    reloadTimer = undefined;
  }
});
</script>

<template>
  <div class="home-view">
    <section class="home-hero" aria-label="工作台首页">
      <div class="home-hero-copy">
        <p class="home-kicker">今日工作台</p>
        <h2 id="homeGreeting" class="home-greeting">{{ greeting }}</h2>
        <p class="home-hero-sub">签合同、记收款、看资产现状，一屏开始今天的工作。</p>
      </div>
      <div class="home-hero-actions">
        <button id="homeNewContractBtn" type="button" class="home-main-btn" aria-label="新建合同" @click="newContract">
          <span class="home-main-btn-title">新建合同</span>
          <span class="home-main-btn-sub" aria-hidden="true">从模板开始签一份新合同</span>
        </button>
        <button id="homeNewPaymentBtn" type="button" class="home-main-btn" aria-label="记一笔收款" @click="newPayment">
          <span class="home-main-btn-title">记一笔收款</span>
          <span class="home-main-btn-sub" aria-hidden="true">登记租金、押金等收款</span>
        </button>
      </div>
    </section>

    <template v-if="loaded">
      <section v-if="isEmpty" class="home-empty-guide" data-home-empty-guide aria-label="空数据起步指引">
        <p class="home-kicker">开始使用</p>
        <h3>还没有合同数据，从第一份合同开始</h3>
        <p class="home-empty-note">跟着新手引导走一遍，或直接新建第一份合同。</p>
        <div class="home-empty-actions">
          <button type="button" id="homeStartGuideBtn" class="primary" @click="go('onboarding')">从新手引导开始</button>
          <button type="button" id="homeFirstContractBtn" @click="newContract">新建第一份合同</button>
        </div>
      </section>

      <template v-else>
        <section class="home-kpis" aria-label="核心数字">
          <div v-for="item in kpis" :key="item.key" class="home-kpi" :data-home-kpi="item.key" :data-home-kpi-raw="item.raw">
            <span class="home-kpi-label">{{ item.label }}</span>
            <strong class="home-kpi-value" :class="item.tone ? `tone-${item.tone}` : ''">{{ item.value }}</strong>
          </div>
        </section>

        <div class="home-grid">
          <section class="home-panel" aria-label="资产现状">
            <div class="home-panel-head">
              <h3>资产现状</h3>
              <span class="home-panel-hint">按资产档案实时统计</span>
            </div>
            <div class="home-asset-stats">
              <div class="home-asset-stat" data-home-asset-stat="rented">
                <span>在租</span><strong>{{ rentedCount }}</strong>
              </div>
              <div class="home-asset-stat" data-home-asset-stat="vacant">
                <span>空置</span><strong>{{ vacantCount }}</strong>
              </div>
              <div class="home-asset-stat" data-home-asset-stat="rented-monthly-rent">
                <span>在租月租金</span><strong>{{ money(rentedMonthlyRent) }}</strong>
              </div>
            </div>
            <h4 class="home-subhead">最近到期资产</h4>
            <ul class="home-asset-list">
              <li v-for="asset in expiringAssets" :key="asset.id" class="home-asset-row" data-home-expiring-asset :data-asset-id="asset.id">
                <span class="home-asset-name">{{ asset.name }}</span>
                <span class="home-asset-tenant">{{ asset.current_party_b_name || "—" }}</span>
                <span class="home-asset-days" :class="daysTone(asset.days_remaining)">{{ daysText(asset.days_remaining) }}</span>
              </li>
              <li v-if="!expiringAssets.length" class="home-empty-note">暂无到期资产</li>
            </ul>
          </section>

          <section class="home-panel" aria-label="今日待办">
            <div class="home-panel-head">
              <h3>今日待办</h3>
              <span class="home-panel-hint">{{ todoItems.length }} 项</span>
            </div>
            <p v-if="!todoItems.length" class="home-empty-note">今天没有待办</p>
            <ul v-else class="home-todo-list">
              <li v-for="item in todoItems.slice(0, 5)" :key="item.contract.id">
                <button type="button" class="home-todo-row" :data-home-todo="item.contract.id" @click="openContract(item)">
                  <span class="home-todo-no">{{ item.contract.contract_no }}</span>
                  <span class="home-todo-name">{{ item.tenant_name || "—" }}</span>
                  <span class="home-todo-action">{{ actionStateLabel(item.action_state) }}</span>
                </button>
              </li>
            </ul>
          </section>
        </div>

        <div class="home-grid home-grid-bottom">
          <section class="home-panel" aria-label="最近合同">
            <div class="home-panel-head"><h3>最近合同</h3></div>
            <ul class="home-recent-list">
              <li v-for="item in recentItems" :key="item.contract.id">
                <button type="button" class="home-recent-row" :data-home-recent="item.contract.id" @click="openContract(item)">
                  <span class="home-recent-no">{{ item.contract.contract_no }}</span>
                  <span class="home-recent-title">{{ item.contract.title }}</span>
                  <span class="home-recent-tenant">{{ item.tenant_name || "—" }}</span>
                </button>
              </li>
              <li v-if="!recentItems.length" class="home-empty-note">暂无合同</li>
            </ul>
          </section>
        </div>
      </template>

      <section class="home-panel" aria-label="常用页签快捷入口">
        <div class="home-panel-head"><h3>常用页签</h3></div>
        <div class="home-quick-links">
          <button v-for="link in quickLinks" :key="link.tab" type="button" class="home-quick" :data-home-quick="link.tab" @click="go(link.tab)">
            <span class="home-quick-label">{{ link.label }}</span>
            <span class="home-quick-hint">{{ link.hint }}</span>
          </button>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.home-view { display: grid; gap: 16px; }

.home-hero {
  display: flex; align-items: center; justify-content: space-between; gap: 20px 28px; flex-wrap: wrap;
  padding: 24px 28px; border: 1px solid var(--line); border-radius: 18px;
  background: linear-gradient(120deg, var(--accent-soft) 0%, var(--card) 60%);
}
.home-hero-copy { min-width: 260px; }
.home-kicker { margin: 0; color: var(--accent); font-size: 12px; font-weight: 700; letter-spacing: .12em; }
.home-greeting { margin: 6px 0 4px; font-size: 32px; line-height: 1.2; letter-spacing: .01em; }
.home-hero-sub { margin: 0; color: var(--muted); font-size: 14px; }
.home-hero-actions { display: flex; gap: 12px; flex-wrap: wrap; }
.home-main-btn {
  display: flex; flex-direction: column; align-items: flex-start; justify-content: center; gap: 2px;
  min-width: 190px; min-height: 72px; padding: 12px 22px;
  border-radius: 14px; border-color: var(--accent); background: var(--accent); color: var(--accent-ink);
  font-size: 22px; font-weight: 800; box-shadow: 0 8px 20px color-mix(in srgb, var(--accent) 28%, transparent);
}
.home-main-btn:hover { transform: translateY(-1px); }
.home-main-btn-title { font-size: 22px; font-weight: 800; }
.home-main-btn-sub { font-size: 12px; font-weight: 500; opacity: .82; }

.home-kpis { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
.home-kpi { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 10px 16px; display: flex; flex-direction: column; gap: 1px; }
.home-kpi-label { color: var(--muted); font-size: 12.5px; }
.home-kpi-value { font-size: 26px; font-weight: 800; font-variant-numeric: tabular-nums; line-height: 1.25; }
.home-kpi-value.tone-accent { color: var(--accent); }
.home-kpi-value.tone-danger { color: var(--danger); }
.home-kpi-value.tone-warn { color: var(--warn); }

.home-grid { display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr); gap: 16px; }
.home-grid-bottom { align-items: start; }
.home-panel { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 14px 18px; min-width: 0; }
.home-panel-head { display: flex; align-items: baseline; gap: 10px; }
.home-panel-head h3 { font-size: 16px; }
.home-panel-hint { color: var(--muted); font-size: 12.5px; margin-left: auto; }
.home-subhead { margin: 12px 0 6px; font-size: 12.5px; color: var(--muted); font-weight: 600; letter-spacing: .04em; }
.home-empty-note { color: var(--muted); font-size: 13px; margin: 8px 0; }

.home-asset-stats { display: flex; gap: 10px; flex-wrap: wrap; margin-top: 8px; }
.home-asset-stat { flex: 1; min-width: 100px; display: flex; flex-direction: column; gap: 1px; padding: 8px 12px; border: 1px solid var(--line); border-radius: 10px; background: var(--bg); }
.home-asset-stat span { color: var(--muted); font-size: 12px; }
.home-asset-stat strong { font-size: 20px; font-weight: 700; font-variant-numeric: tabular-nums; }
.home-asset-list, .home-todo-list, .home-recent-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 4px; }
.home-asset-row { display: flex; align-items: baseline; gap: 10px; padding: 5px 0; border-top: 1px solid var(--line); font-size: 13px; }
.home-asset-name { font-weight: 600; }
.home-asset-tenant { color: var(--muted); font-size: 12.5px; }
.home-asset-days { margin-left: auto; font-variant-numeric: tabular-nums; font-size: 12.5px; }
.home-asset-days.overdue { color: var(--danger); font-weight: 600; }
.home-asset-days.soon { color: var(--warn); font-weight: 600; }

.home-todo-row, .home-recent-row { width: 100%; text-align: left; display: flex; align-items: baseline; gap: 8px; border: 0; border-top: 1px solid var(--line); border-radius: 0; padding: 6px 2px; min-height: 30px; background: transparent; }
.home-todo-row:hover, .home-recent-row:hover { background: var(--accent-soft); }
.home-todo-no, .home-recent-no { font-variant-numeric: tabular-nums; font-weight: 600; font-size: 12.5px; }
.home-todo-name, .home-recent-tenant { color: var(--muted); font-size: 12.5px; }
.home-todo-action { margin-left: auto; font-size: 12px; color: var(--danger); font-weight: 600; white-space: nowrap; }
.home-recent-title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; }

.home-quick-links { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; margin-top: 8px; }
.home-quick { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 10px 14px; border-radius: 10px; text-align: left; }
.home-quick-label { font-size: 14px; font-weight: 700; }
.home-quick-hint { color: var(--muted); font-size: 12px; }

.home-empty-guide { background: var(--card); border: 1px dashed color-mix(in srgb, var(--accent) 45%, var(--line)); border-radius: 14px; padding: 20px 24px; }
.home-empty-guide h3 { margin: 4px 0; font-size: 20px; }
.home-empty-actions { display: flex; gap: 10px; flex-wrap: wrap; margin-top: 10px; }

@media (max-width: 1000px) {
  .home-kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .home-grid { grid-template-columns: 1fr; }
  .home-quick-links { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
