<script setup lang="ts">
// 选中已有档案后的「查看档案信息」（te-oirel）：只读展开块，按字段定义
// 展示全部字段值（含默认收起的非必填字段），解决「在合同界面想见一下
// 完整档案却见不了」。展示格式与档案页/台账共用 formatDynamic。
import { computed } from "vue";
import type { Asset, FieldDefinition, Party } from "../../api/types";
import { formatDynamic, kindLabel } from "../../ui/format";
import { applicableAssetFields } from "../assets/form";
import { leaseStatusLabel } from "../assets/format";
import { partyDocTypeLabel, partyPrimaryDocumentText } from "../parties/documents";

const props = defineProps<{
  entity: "party" | "asset";
  fields: FieldDefinition[];
  party?: Party | null;
  asset?: Asset | null;
  /** 展开块 id（同屏甲方/乙方/房产各一个，便于 E2E 定位）。 */
  infoId: string;
}>();

interface InfoRow {
  key: string;
  label: string;
  value: string;
}

function partyValue(field: FieldDefinition): string {
  const party = props.party;
  if (!party) {
    return "—";
  }
  switch (field.key) {
    case "name":
      return party.name || "—";
    case "kind":
      return kindLabel(party.kind);
    case "id_number":
      return partyPrimaryDocumentText(party) || "—";
    default:
      return formatDynamic(field, party.data ? party.data[field.key] : undefined);
  }
}

function assetValue(field: FieldDefinition): string {
  const asset = props.asset;
  if (!asset) {
    return "—";
  }
  if (field.key === "name") {
    return asset.name || "—";
  }
  return formatDynamic(field, asset.data ? asset.data[field.key] : undefined);
}

const rows = computed<InfoRow[]>(() => {
  const fields =
    props.entity === "party"
      ? props.fields
      : applicableAssetFields(props.fields, "house");
  const base = fields.map((field) => ({
    key: field.key,
    label: field.label,
    value: props.entity === "party" ? partyValue(field) : assetValue(field),
  }));
  if (props.entity === "party" && props.party) {
    const docs = props.party.documents ?? [];
    if (docs.length) {
      base.push({
        key: "documents",
        label: "证件列表",
        value: docs
          .map((doc) => `${partyDocTypeLabel(doc.type)} ${doc.number}${doc.primary ? "（主）" : ""}`)
          .join("；"),
      });
    }
  }
  if (props.entity === "asset" && props.asset) {
    base.push(
      { key: "lease_status", label: "在租状态", value: leaseStatusLabel(props.asset.lease_status) },
      { key: "enabled", label: "启用状态", value: props.asset.enabled ? "启用" : "已停用" },
    );
  }
  return base;
});
</script>

<template>
  <details v-if="rows.length" :id="infoId" class="archive-info">
    <summary>查看档案信息</summary>
    <dl class="archive-info-grid">
      <template v-for="row in rows" :key="row.key">
        <dt>{{ row.label }}</dt>
        <dd>{{ row.value }}</dd>
      </template>
    </dl>
  </details>
</template>
