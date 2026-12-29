<script setup lang="ts">
// 设置 · MCP 连接器（阶段 1 收口）：迁移 app.js 的 loadMCPStatus /
// renderMCPPanel / setMCPWriteEnabled。
//
// 只展示状态与读写开关，不启动或停止 MCP 进程；文案、DOM 结构与迁移前一致。
// 外部 agent 写入经 tengshou:change / tengshou:data-changed 到达本页时重取。

import { onBeforeUnmount, onMounted, ref } from "vue";
import {
  getArchiveReuseSettings,
  getConverterSettings,
  getMCPStatus,
  updateArchiveReuseSettings,
  updateConverterSettings,
  updateMCPSettings,
} from "../../api/endpoints";
import type {
  ArchiveReuseSettings,
  ConverterSelection,
  MCPStatus,
} from "../../api/types";
import {
  errorMessage,
  subscribeChange,
  subscribeDataChanged,
  subscribeTabChanged,
  toast,
} from "../../bridge/app";
import { currentTab } from "../../shell/tabs";
import { LAN_MODE_STEPS } from "../../shell/lanMode";
import {
  agentActivityAnimationsEnabled,
  setAgentActivityAnimationsEnabled,
} from "../../shell/agent-activity";
import { MCP_ACTOR, fmtDate } from "../../ui/format";
import BillingRulesPanel from "./BillingRulesPanel.vue";
import ConverterPanel from "./ConverterPanel.vue";
import MCPAccessPanel from "./MCPAccessPanel.vue";
import PdfFontPanel from "./PdfFontPanel.vue";
import SettingsGroupNav from "./SettingsGroupNav.vue";
import UnitPartyCard from "./UnitPartyCard.vue";

const props = defineProps<{ allowLan: boolean | null; modeReady: boolean }>();

const status = ref<MCPStatus | null>(null);
const errorText = ref("");
const toggling = ref(false);
const archiveReuse = ref<ArchiveReuseSettings | null>(null);
const archiveReuseSaving = ref(false);
const converter = ref<ConverterSelection | null>(null);
const converterSaving = ref(false);

let unsubTabs: (() => void) | null = null;
let unsubData: (() => void) | null = null;
let unsubChanges: (() => void) | null = null;

async function load(): Promise<void> {
  try {
    status.value = await getMCPStatus();
    errorText.value = "";
  } catch (error) {
    status.value = null;
    errorText.value = errorMessage(error);
  }
}

async function loadArchiveReuse(): Promise<void> {
  try {
    archiveReuse.value = await getArchiveReuseSettings();
  } catch {
    archiveReuse.value = null;
  }
}

async function loadConverter(): Promise<void> {
  try {
    converter.value = await getConverterSettings();
  } catch {
    converter.value = null;
  }
}

/** 切换转换器（自动 / 本机可用项）：持久化后刷新生效结果与系统默认程序。 */
async function onConverterChange(mode: string): Promise<void> {
  if (converterSaving.value) {
    return;
  }
  converterSaving.value = true;
  try {
    converter.value = await updateConverterSettings({ mode });
    const label =
      converter.value.effective_label ||
      (mode === "auto" ? "自动（跟随系统默认）" : mode);
    toast(`转换器已切换：${label}（即时生效）`);
  } catch (error) {
    toast(errorMessage(error), true);
    await loadConverter();
  } finally {
    converterSaving.value = false;
  }
}

async function onArchiveReuseToggle(event: Event): Promise<void> {
  const toggle = event.target as HTMLInputElement;
  const notify = toggle.checked;
  if (
    !notify &&
    !window.confirm(
      "关闭后，建合同时不再展示「将复用档案签名/公章（来源：档案）」与回退提示；" +
        "复用功能仍然可用，会按档案静默复用，法律风险由使用者自行承担。确定关闭告知？",
    )
  ) {
    toggle.checked = true;
    return;
  }
  if (archiveReuseSaving.value) {
    return;
  }
  archiveReuseSaving.value = true;
  try {
    await updateArchiveReuseSettings({ notify });
    toast(notify ? "已开启档案复用告知（即时生效）" : "已关闭档案复用告知（仍可静默复用）");
    await loadArchiveReuse();
  } catch (error) {
    toggle.checked = !notify;
    toast(errorMessage(error), true);
  } finally {
    archiveReuseSaving.value = false;
  }
}

async function onToggle(event: Event): Promise<void> {
  const toggle = event.target as HTMLInputElement;
  const enabled = toggle.checked;
  if (
    !enabled &&
    !window.confirm(
      "关闭 MCP 写工具后，agent 只能读取数据（写工具会报错）。确认关闭？",
    )
  ) {
    toggle.checked = true;
    return;
  }
  if (toggling.value) {
    return;
  }
  toggling.value = true;
  try {
    await updateMCPSettings({ write_enabled: enabled });
    toast(enabled ? "已开启 MCP 写工具（即时生效）" : "已关闭 MCP 写工具（即时生效）");
    await load();
  } catch (error) {
    toggle.checked = !enabled;
    toast(errorMessage(error), true);
  } finally {
    toggling.value = false;
  }
}

