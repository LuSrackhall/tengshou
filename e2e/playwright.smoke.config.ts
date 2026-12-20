// 核心冒烟专用 Playwright 配置：只在 `npm run test:smoke` 时使用。
// 白名单以 e2e/smoke.list.json 为唯一事实源，读取时应用 e2e/quarantine.txt 排除
// （smoke-selection.ts）；full suite 用默认 playwright.config.ts，不受影响。
import { defineConfig } from "@playwright/test";
import baseConfig from "./playwright.config";
import { smokeSelectionConfig } from "./tests/support/smoke-selection";

const selection = smokeSelectionConfig();

export default defineConfig({
  ...baseConfig,
  testMatch: selection.testMatch,
  grep: selection.grep,
  grepInvert: selection.grepInvert,
});
