<script setup lang="ts">
// 资产列表并列收益区块（WI-04）：合同口径·累计签约应收的汇总、排行与明细。
// 所有数字来自 GET /app/api/v1/asset-revenue 服务端信封，前端只展示、不聚合。
import { computed } from "vue";
import type { AssetLeaseStatusFilter, AssetStatusFilter } from "../../api/types";
import { daysRemainingText, money } from "../../ui/format";
import ListPagination from "../common/ListPagination.vue";
import {
  assetRevenueLeaseRange,
  assetRevenueLeaseStatusLabel,
  assetRevenueSnapshotLabel,
} from "./format";
import { useAssetRevenue } from "./useAssetRevenue";

const props = defineProps<{
  status: AssetStatusFilter | "";
  leaseStatus: AssetLeaseStatusFilter | "";
  assetSearch?: string;
}>();

const emit = defineEmits<{ "locate-asset": [assetId: string] }>();

const {
  query,
  year,
  leaseStart,
  leaseEnd,
  items,
  summary,
  total,
  loaded,
  errorText,
  page,
  totalPages,
  onPageChange,
} = useAssetRevenue(props);

const ranking = computed(() => summary.value.ranking ?? []);

const summaryText = computed(() => {
  const s = summary.value;
  return [
    `累计签约应收合计（全部筛选结果） ${money(s.total_contracted_cents / 100)}`,
    `资产 ${s.asset_count} 套`,
    `有快照 ${s.has_snapshot_count} 套`,
    `无快照 ${s.no_snapshot_count} 套`,
  ].join(" · ");
});
</script>

