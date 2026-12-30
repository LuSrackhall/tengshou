<script setup lang="ts">
// 全局搜索弹层（issue #238）：复用既有 typed 列表 API 并发查询，
// 按「相对方 / 合同 / 资产」分组展示摘要，点击结果跳 tab 并派发定位事件。
import { nextTick, onBeforeUnmount, ref, watch } from "vue";
import { listAssets, listContracts, listParties } from "../api/endpoints";
import type { Asset, Contract, Party } from "../api/types";
import { requestLocateEntity, type LocateEntityDetail } from "./events";
import {
  closeGlobalSearch,
  globalSearchOpen,
  setPendingLocate,
} from "./globalSearch";
import { switchTab } from "./tabs";

const MAX_PER_GROUP = 8;
const DEBOUNCE_MS = 220;

interface GroupState<T> {
  items: T[];
  total: number;
  loading: boolean;
  error: boolean;
}

function emptyGroup<T>(): GroupState<T> {
  return { items: [], total: 0, loading: false, error: false };
}

const keyword = ref("");
const parties = ref<GroupState<Party>>(emptyGroup());
const contracts = ref<GroupState<Contract>>(emptyGroup());
const assets = ref<GroupState<Asset>>(emptyGroup());
const inputEl = ref<HTMLInputElement | null>(null);

let debounceTimer: ReturnType<typeof setTimeout> | undefined;
let abortController: AbortController | null = null;
let querySeq = 0;

const hasAnyResult = () =>
  parties.value.items.length > 0 ||
  contracts.value.items.length > 0 ||
  assets.value.items.length > 0;
const allFailed = () =>
  parties.value.error && contracts.value.error && assets.value.error;
const anyLoading = () =>
  parties.value.loading || contracts.value.loading || assets.value.loading;

function resetGroups(): void {
  parties.value = emptyGroup();
  contracts.value = emptyGroup();
  assets.value = emptyGroup();
}

function clearAsyncWork(): void {
  if (debounceTimer !== undefined) {
    clearTimeout(debounceTimer);
    debounceTimer = undefined;
  }
  abortController?.abort();
  abortController = null;
  querySeq += 1;
}

async function runQuery(raw: string): Promise<void> {
  const q = raw.trim();
  clearAsyncWork();
  if (!q || !globalSearchOpen.value) {
    resetGroups();
    return;
  }
  const seq = ++querySeq;
  const controller = new AbortController();
  abortController = controller;
  const signal = controller.signal;
  parties.value = { ...emptyGroup<Party>(), loading: true };
  contracts.value = { ...emptyGroup<Contract>(), loading: true };
  assets.value = { ...emptyGroup<Asset>(), loading: true };

  const [partyResult, contractResult, assetResult] = await Promise.allSettled([
    listParties({ q, limit: 500 }, { signal }),
    listContracts({ q, limit: 500 }, { signal }),
    listAssets({ q, limit: 500 }, { signal }),
  ]);
  if (seq !== querySeq || !globalSearchOpen.value) {
    return;
  }
  if (partyResult.status === "fulfilled") {
    parties.value = {
      items: partyResult.value.items ?? [],
      total: partyResult.value.total ?? 0,
      loading: false,
      error: false,
    };
  } else {
    parties.value = { ...emptyGroup<Party>(), error: true };
  }
  if (contractResult.status === "fulfilled") {
    contracts.value = {
      items: contractResult.value.items ?? [],
      total: contractResult.value.total ?? 0,
      loading: false,
      error: false,
    };
  } else {
    contracts.value = { ...emptyGroup<Contract>(), error: true };
  }
  if (assetResult.status === "fulfilled") {
    assets.value = {
      items: assetResult.value.items ?? [],
      total: assetResult.value.total ?? 0,
      loading: false,
      error: false,
    };
  } else {
    assets.value = { ...emptyGroup<Asset>(), error: true };
  }
}

watch(keyword, (value) => {
  if (debounceTimer !== undefined) {
    clearTimeout(debounceTimer);
  }
  if (!value.trim()) {
    clearAsyncWork();
    resetGroups();
    return;
  }
  debounceTimer = setTimeout(() => {
    debounceTimer = undefined;
    void runQuery(value);
  }, DEBOUNCE_MS);
});

watch(globalSearchOpen, (open) => {
  if (open) {
    keyword.value = "";
    resetGroups();
    void nextTick(() => inputEl.value?.focus());
    return;
  }
  clearAsyncWork();
  keyword.value = "";
  resetGroups();
});

function partySubtitle(party: Party): string {
  const kind = party.kind === "person" ? "个人" : "单位";
  const doc = party.id_number ? ` · ${party.id_number}` : "";
  return `${kind}${doc}`;
}

