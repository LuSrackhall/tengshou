<script setup lang="ts">
// 应用外壳（阶段 1 收口）：顶栏（品牌 / 分组导航 / 统计 / 同步徽标 / 帮助）、
// 十个视图宿主、toast、Excel 导入宿主、agent 操作可见层与启动流程。
//
// 迁移前这些由 index.html + app.js 提供；现在 index.html 只保留 Vue 入口，
// tab 激活态、统计刷新与 boot 都在这里。各视图仍是原来的 Vue 域组件，DOM
// 结构与类名（topbar / tabs / meta / view active）保持不变；导航按
// 业务 / 配置 / 系统 三组展示，新手引导改由顶栏「帮助」入口再次进入。
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { getBootstrap } from "./api/endpoints";
import type { Bootstrap } from "./api/types";
import { errorMessage, subscribeDataChanged, toast } from "./bridge/app";
import LiveStatusBadge from "./components/LiveStatusBadge.vue";
import AssetsView from "./components/assets/AssetsView.vue";
import ChangelogView from "./components/changelog/ChangelogView.vue";
import ContractsView from "./components/contracts/ContractsView.vue";
import DashboardView from "./components/dashboard/DashboardView.vue";
import DataSecurityView from "./components/data/DataSecurityView.vue";
import FieldsView from "./components/fields/FieldsView.vue";
import HomeView from "./components/home/HomeView.vue";
import ExcelImportHost from "./components/imports/ExcelImportHost.vue";
import OnboardingView from "./components/onboarding/OnboardingView.vue";
import PartiesView from "./components/parties/PartiesView.vue";
import PaymentsView from "./components/payments/PaymentsView.vue";
import SealsView from "./components/seals/SealsView.vue";
import SettingsView from "./components/settings/SettingsView.vue";
import AgentActivityOverlay from "./components/shell/AgentActivityOverlay.vue";
import TemplatesView from "./components/templates/TemplatesView.vue";
import { startRealtime } from "./shell/realtime";
import { NAV_GROUPS, currentTab, switchTab } from "./shell/tabs";
import GlobalSearchDialog from "./shell/GlobalSearchDialog.vue";
import {
  installGlobalSearchShortcuts,
  openGlobalSearch,
} from "./shell/globalSearch";
import ToastHost from "./ui/ToastHost.vue";

const bootstrap = ref<Bootstrap | null>(null);
const modeReady = ref(false);
const allowLan = ref<boolean | null>(null);
const stats = computed(() => bootstrap.value?.stats ?? null);

let unsubData: (() => void) | null = null;
let unsubGlobalSearch: (() => void) | null = null;
let metaTimer: ReturnType<typeof setTimeout> | undefined;
let bootRetryTimer: ReturnType<typeof setTimeout> | undefined;
let metaRetryTimer: ReturnType<typeof setTimeout> | undefined;
let metaInFlight = 0;
let metaRetryIndex = 0;
const META_REFRESH_DEBOUNCE_MS = 120;
const META_RETRY_DELAYS_MS = [200, 600];

function cancelMetaRetry(): void {
  if (metaRetryTimer !== undefined) {
    clearTimeout(metaRetryTimer);
    metaRetryTimer = undefined;
  }
  metaRetryIndex = 0;
}

async function refreshMeta(allowRetry = false): Promise<void> {
  const seq = ++metaInFlight;
  try {
    const data = await getBootstrap();
    // 丢弃过期响应，避免慢的初始/旧请求覆盖写入后的新统计。
    if (seq !== metaInFlight) {
      return;
    }
    bootstrap.value = data;
    allowLan.value = data.allow_lan;
    modeReady.value = true;
    cancelMetaRetry();
  } catch {
    /* transient: 保留上一份统计与模式，未知态不固化为 false */
    if (
      allowRetry &&
      seq === metaInFlight &&
      metaRetryIndex < META_RETRY_DELAYS_MS.length
    ) {
      const delay = META_RETRY_DELAYS_MS[metaRetryIndex];
      metaRetryIndex += 1;
      metaRetryTimer = setTimeout(() => {
        metaRetryTimer = undefined;
        void refreshMeta(false);
      }, delay);
    }
  }
}

function retryBootstrap(): void {
  if (bootRetryTimer !== undefined) {
    clearTimeout(bootRetryTimer);
    bootRetryTimer = undefined;
  }
  cancelMetaRetry();
  void refreshMeta();
}

