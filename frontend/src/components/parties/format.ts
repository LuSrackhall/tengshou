// 相对方域的展示格式化：共享函数已集中到 ui/format，这里只保留本域专用的
// 台账单元格取值，并重导出原有名字以保持调用点不变。

import type { FieldDefinition, Party } from "../../api/types";
import { formatDynamic, kindLabel, money, statusLabel } from "../../ui/format";
import { partyPrimaryDocumentText } from "./documents";

export { formatDynamic, kindLabel, money, statusLabel };

/** 台账单元格值：内核列走一级字段，其余（电话、地址、备注等）读 data。 */
export function partyFieldValue(party: Party, field: FieldDefinition): string {
  switch (field.key) {
    case "name":
      return party.name;
    case "kind":
      return kindLabel(party.kind);
    case "id_number":
      // 证件列显示主证件（类型 + 号码）；存量档案退回派生 id_number。
      return partyPrimaryDocumentText(party) || "—";
  }
  const value = party.data ? party.data[field.key] : null;
  return formatDynamic(field, value);
}