function contractSubtitle(contract: Contract): string {
  return `${contract.year} 年 · ${contract.title} · ${contract.status === "active" ? "生效" : contract.status === "draft" ? "草稿" : contract.status === "terminated" ? "已终止" : "归档"}`;
}

function assetSubtitle(asset: Asset): string {
  const parts = [asset.name];
  const address = typeof asset.data.address === "string" ? asset.data.address : "";
  const room = typeof asset.data.room_no === "string" ? asset.data.room_no : "";
  const detail = [address, room].filter(Boolean).join(" ");
  if (detail) {
    parts.push(detail);
  }
  return parts.join(" · ");
}

async function selectResult(detail: LocateEntityDetail): Promise<void> {
  setPendingLocate(detail);
  closeGlobalSearch();
  switchTab(detail.kind === "party" ? "parties" : detail.kind === "asset" ? "assets" : "contracts");
  await nextTick();
  requestLocateEntity(detail);
}

onBeforeUnmount(() => {
  clearAsyncWork();
});
</script>

<template>
  <Teleport to="body">
    <div
      v-if="globalSearchOpen"
      class="modal-backdrop global-search-dialog"
      @click.self="closeGlobalSearch()"
    >
      <div class="modal global-search-modal" role="dialog" aria-modal="true" aria-label="全局搜索">
        <div class="modal-head">
          <h2>全局搜索</h2>
          <button type="button" class="close" aria-label="关闭" @click="closeGlobalSearch()">×</button>
        </div>
        <div class="modal-body">
          <input
            id="globalSearchInput"
            ref="inputEl"
            v-model="keyword"
            type="search"
            aria-label="搜索合同、租户/相对方、资产"
            placeholder="搜索合同号、租户/相对方名称或资产名"
            autocomplete="off"
          >
          <div v-if="!keyword.trim()" class="global-search-hint">
            输入租户/相对方名称、合同号或资产名
          </div>
          <div v-else-if="anyLoading()" class="global-search-status">搜索中…</div>
          <div
            v-else-if="allFailed()"
            class="global-search-status global-search-error"
          >加载失败</div>
          <div
            v-else-if="!hasAnyResult()"
            class="global-search-status"
          >没有匹配的合同/相对方/资产</div>
          <template v-else>
            <section class="global-search-group" aria-label="相对方">
              <h3>相对方</h3>
              <div v-if="parties.error" class="global-search-error">加载失败</div>
              <template v-else>
                <button
                  v-for="party in parties.items.slice(0, MAX_PER_GROUP)"
                  :key="party.id"
                  type="button"
                  class="global-search-item"
                  @click="selectResult({ kind: 'party', id: party.id })"
                >
                  <strong>{{ party.name }}</strong>
                  <span>{{ partySubtitle(party) }}</span>
                </button>
                <div
                  v-if="parties.total > MAX_PER_GROUP"
                  class="global-search-truncate"
                >仅显示前 8 条，共 {{ parties.total }} 条，请细化关键词</div>
              </template>
            </section>
            <section class="global-search-group" aria-label="合同">
              <h3>合同</h3>
              <div v-if="contracts.error" class="global-search-error">加载失败</div>
              <template v-else>
                <button
                  v-for="contract in contracts.items.slice(0, MAX_PER_GROUP)"
                  :key="contract.id"
                  type="button"
                  class="global-search-item"
                  @click="selectResult({ kind: 'contract', id: contract.id })"
                >
                  <strong>{{ contract.contract_no }}</strong>
                  <span>{{ contractSubtitle(contract) }}</span>
                </button>
                <div
                  v-if="contracts.total > MAX_PER_GROUP"
                  class="global-search-truncate"
                >仅显示前 8 条，共 {{ contracts.total }} 条，请细化关键词</div>
              </template>
            </section>
            <section class="global-search-group" aria-label="资产">
              <h3>资产</h3>
              <div v-if="assets.error" class="global-search-error">加载失败</div>
              <template v-else>
                <button
                  v-for="asset in assets.items.slice(0, MAX_PER_GROUP)"
                  :key="asset.id"
                  type="button"
                  class="global-search-item"
                  @click="selectResult({ kind: 'asset', id: asset.id })"
                >
                  <strong>{{ asset.name }}</strong>
                  <span>{{ assetSubtitle(asset) }}</span>
                </button>
                <div
                  v-if="assets.total > MAX_PER_GROUP"
                  class="global-search-truncate"
                >仅显示前 8 条，共 {{ assets.total }} 条，请细化关键词</div>
              </template>
            </section>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>