/** 与迁移前 flushRealtimeRefresh 一致：实体变化后合并重取统计。 */
function scheduleMetaRefresh(): void {
  if (metaTimer !== undefined) {
    clearTimeout(metaTimer);
  }
  // 新变更取消挂起的重试链，避免并发产生多次 /bootstrap。
  cancelMetaRetry();
  metaTimer = setTimeout(() => {
    metaTimer = undefined;
    void refreshMeta(true);
  }, META_REFRESH_DEBOUNCE_MS);
}

onMounted(() => {
  unsubGlobalSearch = installGlobalSearchShortcuts();
  void (async () => {
    try {
      const seq = ++metaInFlight;
      const data = await getBootstrap();
      if (seq !== metaInFlight) {
        return;
      }
      bootstrap.value = data;
      allowLan.value = data.allow_lan;
      modeReady.value = true;
      cancelMetaRetry();
    } catch (error) {
      toast(errorMessage(error), true);
      bootRetryTimer = setTimeout(() => {
        bootRetryTimer = undefined;
        void refreshMeta();
      }, 1200);
    }
    // B8：全新数据目录默认停在引导页，其它页仍一键可达。
    if (bootstrap.value?.onboarding?.show_guide) {
      switchTab("onboarding");
    }
    // 首次加载失败也启动变更流：agent 写入仍要能显示出来。
    startRealtime();
  })();
  unsubData = subscribeDataChanged((detail) => {
    const entities = detail.entities;
    // 顶栏统计包含合同/模板/相对方/公章/字段，任一实体变化都要重取；
    // 只盯合同与字段会让自助录入后的「相对方 N 个」一直停在旧值。
    if (
      entities.length === 0 ||
      entities.includes("contract") ||
      entities.includes("template") ||
      entities.includes("party") ||
      entities.includes("seal") ||
      entities.includes("field")
    ) {
      scheduleMetaRefresh();
    }
  });
});

onBeforeUnmount(() => {
  unsubGlobalSearch?.();
  unsubGlobalSearch = null;
  unsubData?.();
  unsubData = null;
  if (metaTimer !== undefined) {
    clearTimeout(metaTimer);
    metaTimer = undefined;
  }
  if (bootRetryTimer !== undefined) {
    clearTimeout(bootRetryTimer);
    bootRetryTimer = undefined;
  }
  cancelMetaRetry();
});
</script>

