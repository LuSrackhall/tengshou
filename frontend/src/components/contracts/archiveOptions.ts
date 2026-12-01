// 合同表单的档案候选去重（te-oirel 从 ContractFormModal 拆出，保持单文件
// 预算）：档案列表 + 本次内联新建 + 详情页回带的档案可能重复，按 id 去重。

export function dedupeByID<T extends { id: string }>(
  items: Array<T | null | undefined>,
): T[] {
  const seen = new Set<string>();
  const out: T[] = [];
  for (const item of items) {
    if (item && !seen.has(item.id)) {
      seen.add(item.id);
      out.push(item);
    }
  }
  return out;
}
