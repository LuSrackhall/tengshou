<script setup lang="ts">
// 设置页「本单位（默认甲方）」卡片（issue #230）：展示当前 is_self 本方档案，
// 并一步跨域打开档案表单（已设置→编辑该档案；未设置→新建并预勾选本方）。
// 保存后档案域经 tengshou:data-changed（party）通知卡片刷新。
import { onBeforeUnmount, onMounted, ref } from "vue";
import { listParties } from "../../api/endpoints";
import type { Party } from "../../api/types";
import {
  errorMessage,
  openPartyFormDialog,
  subscribeDataChanged,
  subscribeTabChanged,
} from "../../bridge/app";
import { currentTab } from "../../shell/tabs";

const selfParty = ref<Party | null>(null);
const loaded = ref(false);
const errorText = ref("");

let unsubTabs: (() => void) | null = null;
let unsubData: (() => void) | null = null;

async function load(): Promise<void> {
  try {
    const data = await listParties({ limit: 500 });
    selfParty.value =
      (data.items ?? []).find((party) => party.is_self === true) ?? null;
    errorText.value = "";
  } catch (error) {
    errorText.value = errorMessage(error);
  } finally {
    loaded.value = true;
  }
}

function onModifyUnit(): void {
  if (selfParty.value) {
    openPartyFormDialog({ partyId: selfParty.value.id });
    return;
  }
  openPartyFormDialog({ initialSelf: true });
}

onMounted(() => {
  if (currentTab.value === "settings") {
    void load();
  }
  unsubTabs = subscribeTabChanged((tab) => {
    if (tab === "settings") {
      void load();
    }
  });
  unsubData = subscribeDataChanged((detail) => {
    if (currentTab.value !== "settings") {
      return;
    }
    if (detail.entities.length === 0 || detail.entities.includes("party")) {
      void load();
    }
  });
});

onBeforeUnmount(() => {
  unsubTabs?.();
  unsubTabs = null;
  unsubData?.();
  unsubData = null;
});
</script>

<template>
  <section id="unitPartyPanel" class="mcp-card">
    <h3>本单位（默认甲方）</h3>
    <p v-if="!loaded" class="hint">正在读取本单位档案…</p>
    <template v-else>
      <div v-if="errorText" id="unitPartyError" class="form-errors">
        本单位档案读取失败：{{ errorText }}
      </div>
      <p v-else-if="selfParty" id="unitPartyCurrent" class="summary">
        当前本单位：<strong id="unitPartyName">{{ selfParty.name }}</strong>
        <span class="badge self">本方</span>
      </p>
      <p v-else id="unitPartyEmpty" class="hint">尚未指定本方单位</p>
      <p class="hint">
        合同上的甲方 / 出租单位名称取自本方档案（在「档案」页把本单位档案勾选为「本方档案（我方主体，通常作为合同甲方）」）；新建合同时默认带出（未手动选择过其他甲方时优先）。
      </p>
      <button type="button" id="unitPartyEditBtn" @click="onModifyUnit">
        选择/修改本单位
      </button>
      <p v-if="!selfParty" class="hint">
        点击后将打开新建相对方弹窗并默认勾选「本方档案」；如已有单位档案，请到「档案」页编辑该档案勾选本方。
      </p>
    </template>
  </section>
</template>