/** 本地展示开关：只影响本机界面回放，不调用后端、不改 agent 读写权限。 */
function onAgentActivityToggle(event: Event): void {
  setAgentActivityAnimationsEnabled((event.target as HTMLInputElement).checked);
}

onMounted(() => {
  if (currentTab.value === "settings") {
    void load();
    void loadArchiveReuse();
    void loadConverter();
  }
  unsubTabs = subscribeTabChanged((tab) => {
    if (tab === "settings") {
      void load();
      void loadArchiveReuse();
      void loadConverter();
    }
  });
  unsubData = subscribeDataChanged((detail) => {
    if (currentTab.value === "settings" && detail.entities.includes("settings")) {
      void load();
      void loadArchiveReuse();
      void loadConverter();
    }
  });
  unsubChanges = subscribeChange((notice) => {
    if (currentTab.value === "settings" && notice.actor === MCP_ACTOR) {
      void load();
    }
  });
});

onBeforeUnmount(() => {
  unsubTabs?.();
  unsubTabs = null;
  unsubData?.();
  unsubData = null;
  unsubChanges?.();
  unsubChanges = null;
});
</script>

<template>
  <SettingsGroupNav />
  <section id="settings-group-contract" class="settings-group">
    <h2 class="settings-group-title">合同与单位</h2>
    <div class="mcp-grid settings-guide-grid">
      <UnitPartyCard />
      <PdfFontPanel />
    </div>
  </section>
  <section id="settings-group-billing" class="settings-group">
    <h2 class="settings-group-title">计费与签章告知</h2>
    <BillingRulesPanel />
    <div class="mcp-card">
      <h3>档案签名 / 公章复用告知</h3>
      <div class="switch-row">
        <label class="switch">
          <input
            id="archiveReuseToggle"
            type="checkbox"
            :checked="archiveReuse?.notify ?? false"
            :disabled="archiveReuse === null || archiveReuseSaving"
            @change="onArchiveReuseToggle"
          >
          <span>建合同时展示档案复用告知提示（{{ archiveReuse?.notify ? "已开启" : "已关闭" }}）</span>
        </label>
      </div>
      <p class="hint warning-list">
        风险提示：复用功能始终可用，本开关只控制是否展示告知提示。关闭后合同表单不再显示来源与回退提示，但仍会按档案静默复用签名、签名章与公章。复用档案签名、签名章与公章的法律风险由使用者自行承担，请确认已获得租户/单位授权。
      </p>
      <p class="hint">
        开启：选好租户档案后，合同表单显示「将复用档案签名/公章（来源：档案）」与「如对方不同意，请取消勾选并改用现场扫码手写」；关闭：不显示上述提示，但仍默认勾选并按档案复用，可在合同表单取消勾选改用现场扫码手写。
      </p>
      <p class="hint">
        {{ archiveReuse?.risk_notice || "设置读取失败时，合同表单按不告知处理；复用功能仍可用。" }}
      </p>
      <p class="hint">改动即时生效并写入 config.json；档案图片仍只保存在本机数据目录，变更记录仅本机内部可见。</p>
    </div>
  </section>
  <section id="settings-group-import" class="settings-group">
    <h2 class="settings-group-title">模板与导入</h2>
    <div class="mcp-grid">
      <ConverterPanel
        :selection="converter"
        :saving="converterSaving"
        @select="onConverterChange"
      />
    </div>
  </section>
  <section id="settings-group-system" class="settings-group">
    <h2 class="settings-group-title">AI 与系统</h2>
    <div id="lanModePanel" class="mcp-card lan-mode-panel">
      <h3>运行模式</h3>
      <p v-if="props.modeReady && props.allowLan !== null" class="hint">
        {{ props.allowLan ? "局域网模式（allow_lan=true）" : "仅本机模式（allow_lan=false）" }}：
        {{ props.allowLan ? "手机扫码自助建档、海报与扫码签名可用。" : "手机扫码自助建档、海报与扫码签名均不可用。" }}
      </p>
      <p v-else class="hint">运行模式读取中，暂无法确认手机扫码能力。</p>
      <p v-if="props.modeReady && props.allowLan === false" class="hint">
        切换到局域网模式：{{ LAN_MODE_STEPS }}
      </p>
      <p class="hint">修改监听地址需要重启腾手，本页不提供在线切换开关。</p>
    </div>
    <div class="toolbar">
      <span id="mcpStatusSummary" class="summary-inline">
        <template v-if="status">
          <span class="badge active">服务运行中</span>
          <span>读工具 {{ status.read_tools || 0 }} 个</span>
          <span>写工具 {{ status.write_tools || 0 }} 个</span>
        </template>
        <template v-else-if="errorText">MCP 状态不可用</template>
      </span>
      <span class="spacer"></span>
      <button type="button" id="refreshMCPStatusBtn" @click="load">刷新状态</button>
    </div>
    <p class="hint">MCP 连接器让本机 AI agent（Claude Code / Claude Desktop）读写腾手数据。连接器以 stdio 运行、只走本机回环，本面板不会启动或停止它。</p>
    <div id="mcpPanel" class="mcp-panel">
      <div v-if="errorText" class="form-errors">MCP 状态读取失败：{{ errorText }}</div>
      <div v-else-if="status" class="mcp-grid">
        <div class="mcp-card">
          <h3>连接器状态</h3>
          <dl>
            <dt>服务</dt><dd><span class="badge active">运行中</span></dd>
            <dt>连接器版本</dt><dd><code>{{ status.version || "未知" }}</code></dd>
            <dt>传输</dt><dd>stdio · 仅本机回环 · 不打开数据库</dd>
            <dt>读工具</dt><dd>{{ status.read_tools || 0 }} 个 <span class="muted">始终可用</span></dd>
            <dt>写工具</dt><dd>{{ status.write_tools || 0 }} 个 <span class="muted">新建字段 / 档案 / 合同草稿 / 生成合同 PDF，全部记入变更记录</span></dd>
            <dt>Agent 操作</dt><dd>累计 {{ status.agent_actions_total || 0 }} 次，近 24 小时 {{ status.agent_actions_recent || 0 }} 次</dd>
            <dt>最近一次</dt>
            <dd>
              <template v-if="status.last_agent_action">
                {{ status.last_agent_action.summary }}
                <span class="muted">（{{ fmtDate(status.last_agent_action.created_at) }}）</span>
              </template>
              <template v-else>还没有 agent 写入记录</template>
            </dd>
            <dt>数据目录</dt><dd><code>{{ status.data_dir || "" }}</code></dd>
          </dl>
        </div>
        <div class="mcp-card">
          <h3>读写开关</h3>
          <div class="switch-row">
            <label class="switch"><input type="checkbox" checked disabled>
              <span>读工具（默认开启）</span></label>
          </div>
          <div class="switch-row">
            <label class="switch">
              <input
                id="mcpWriteToggle"
                type="checkbox"
                :checked="status.write_enabled"
                :disabled="toggling"
                @change="onToggle"
              >
              <span>写工具（{{ status.write_enabled ? "已开启" : "已关闭" }}）</span>
            </label>
          </div>
          <p class="hint">关闭后：agent 仍可读取；写工具返回 <code>mcp_write_disabled</code>，桌面界面的写入不受影响。改动即时生效，并写入变更记录。</p>
          <p class="hint">配置文件：<code>{{ status.config_file || "config.json" }}</code>（键 <code>{{ status.settings_key || "mcp.write_enabled" }}</code>）。</p>
        </div>
        <div class="mcp-card full">
          <h3>连接说明</h3>
          <p>{{ status.connection_help || "" }}</p>
          <p class="hint">本面板只展示状态与开关，不启动或停止 MCP 进程。</p>
        </div>
        <MCPAccessPanel :status="status" />
      </div>
      <p v-else class="hint">正在读取 MCP 状态…</p>
    </div>
    <div class="mcp-grid agent-activity-grid">
      <div class="mcp-card">
        <h3>界面提示</h3>
        <div class="switch-row">
          <label class="switch">
            <input
              id="agentActivityToggle"
              type="checkbox"
              :checked="agentActivityAnimationsEnabled"
              @change="onAgentActivityToggle"
            >
            <span>显示 agent 操作动画（{{ agentActivityAnimationsEnabled ? "已开启" : "已关闭" }}）</span>
          </label>
        </div>
        <p class="hint">开启后，MCP agent 写入时界面会切到对应页面，并用模拟光标、点击波纹与目标行高亮回放这次操作；关闭后只保留顶部「agent 操作」徽标。本开关只影响本机界面的展示，不改变 agent 的读写权限。</p>
      </div>
    </div>
  </section>
</template>

<style scoped>
.lan-mode-panel {
  margin-bottom: 12px;
}
.settings-guide-grid {
  margin-bottom: 12px;
}
.settings-group {
  margin-bottom: 14px;
}
.settings-group-title {
  font-size: 16px;
  font-weight: 700;
  margin: 0 0 12px;
  padding-bottom: 6px;
  border-bottom: 1px solid var(--line);
}
.settings-group > .mcp-card {
  margin-top: 14px;
}
.settings-group:last-child {
  padding-bottom: 220px;
}
</style>
