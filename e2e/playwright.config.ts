import { defineConfig, devices } from "@playwright/test";

// 三端浏览器选择：macOS 用 WebKit（近似 WKWebView），Linux/Windows 用
// Chromium（Windows 近似 WebView2）。本地调试可用 E2E_BROWSER 覆盖。
type BrowserName = "chromium" | "webkit";

const browserName: BrowserName =
  (process.env.E2E_BROWSER as BrowserName | undefined) ??
  (process.platform === "darwin" ? "webkit" : "chromium");

const device =
  browserName === "webkit" ? devices["Desktop Safari"] : devices["Desktop Chrome"];

// 教程录制模式：操作放慢（每步 0.5s，落在 0.4–0.6s 区间），配合测试内的
// 章节标题卡与每步停顿，得到可直接给用户看的慢速高清录像。
const TUTORIAL = process.env.E2E_TUTORIAL === "1";
const VIEWPORT = { width: 1440, height: 960 };

// Windows CI runner 共享且较慢：2026-12-20 的 top flake 多为 locator.click /
// toBeVisible 的 30s/15s 等待超时（错误形态是时序竞争，不是断言值错）。
// 只对 Windows CI 放宽等待窗口，不改任何断言。
const WINDOWS_CI = Boolean(process.env.CI) && process.platform === "win32";

export default defineConfig({
  testDir: "./tests",
  // 两个场景各自拉起独立服务与临时数据目录，整套应远低于 10 分钟；
  // 单测超时留足 PDF 生成余量。
  timeout: 180_000,
  expect: { timeout: WINDOWS_CI ? 30_000 : 15_000 },
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 1 : 0,
  workers: 2,
  reporter: [
    ["list"],
    // HTML 报告完全离线（不引用 CDN），直接作为 Actions 工件上传。
    ["html", { outputFolder: "playwright-report", open: "never" }],
    // 业务验收报告：测试结束后把过程 WebM 复制到报告目录并补全播放器。
    [
      "./tests/support/report-video-reporter.ts",
      { outputDir: "test-results/business-acceptance" },
    ],
    // flake 报告：每条用例的 first-attempt 结果与重试次数（retry 不再掩盖 flaky）。
    [
      "./tests/support/flake-reporter.ts",
      { outputFile: "test-results/e2e-flake-report.json" },
    ],
  ],
  use: {
    ...device,
    viewport: VIEWPORT,
    locale: "zh-CN",
    acceptDownloads: true,
    // 定位失败时在 30 秒内报错（而不是耗到整条用例超时），失败信息直接
    // 指出缺失的业务文案或选择器。
    actionTimeout: WINDOWS_CI ? 60_000 : 30_000,
    navigationTimeout: WINDOWS_CI ? 60_000 : 30_000,
    // 可读工件：每个用例录视频，失败时保留 trace，关键步骤另行截图 attach。
    // 显式指定录像尺寸：Playwright 缺省会缩到 800×800，教程会糊；这里与
    // 视口一致，保证 ≥1440×960 的原生高清。
    video: { mode: "on", size: VIEWPORT },
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    // 教程录制模式放慢每个浏览器操作；普通测试保持原速。
    launchOptions: TUTORIAL ? { slowMo: 500 } : {},
  },
  projects: [{ name: browserName, use: { browserName } }],
});
