// 只读自动计价金额与大写入口的 E2E 共用断言（issue #192）。
import { expect } from "@playwright/test";
import type { Locator } from "@playwright/test";

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export async function expectReadonlyAutoAmount(
  dialog: Locator,
  expectedWords: string,
): Promise<void> {
  const amountField = dialog.locator('[data-key="amount"]');
  await expect(amountField.locator("#f_contract_amount")).toBeDisabled();
  await expect(dialog.locator("#contractAmountHint")).toContainText(
    "金额按资产租金自动计算（只读）",
  );
  await expect(amountField.locator(".money-words-auto")).toContainText(
    new RegExp(`大写（自动）：\\s*${escapeRegExp(expectedWords)}`),
  );
  const buttons = amountField.locator(".money-words button.link");
  const count = await buttons.count();
  for (let index = 0; index < count; index += 1) {
    await expect(buttons.nth(index)).toBeDisabled();
  }
  await expect(dialog.locator("#f_contract_words_amount")).toHaveCount(0);
}

export async function dispatchWordsActionGuard(
  amountField: Locator,
): Promise<void> {
  const buttons = amountField.locator(".money-words button.link");
  if ((await buttons.count()) > 0) {
    await buttons.first().evaluate((el) => {
      el.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
  }
  await expect(amountField.locator("#f_contract_words_amount")).toHaveCount(0);
  await expect(amountField.locator(".money-words-auto")).toBeVisible();
}

// 「__amount_words__ 与所有 __words__* 为空」仅对无动态金额字段手填覆盖的夹具成立：
// 动态 money 字段默认可编辑，其合法手填覆盖同样存放在 __words__<字段键>。
export function expectNoWordsOverride(
  contract: Record<string, unknown> | undefined,
): void {
  const data = contract?.data;
  if (!data || typeof data !== "object") {
    return;
  }
  for (const [key, value] of Object.entries(data as Record<string, unknown>)) {
    if (key === "__amount_words__" || key.startsWith("__words__")) {
      const empty =
        value === undefined ||
        value === null ||
        (typeof value === "string" && value.trim() === "");
      expect(empty, `只读合同不应残留非空大写覆盖 ${key}=${String(value)}`).toBe(true);
    }
  }
}
