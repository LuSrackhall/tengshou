// 打开界面后的三张分镜：新手引导 / 合同台账、本机自检的转换器行、右上角
// 实时状态。全新数据目录默认停在引导页；若不在引导页则记录说明而不是失败。
// （te-u0c3z 从 business-acceptance.spec.ts 原样搬出：spec 保持步骤编排，
// 单文件行数留在前端结构预算 600 行以内。）
import type { Page } from "@playwright/test";
import { expect } from "@playwright/test";
import type { FrameRecorder } from "./business-frames";

export async function captureFirstOpen(
  page: Page,
  frames: FrameRecorder,
): Promise<void> {
  await frames.capture("① 打开腾手（发布形态），首次进入显示新手引导", {
    wholePage: true,
  });
  const onboarding = page.locator("#view-onboarding");
  await page
    .waitForFunction(
      () =>
        document
          .querySelector("#view-onboarding")
          ?.classList.contains("active") ?? false,
      null,
      { timeout: 5_000 },
    )
    .catch(() => undefined);
  const onOnboarding = await onboarding
    .evaluate((element) => element.classList.contains("active"))
    .catch(() => false);
  if (onOnboarding) {
    await page.locator("#onboardRecheckBtn").click();
    const row = page
      .locator("#onboardCheckList .onboard-check")
      .filter({ hasText: "Word 转 PDF（模板导入）" });
    await expect(row).toBeVisible({ timeout: 20_000 });
    await frames.capture(
      "② 本机自检显示转换器可用——第 1 步的界面证据（红框处）",
      { targets: [row] },
    );
  } else {
    await frames.capture("② 当前不在新手引导页，未展示本机自检面板", {
      targets: [page.locator("#tabs")],
    });
  }
  await frames.capture("③ 右上角『实时状态』表示界面与后台实时同步", {
    targets: [page.locator(".live-status")],
  });
}