<template>
  <header class="topbar">
    <div class="brand">
      <span class="brand-mark" data-brand-mark aria-hidden="true">
        <svg viewBox="0 0 1024 1024" xmlns="http://www.w3.org/2000/svg">
          <rect width="1024" height="1024" rx="232" fill="#1f6f4a" />
          <path
            d="M512 810 C302 810 220 600 300 430 C380 260 640 230 760 390 C860 520 800 700 640 700 C510 700 440 600 500 500 C560 400 660 440 690 510"
            fill="none"
            stroke="#f7f2e6"
            stroke-width="76"
            stroke-linecap="round"
          />
          <circle cx="690" cy="510" r="30" fill="#e8c66a" />
        </svg>
      </span>
      <h1>腾手</h1>
      <span class="tagline">合同数据录一次，台账、模板与导出共用</span>
    </div>
    <nav class="tabs" id="tabs" aria-label="功能页">
      <div
        v-for="group in NAV_GROUPS"
        :key="group.id"
        class="tab-group"
        role="group"
        :aria-label="group.label"
      >
        <span class="tab-group-label" aria-hidden="true">{{ group.label }}</span>
        <button
          v-for="tab in group.tabs"
          :key="tab.id"
          type="button"
          :data-tab="tab.id"
          :class="{ active: currentTab === tab.id }"
          @click="switchTab(tab.id)"
        >{{ tab.label }}</button>
      </div>
    </nav>
    <div class="meta" id="meta">
      <template v-if="bootstrap">
        <span>操作者：{{ bootstrap.operator || "" }}</span>
        <span title="全部年度合同总数（不受合同台账年度筛选影响）">合同 {{ stats?.contracts || 0 }} 份（全部年度）</span>
        <span>模板 {{ bootstrap?.pdf_templates ?? 0 }} 版</span>
        <span>相对方 {{ stats?.parties || 0 }} 个</span>
        <span>公章 {{ stats?.seals || 0 }} 枚</span>
        <span title="全部实体未归档字段总数（合同/相对方/资产）">字段 {{ stats?.fields || 0 }} 个</span>
        <span v-if="stats?.expiring_contracts" class="meta-warn">
          即将到期 {{ stats.expiring_contracts }} 份
        </span>
        <span v-if="stats?.expired_contracts" class="meta-warn">
          已到期未续签 {{ stats.expired_contracts }} 份
        </span>
        <span :title="`应用版本（数据格式 v${bootstrap.schema_version || ''}）`">版本 {{ bootstrap.version || "未知" }}</span>
      </template>
    </div>
    <LiveStatusBadge />
    <button v-if="!bootstrap" type="button" class="help-entry" @click="retryBootstrap">刷新启动信息</button>
    <button
      id="globalSearchBtn"
      type="button"
      class="search-entry"
      aria-label="全局搜索"
      title="全局搜索 (Ctrl+K)"
      data-testid="global-search-trigger"
      @click="openGlobalSearch()"
    >
      <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true" focusable="false">
        <circle cx="7" cy="7" r="4.8" fill="none" stroke="currentColor" stroke-width="1.5" />
        <path d="M10.6 10.6 L14 14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
      </svg>
      <span>全局搜索</span>
      <kbd>Ctrl K</kbd>
    </button>
    <button
      type="button"
      class="help-entry"
      data-tab="onboarding"
      :class="{ active: currentTab === 'onboarding' }"
      :aria-pressed="currentTab === 'onboarding'"
      title="重新打开新手引导"
      @click="switchTab('onboarding')"
    >帮助</button>
  </header>

  <main>
    <section id="view-home" class="view" :class="{ active: currentTab === 'home' }" aria-label="工作台">
      <HomeView />
    </section>

    <section id="view-contracts" class="view" :class="{ active: currentTab === 'contracts' }" aria-label="合同台账">
      <ContractsView />
    </section>

    <section id="view-dashboard" class="view" :class="{ active: currentTab === 'dashboard' }" aria-label="履约看板">
      <DashboardView />
    </section>

    <section id="view-onboarding" class="view" :class="{ active: currentTab === 'onboarding' }" aria-label="新手引导">
      <OnboardingView />
    </section>

    <section id="view-templates" class="view" :class="{ active: currentTab === 'templates' }" aria-label="合同模板">
      <TemplatesView />
    </section>

    <section id="view-seals" class="view" :class="{ active: currentTab === 'seals' }" aria-label="公章图片">
      <SealsView />
    </section>

    <section id="view-parties" class="view" :class="{ active: currentTab === 'parties' }" aria-label="档案">
      <PartiesView :allow-lan="allowLan" :mode-ready="modeReady" />
    </section>

    <section id="view-payments" class="view" :class="{ active: currentTab === 'payments' }" aria-label="收款">
      <PaymentsView />
    </section>

    <section id="view-assets" class="view" :class="{ active: currentTab === 'assets' }" aria-label="资产档案">
      <AssetsView />
    </section>

    <section id="view-fields" class="view" :class="{ active: currentTab === 'fields' }" aria-label="字段管理">
      <FieldsView />
    </section>

    <section id="view-changelog" class="view" :class="{ active: currentTab === 'changelog' }" aria-label="变更记录">
      <ChangelogView />
    </section>

    <section id="view-data" class="view" :class="{ active: currentTab === 'data' }" aria-label="数据安全">
      <DataSecurityView />
    </section>

    <section id="view-settings" class="view" :class="{ active: currentTab === 'settings' }" aria-label="设置">
      <SettingsView :allow-lan="allowLan" :mode-ready="modeReady" />
    </section>
  </main>

  <ExcelImportHost />
  <ToastHost />
  <AgentActivityOverlay />
  <GlobalSearchDialog />
</template>

<style scoped>
/* 顶栏统计在 1280 宽、数据较多时本来就贴近换行边缘：「合同 N 份（全部年度）」
   口径后缀比原文宽约 78px，会挤得「帮助」按钮单独折行（global-search 两档视
   顶栏布局用例守护 meta 与帮助同行）。窄桌面宽度下收紧 topbar / meta 间距，
   宽度 >1400px 保持原样式；≤760px 由 app.css 的移动端规则接管。 */
@media (min-width: 761px) and (max-width: 1400px) {
  .topbar { gap: 10px; padding: 14px 20px; }
  .meta { gap: 6px; }
}
</style>