<template>
  <section
    id="assetRevenuePanel"
    class="asset-revenue-panel"
    data-testid="asset-revenue-panel"
    aria-label="合同口径资产收益"
  >
    <div class="asset-revenue-head">
      <h3>合同口径·累计签约应收</h3>
      <p class="hint">
        合同口径·累计签约应收：按合同签约时冻结的 contract_assets.amount 快照按资产汇总，不含实收、欠款、押金与账单金额。
      </p>
      <p class="hint">
        「最近租期」为筛选范围内到期最晚的一份有效租期，与资产列表「当前合同」（在租中到期最早的一份）不是同一口径；合同到期不自动终止合同、不释放房产。
      </p>
    </div>

    <div class="toolbar asset-revenue-filters">
      <input
        id="assetRevenueQuery"
        v-model="query"
        type="search"
        placeholder="搜索资产 / 合同编号 / 租户"
        autocomplete="off"
        aria-label="收益关键词"
      >
      <input
        id="assetRevenueYear"
        v-model="year"
        type="text"
        inputmode="numeric"
        placeholder="年度（如 2026）"
        aria-label="年度"
      >
      <label class="inline">租期
        <input id="assetRevenueLeaseStart" v-model="leaseStart" type="date" aria-label="租期起始日期">
      </label>
      <span class="toolbar-sep">至</span>
      <input id="assetRevenueLeaseEnd" v-model="leaseEnd" type="date" aria-label="租期结束日期">
      <span class="hint">启用状态与在租状态跟随上方资产筛选栏，其余条件可叠加。</span>
    </div>

    <p v-if="errorText" class="error-banner" role="alert" data-testid="asset-revenue-error">{{ errorText }}</p>

    <div class="summary" data-testid="asset-revenue-summary">{{ loaded ? summaryText : "" }}</div>

    <div class="table-wrap">
      <table id="assetRevenueTable" class="data-table" data-testid="asset-revenue-table">
        <thead>
          <tr>
            <th>资产名称</th>
            <th>累计签约应收</th>
            <th>当前在租合同数</th>
            <th>最近租期与来源合同号</th>
            <th>快照状态</th>
            <th>在租 / 剩余天数</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="row in items"
            :key="row.asset_id"
            :data-id="row.asset_id"
            :data-asset-id="row.asset_id"
          >
            <td class="wrap">
              {{ row.asset_name }}
              <span class="asset-revenue-id">（{{ row.asset_id }}）</span>
            </td>
            <td class="money" :data-cents="row.total_contracted_cents">
              {{ money(row.total_contracted_cents / 100) }}
            </td>
            <td>{{ row.active_contract_count }}</td>
            <td class="wrap">{{ assetRevenueLeaseRange(row) }}</td>
            <td>
              <span class="badge" :class="row.has_snapshot ? 'active' : 'archived'">
                {{ assetRevenueSnapshotLabel(row.has_snapshot) }}
              </span>
              <span v-if="!row.has_snapshot" class="asset-revenue-snapshot-hint">
                存量合同无 contract_assets 签约金额快照，不代表实收为 0
              </span>
            </td>
            <td class="wrap">
              <span class="badge" :class="row.lease_status === 'rented' ? 'active' : 'archived'">
                {{ assetRevenueLeaseStatusLabel(row.lease_status) }}
              </span>
              {{ daysRemainingText(row.days_remaining) }}
            </td>
            <td>
              <button
                type="button"
                :data-testid="'locate-asset-' + row.asset_id"
                @click.stop="emit('locate-asset', row.asset_id)"
              >定位档案</button>
            </td>
          </tr>
          <tr v-if="loaded && !items.length">
            <td class="empty" colspan="7">当前筛选条件下暂无资产收益记录</td>
          </tr>
        </tbody>
      </table>
    </div>
    <ListPagination :page="page" :total-pages="totalPages" :total="total" @update:page="onPageChange" />

    <div class="asset-revenue-ranking" data-testid="asset-revenue-ranking">
      <h4>收益排行（累计签约应收降序）</h4>
      <ol class="asset-revenue-ranking-list">
        <li
          v-for="(row, index) in ranking"
          :key="row.asset_id"
          :data-asset-id="row.asset_id"
          :data-testid="'ranking-item-' + row.asset_id"
        >
          <span class="asset-revenue-rank">{{ index + 1 }}</span>
          <span class="asset-revenue-name">{{ row.asset_name }}</span>
          <span class="money">{{ money(row.total_contracted_cents / 100) }}</span>
          <span v-if="!row.has_snapshot" class="badge archived">无快照</span>
          <button
            type="button"
            :data-testid="'ranking-locate-' + row.asset_id"
            @click.stop="emit('locate-asset', row.asset_id)"
          >定位档案</button>
        </li>
        <li v-if="loaded && !ranking.length" class="empty">暂无排行数据</li>
      </ol>
    </div>
  </section>
</template>

<style scoped>
.asset-revenue-panel {
  margin-top: 28px;
  padding-top: 18px;
  border-top: 1px solid var(--line, #e1e4e2);
}
.asset-revenue-head h3 {
  margin: 0 0 6px;
  font-size: 17px;
}
.asset-revenue-head .hint {
  margin: 0 0 6px;
}
.asset-revenue-filters {
  margin-top: 12px;
}
.error-banner {
  margin: 6px 0;
  color: var(--danger, #b4342c);
  font-size: 13px;
}
.asset-revenue-id {
  color: var(--muted, #5f6670);
  font-size: 12px;
}
.asset-revenue-snapshot-hint {
  display: block;
  color: var(--muted, #5f6670);
  font-size: 12px;
}
.asset-revenue-ranking {
  margin-top: 18px;
}
.asset-revenue-ranking h4 {
  margin: 0 0 8px;
  font-size: 15px;
}
.asset-revenue-ranking-list {
  display: grid;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
  font-size: 13px;
}
.asset-revenue-ranking-list li {
  display: flex;
  align-items: center;
  gap: 10px;
}
.asset-revenue-rank {
  width: 24px;
  color: var(--muted, #5f6670);
}
.asset-revenue-name {
  min-width: 160px;
}
</style>
