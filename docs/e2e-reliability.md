# E2E 可靠性治理

依据：`plans/e2e-reliability/requirements.md`、`plans/e2e-reliability/implementation-plan.md`
与 `plans/e2e-reliability/windows-e2e-flake-special.md`（2026-12-20 数据）。

## 目标

E2E 不再用 48 个 spec 全量当 blocking 主门禁，改为两层，并把 flake 变成可观测、
可治理的账：

- **核心冒烟（blocking）**：`e2e/smoke.list.json` 白名单（≤11 条，当前 7 个文件
  11 条用例），CI 的 `E2E 界面测试（Windows · Chromium / Linux · Chromium）` job
  只跑 `npm run test:smoke`。job 名与 required 语义不变。
- **扩展全量（非阻塞）**：`.github/workflows/e2e-full.yml`（每日 UTC 18:00
  schedule + `workflow_dispatch`，Windows/Linux 两端）跑 `npm run test:full`
  全量 48 spec；不配 `pull_request` 触发，不进 required checks，失败只作观察与
  flake 台账输入。
- 不删 E2E 覆盖、不改产品业务代码、不引入外部服务。

## 核心冒烟选择

- `e2e/smoke.list.json` 是核心冒烟的唯一事实源：`entries[].file` 相对 `e2e/`
  根，`entries[].titleRegex` 可选（匹配 Playwright 完整标题的标题段：describe
  标题 + test 标题）。
  当前条目：`tests/contract-flow.spec.ts`、`tests/workbench-home.spec.ts`
  （`titleRegex`：默认落地工作台）、`tests/payments-receipts.spec.ts`（`titleRegex`：连续收据号、三联打印、作废与退款、合同状态联动）、
  `tests/contract-lifecycle.spec.ts`、`tests/contract-ledger-columns.spec.ts`
  （窄视口操作列用例）、`tests/settings-discovery.spec.ts`（`titleRegex`：设置页核心冒烟）、
  `tests/performance-dashboard.spec.ts`（`titleRegex`：履约看板核心冒烟）
  （7 个文件 11 条 test，符合 ≤11 条预算；覆盖合同主流程、工作台首页、收款收据、
  合同生命周期、窄视口操作列、设置页核心冒烟、履约看板核心冒烟七条发布形态关键路径）。按实际耗时优先级：
  contract-flow > workbench-home > payments-receipts > contract-lifecycle。
- `e2e/tests/support/smoke-selection.ts` 读取白名单并应用 `e2e/quarantine.txt`
  的排除（`selectSmokeTests`）；`e2e/playwright.smoke.config.ts` 把它变成
  Playwright 的 `testMatch` + 按文件限定的 `grep` 组合正则 + 按 (file,
  titleRegex) 限定的 `grepInvert`，仅 `npm run test:smoke` 使用。`grep` 把每个
  条目的 `titleRegex` 折叠进按文件限定的组合正则：无 `titleRegex` 的条目匹配该
  文件全部 `@smoke` 用例，有 `titleRegex` 的条目用 lookahead 先限定标题段。
  白名单 spec 的 describe 加 `@smoke` 标记（只加标记，不改断言）：
  白名单由 `smoke.list.json` + `titleRegex` 选择（`--list --grep @smoke` 只列出白名单）。
  `e2e/tools/smoke-selection.test.mjs` 用 Playwright `--list --reporter=json`
  实际列出的用例数断言 ≤ `MAX_SMOKE_TESTS`（11，当前 11 条）。
- `npm run test:full` = `playwright test`（原命令原样可用），跑全量 48 spec。
- **改 smoke 的审批规则**：`e2e/smoke.list.json` 的任何增删改需 PR 说明并 review；
  白名单只收发布形态关键路径（≤11 条）；新增 @smoke 只加标记不改断言；全量
  extended 仍由 e2e-full 每日跑。quarantine 命中项不进 blocking 冒烟（见下）。

## flake 报告与台账

- `e2e/tests/support/flake-reporter.ts` 是 Playwright Reporter，每次运行结束写
  `e2e/test-results/e2e-flake-report.json`（相对路径以 `config.configFile` 所在
  目录 e2e/ 为基准解析；`FullConfig.rootDir` 是 testDir，不是基准）：
  `schemaVersion: 1`、`generatedAt`、
  `tests[]`，每条记录 `file`、`titlePath`、`projectName`、`line`、`attempts`、
  `firstAttemptStatus`、`finalStatus`、`flaky`、`durationMs`。
  - `attempts` = result.retry 次数 + 1（含首次 attempt）；`firstAttemptStatus`
    是首次 attempt 的 status（不被 retry 掩盖）；`finalStatus` 是最后一次 status。
  - `flaky` = firstAttemptStatus 非 `passed` 且 finalStatus 为 `passed`
    （first attempt 失败、retry 通过）。
  - 单测：`e2e/tools/flake-reporter.test.mjs`（`node --test`），CI e2e job 运行
    `node --test e2e/tools/*.test.mjs`。
- `e2e/playwright.config.ts` 的 reporter 数组已加 flake reporter。
  CI `e2e` 与 `e2e-full` 的 `if: always()` 步骤上传 `e2e/test-results`（含报告），
  并执行 `scripts/e2e-flake-ledger.mjs --report ... --summary >> $GITHUB_STEP_SUMMARY`
  把 flake 表写进 job summary。
- `scripts/e2e-flake-ledger.mjs`：读报告 → 把该次 flaky / first-attempt 失败行
  追加到 `docs/e2e-flake-ledger.md`（列：日期、Run、用例（file:line）、标题、
  first attempt、attempts、final、处置）；支持 `--report`、`--ledger`、`--summary`、
  `--date`、`--run`；报告不存在时优雅提示并返回 0。单测：
  `e2e/tools/e2e-flake-ledger.test.mjs`（`node --test`）。
- `docs/e2e-flake-ledger.md`：台账（表头 + 标记块 + 2026-12-20 已知 top flake 基线）。

## quarantine 规则

- **规则：7 天内同一用例 flake ≥ 2 次 → 入 `e2e/quarantine.txt`**（file + title
  regex + reason + issue），`smoke-selection.ts` 的 `isQuarantined` 排除命中项，
  即不进 blocking 核心冒烟；**full suite 仍跑**（`test:full` 不读 quarantine）；
  修好后从 `e2e/quarantine.txt` 移出回归。
- `e2e/quarantine.txt` 每行 `file | title regex | reason | issue`，# 为注释；解析在
  `e2e/tests/support/quarantine.ts`（`parseQuarantine`/`loadQuarantine`/
  `isQuarantined`）。`smokeSelectionConfig()` 把每行编译为按文件限定的
  `grepInvert`（`fileScopedTitleRegex`：文件段 + 标题段），同词标题的其他文件
  用例不受影响。当前按规则入表：`tests/asset-rent-schemes.spec.ts`、
  `tests/contract-inline-archive.spec.ts`（2026-12-20 窗口各 2 次）。
- 周度度量：每周汇总 flake 率（attempts、firstAttemptFailRate、top 用例）；
  目标核心冒烟 0 flake。

## 48 个 spec 逐文件分类表

分类：`smoke`（blocking 核心冒烟白名单）/ `extended`（扩展层全量非阻塞）/
`downshift-to-go`（纯数据/接口断言已下沉 Go 测试，E2E 覆盖保留不删）。
仓库当前 spec 数以 `ls e2e/tests/*.spec.ts | wc -l` 为准（48 个）；下表为既有
39 个 spec 的逐文件分类快照并补入本次新增的 `settings-discovery.spec.ts`。

| 序号 | 文件 | 分类 | 说明 |
| ---: | --- | --- | --- |
| 1 | e2e/tests/asset-dynamic-fields.spec.ts | extended | 动态字段表单；top flake 治理 |
| 2 | e2e/tests/asset-lease-info.spec.ts | extended | 资产在租信息 |
| 3 | e2e/tests/asset-rent-schemes.spec.ts | extended | 租金方案；quarantine |
| 4 | e2e/tests/assets-crud.spec.ts | extended | 资产 CRUD |
| 5 | e2e/tests/brand-icon.spec.ts | extended | 品牌图标 |
| 6 | e2e/tests/business-acceptance.spec.ts | extended | 真实业务场景验收报告（长）；预发布验收证据依赖 |
| 7 | e2e/tests/business-report-html.spec.ts | extended | 报告 HTML 纯数据渲染断言 |
| 8 | e2e/tests/business-video-pip.spec.ts | extended | 画中画合成 |
| 9 | e2e/tests/contract-countdown.spec.ts | downshift-to-go | 剩余天数的纯数据断言已下沉 Go |
| 10 | e2e/tests/contract-flow.spec.ts | smoke | 场景 A 合同主流程 |
| 11 | e2e/tests/contract-form-groups.spec.ts | extended | 合同表单分组 |
| 12 | e2e/tests/contract-form-ui.spec.ts | extended | 合同表单 UI |
| 13 | e2e/tests/contract-hints.spec.ts | extended | 合同来源提示与自动金额明细边界 |
| 14 | e2e/tests/contract-inline-archive.spec.ts | extended | 档案内联新建；quarantine |
| 15 | e2e/tests/contract-ledger-columns.spec.ts | extended | 台账列设置 |
| 16 | e2e/tests/contract-lifecycle.spec.ts | smoke | 场景 G 合同生命周期 |
| 17 | e2e/tests/contract-multi-asset.spec.ts | extended | 多资产合同 |
| 18 | e2e/tests/contract-number.spec.ts | downshift-to-go | 合同编号的纯数据断言已下沉 Go |
| 19 | e2e/tests/contract-quick-party-a.spec.ts | extended | 空档案库内联建档；top flake 治理 |
| 20 | e2e/tests/enroll-poster-print.spec.ts | extended | 自助录入海报打印 |
| 21 | e2e/tests/enroll-poster-reuse.spec.ts | extended | 自助录入海报复用 |
| 22 | e2e/tests/field-delete.spec.ts | extended | 字段删除；top flake 治理 |
| 23 | e2e/tests/field-key-autogen.spec.ts | extended | 字段键自动生成 |
| 24 | e2e/tests/job-progress.spec.ts | extended | 长操作真实进度 |
| 25 | e2e/tests/mcp-activity.spec.ts | extended | MCP 跨层联动 |
| 26 | e2e/tests/money-words.spec.ts | downshift-to-go | 金额中文大写的纯数据断言已下沉 Go |
| 27 | e2e/tests/nav-groups.spec.ts | extended | 顶栏导航分组 |
| 28 | e2e/tests/party-documents.spec.ts | extended | 主体证件 |
| 29 | e2e/tests/party-enroll.spec.ts | extended | 主体登记 |
| 30 | e2e/tests/party-self-flag.spec.ts | extended | 主体自助标记 |
| 31 | e2e/tests/payments-receipts.spec.ts | smoke | 场景 S4 收款与收据 |
| 32 | e2e/tests/performance-dashboard.spec.ts | smoke | 履约看板核心冒烟（@smoke 1 条）+ 履约看板完整用例 |
| 33 | e2e/tests/realtime-fallback.spec.ts | extended | 实时事件降级 |
| 34 | e2e/tests/receipt-pdf.spec.ts | extended | 收据三联 PDF；top flake 治理 |
| 35 | e2e/tests/signature-reuse.spec.ts | extended | 签名复用 |
| 36 | e2e/tests/template-assist.spec.ts | extended | 模板标定辅助 |
| 37 | e2e/tests/termination-settlement.spec.ts | extended | 终止结算 |
| 38 | e2e/tests/tutorial-html.spec.ts | extended | 教程 HTML 纯数据渲染断言 |
| 39 | e2e/tests/workbench-home.spec.ts | smoke | 工作台首页 |
| 40 | e2e/tests/settings-discovery.spec.ts | smoke | 设置页核心冒烟（@smoke 1 条）+ 设置页两卡片 / 字体替身 / 档案页可发现性 / demo 种子 / 标定提示 / 默认甲方 |

其余未列 `downshift-to-go` 的 extended 用例都是浏览器 DOM/交互断言，与页面
选择器强耦合，不能在不丢语义的前提下改成 Go 单测；纯数据可下沉的只有上表
3 个文件，已逐一给出对应 Go 测试（覆盖不丢，原 E2E 断言仍保留）。

## 纯数据断言下沉 Go 测试（downshift-to-go）

| 原 E2E 断言 | 下沉后的 Go 测试 |
| --- | --- |
| `contract-countdown.spec.ts`：剩余天数 = 到期日 − 今天（今天 0、过期负、草稿/无到期日显示 —） | `internal/store/reader_contracts_internal_test.go`：`TestLeaseDaysRemainingBoundary`（固定 now 的日期边界、非法日期、非 active） |
| `contract-number.spec.ts`：留空自动分配 `HT-<年>-NNNN`，编号格式/大小写不敏感高水位 | `internal/service/contract_number_downshift_test.go`：`TestAutoContractNoPatternAndValidation`（编号形态与validate 边界） |
| `money-words.spec.ts`：金额中文大写（角/分/零的边界） | `internal/service/money_words_downshift_test.go`：`TestMoneyWordsBoundaryCases`（边界数值） |

## 2026-12-20 Top Flake 根因记录

数据来源：`plans/e2e-reliability/windows-e2e-flake-special.md`（#146/#147/#148/#149
共 10 个失败窗口，failed+flaky 均计）。说明：原始失败记录只有用例名与错误形态，
没有 trace 附件，以下根因是根据错误形态（`locator.click: Timeout 30000ms
exceeded`、`expect(locator).toBeVisible() failed`、`toHaveClass`、`toContainText`
等时序类错误）+ 源码走读的判定，置信度中。

| 用例（file:line） | 次数 | 根因判定 | 处置 |
| --- | ---: | --- | --- |
| receipt-pdf.spec.ts:182 | 7 | worker 级 app 夹具数据目录被同 worker 前序 spec 复用，用例硬编码起始收据号 `SJ-01-000001`；前序用过收款编号后永远匹配不到 → 断言超时 | 已修：改用 `startApp()` 独占临时数据目录，try/finally 回收（receipt-pdf.spec.ts） |
| asset-dynamic-fields.spec.ts:184 | 4 | Windows runner 慢 + 长表单流程，15s expect / 30s action 默认等待窗口不够（无共享状态，已 startApp 隔离） | 已修：`test.slow()` + Windows CI 等待窗口放宽（playwright.config.ts） |
| field-delete.spec.ts:159 | 3 | 同上（长流程 Windows 慢） | 已修：`test.slow()` + Windows CI 等待窗口放宽 |
| contract-quick-party-a.spec.ts:155 | 3 | 同上（长流程 Windows 慢） | 已修：`test.slow()` + Windows CI 等待窗口放宽 |
| asset-rent-schemes.spec.ts:169 | 2 | Windows 时间窗未定位到可复现根因（无 trace） | 按 7 天 ≥2 规则 quarantine（e2e/quarantine.txt） |
| contract-inline-archive.spec.ts:320 | 2 | 同上 | 按 7 天 ≥2 规则 quarantine（e2e/quarantine.txt） |
| contract-multi-asset.spec.ts:124 等 5 条 | 1 | 出现 1 次，未达 ≥2 门槛 | 观察，暂不入 quarantine |

**修复验证**：本地只做轻量验证（不本地跑全量 E2E，按任务约定）；`npx playwright
test --list --grep @smoke` 通过、`node --test` 新增单测通过、`go test ./internal/...`
通过。同一 spec 连续 3 次复跑（2026-12-21，本机 macOS arm64，Playwright WebKit
默认）：`cd e2e && npx playwright test tests/receipt-pdf.spec.ts
tests/asset-dynamic-fields.spec.ts tests/field-delete.spec.ts
tests/contract-quick-party-a.spec.ts --repeat-each=3` → 9 passed、3 skipped
（receipt-pdf 的 3 条在 WebKit 上按既有 `test.skip` 跳过：page.pdf 仅 Chromium
支持；其余 3 个 spec 各 3/3 通过）；`E2E_BROWSER=chromium` 补跑 12 passed（8.0m）。
**本机 macOS webkit，Windows 侧待 e2e-full/CI 复跑确认**。详见「同一 spec 连续
3 次复跑记录」与「剩余风险与未验证项」。

## 本地轻量验证记录（2026-12-21）

- `node --check scripts/e2e-flake-ledger.mjs`：通过（exit 0）。
- `node --test e2e/tools/e2e-flake-ledger.test.mjs e2e/tools/smoke-selection.test.mjs e2e/tools/flake-reporter.test.mjs`：通过（25 tests，0 fail）。
- `node --test e2e/tools/smoke-selection.test.mjs`：通过（11 tests）。
- `node --test e2e/tools/flake-reporter.test.mjs`：通过（7 tests）。
- `cd e2e && npx playwright test --config playwright.smoke.config.ts --list`：通过（7 tests in 4 files，恰好白名单）。
- `cd e2e && test -f test-results/e2e-flake-report.json`：成立且 `schemaVersion === 1`；`test ! -e tests/test-results`：成立。
- `cd e2e && npx playwright test --list`：通过（70 tests in 39 files，全量未丢）。
- `python3 -c "import yaml; yaml.safe_load(open('.github/workflows/ci.yml')); yaml.safe_load(open('.github/workflows/e2e-full.yml'))"`：通过。
- `git diff --check 6696d02..HEAD`：exit 0，无输出；旧英文悬空引用检索：0 命中。
- `gofmt -l ./cmd ./internal ./tools`：空；`go vet ./internal/... ./cmd/tengshou-cli ./tools/...`：无输出；`go test -count=1 ./internal/...`：全绿。
- `bash scripts/check-frontend-structure.sh`：通过。
- `cd e2e && npm run test:tools`：通过（41 tests，0 fail）。
- 按约定不在本地跑全量 E2E。

当前白名单见 `e2e/smoke.list.json`（7 文件 11 条，含 `settings-discovery.spec.ts` 的「设置页核心冒烟」与 `performance-dashboard.spec.ts` 的「履约看板核心冒烟」；`workbench-home.spec.ts` 收窄为「默认落地工作台」，`payments-receipts.spec.ts` 条目已收窄为「连续收据号、三联打印、作废与退款、合同状态联动」）；上条 2026-12-21 的「7 tests in 4 files」为历史验证记录。

## 同一 spec 连续 3 次复跑记录（2026-12-21）

- 环境：本机 macOS Darwin 27.3.0 arm64，Playwright 1.65.1，`E2E_BROWSER` 默认（WebKit）。
- 命令：`cd e2e && npx playwright test tests/receipt-pdf.spec.ts tests/asset-dynamic-fields.spec.ts tests/field-delete.spec.ts tests/contract-quick-party-a.spec.ts --repeat-each=3`
- 结果：9 passed、3 skipped（3.2m）——`asset-dynamic-fields.spec.ts` 3/3 通过（32.9s / 23.3s / 50.6s）、`field-delete.spec.ts` 3/3 通过（17.5s / 20.6s / 49.2s）、`contract-quick-party-a.spec.ts` 3/3 通过（25.3s / 22.9s / 1.4m）；`receipt-pdf.spec.ts` 3 条 skipped（WebKit 上 `page.pdf()` 仅 Chromium 支持的既有 `test.skip`，非失败）。
- 补跑：`E2E_BROWSER=chromium` 同命令 → 12 passed（8.0m）——`receipt-pdf.spec.ts` 3/3 通过（2.2m / 1.4m / 18.5s）、`asset-dynamic-fields.spec.ts` 3/3 通过（2.8m / 45.3s / 27.1s）、`field-delete.spec.ts` 3/3 通过（1.1m / 41.6s / 10.1s）、`contract-quick-party-a.spec.ts` 3/3 通过（2.6m / 1.0m / 15.0s）。
- 说明：本机 macOS webkit，Windows 侧待 e2e-full/CI 复跑确认。

## 剩余风险与未验证项

- 本地未跑全量 E2E（按约定）。
- 同一 spec 连续 3 次通过：见「同一 spec 连续 3 次复跑记录」（2026-12-21，本机 macOS arm64，WebKit 默认 9 passed、3 skipped；`E2E_BROWSER=chromium` 补跑 12 passed）；本机 macOS webkit，Windows 侧待 e2e-full/CI 复跑确认。
- e2e-full 尚未首次远端运行：首次触发步骤见「e2e-full 首次远端运行记录（待补录）」，首次 run id/URL 与结果待 publish/CI 阶段补录。
- 2026-12-20 top flake 根因判定无 trace 附件，依据错误形态与源码走读，置信度中。

## e2e-full 首次远端运行记录（待补录）

- 触发步骤：push 分支后 `gh workflow run e2e-full.yml --ref <branch>`（或等待每日 UTC 18:00 schedule）。
- 预期证据：run 成功/失败；`e2e/test-results/e2e-flake-report.json` 工件存在；job summary 出现 flake 表。
- 静态校验（2026-12-21）：`python3 -c "import yaml; yaml.safe_load(open('.github/workflows/e2e-full.yml'))"` 通过；`on:` 同时含 `schedule`（`0 18 * * *`）与 `workflow_dispatch`、无 `pull_request` 触发；`npm run test:full` 在 `e2e/package.json` 存在；ledger 路径 `e2e/test-results/e2e-flake-report.json` 在 FIX-1 修复后成立。
- 首次运行 run id/URL 与结果：待 publish/CI 阶段补录（当前 e2e-full 尚未首次远端运行）。

## 2026-12-26 标定拖框 flake 根因记录

数据来源：失败 run 的 attempt 1 日志、`e2e-report-linux-chromium` 工件内的
`error-context.md` / `trace.zip`（`1-trace.trace`、`test.trace`、`screencast/`），
以及本机 Docker Linux Chromium 探针。

### 根因结论

根因在 **E2E 标定拖拽 helper 的坐标量测时机**：新增位置后的平滑滚动未稳，
固定等待后量到的 `boundingBox` 已在 `#tplPages` 可视区之外（被滚动容器裁掉），
`mouse.down` 落在弹窗头部/工具栏而不是 `.tpl-box`，拖拽未生效，
`style.left` 停在 `createPlacement` 默认值 `60`。

1. `addPlacement` 内 `last.click()` 触发 `TemplateEditor.vue` 的
   `@select="selectPlacement($event, true)"`，`usePlacementEditing.ts:47`
   对新建框执行 `scrollIntoView({ block: "center", behavior: "smooth" })`；
   `addPlacement` 返回前只等 `toBeVisible()`，不等滚动结束。
2. 旧版 `dragPlacementToAnchor`（`213af1d` 的 `business-calibrate.ts:68-93`）与
   `dragBoxToPoint`（`template-assist.spec.ts:133-171`）都在固定
   `waitForTimeout(120/150)` 后量 `pageBox` / `boxBox`，没有等滚动稳定、没有
   `elementFromPoint` 命中校验、没有重试。
3. trace 快照显示 `scrollTemplatePageToTop` / `scrollPageToTop` 把
   `#tplPages.scrollTop` 设为 874 后，平滑滚动在固定等待期间继续推进，量测时
   已到最大值（49.3：1063；240：1000）。此时第 2 页新建框（默认 `x=60, y=100`）
   的中心在 `#tplPages` 可视顶边（173.25px）之上：
   - 49.3：框中心 `(397.34375, 103.125)`，`103.125 < 173.25`，框整体在滚动
     容器可视区外；
   - 240：框中心 `(397.359375, 166.125)`，`166.125 < 173.25`。
4. Playwright `boundingBox()` 对被 `overflow: auto` 裁掉但几何仍存在的元素照样
   返回视口坐标，`toBeVisible()` 也不要求元素在滚动容器可视区内；于是鼠标在
   弹窗头部/工具栏坐标上 `mouse.down`，`pointerdown` 不落在 `.tpl-box` 上，
   拖动完全没有发生，`style.left` 保持默认 `60`。
5. 两条 helper 的断言都是 `Math.abs(style.left - target) <= 2`，失败值恒等于
   `|60 − target.x|`，两次 attempt 数值完全相同，是确定性坐标条件而非随机时序。

`8782024`（2026-11-27T18:56:45+08:00 / 10:56:45Z）已给
`dragPlacementToAnchor` 补了 `waitForScrollSettled` + `elementFromPoint` 命中
校验 + 3 次重试，但：① 5 个 49.3 run 的 head 全部早于 `8782024`，从未执行到
该加固（`git merge-base --is-ancestor 8782024 <head>` 均为假）；② `8782024`
没有改 `template-assist.spec.ts` 的 `dragBoxToPoint`，`8782024` 之后的 240
失败全部落在该 helper。因此 OQ-4「已有重试仍复发」的前提不成立。

### 失败时间线与 `8782024` 祖先关系

| 日期（UTC） | Run | head | `is-ancestor 8782024` | 失败 job | 失败签名 |
| --- | --- | --- | --- | --- | --- |
| 2026-11-25T05:00Z | 45550535285 | 73231ec | 否 | 138990508334 | `p_mwvnqn0jsjrgt` / `p_mwvnrdk1bdqq9`：`Error: 框 … 的 x 未到位`、`Expected: <= 2`、`Received: 49.3`，`support/business-calibrate.ts:91`（`dragPlacementToAnchor`） |
| 2026-11-25T09:31Z | 45586189258 | 213af1d | 否 | 139108436264 | `p_mwvxg6ne417rd` / `p_mwvxh1fparhi0`：`49.3`，`business-calibrate.ts:91` |
| 2026-11-26T02:36Z | 45743603474 | 27cbd5b | 否 | 139654345285 | `p_mwwy3gsn8hr0i` / `p_mwwy4bx0h4tlp`：`49.3`，`business-calibrate.ts:91` |
| 2026-11-26T02:37Z | 45743624433 | 27cbd5b | 否 | 139654418958 | `p_mwwy2ymz2cpvo` / `p_mwwy3rkjgw13g`：`49.3`，`business-calibrate.ts:91` |
| 2026-11-26T17:09Z | 45865337687 | 7a2a96f | 否 | 140066799053 | `p_mwxta5s5yqcth` / `p_mwxtavm8a47e9`：`49.3`，`business-calibrate.ts:91` |
| 2026-11-28T13:39Z | 46150672933 | 6b6f975 | 是 | 140996495588 | `p_mx0gmg2vhoo44` / `p_mx0gmkq8njiqa`：`240`，`template-assist.spec.ts:166`（`dragBoxToPoint`）← `template-assist.spec.ts:292` |
| 2026-11-30T16:30Z | 46462753330 | b71dcea | 是 | 142003300418 | `p_mx3hngjbap8ur` / `p_mx3hnlu2dduqd`：`240`，`template-assist.spec.ts:166` ← `:292` |

### 证据引用

**49.3px（run 45586189258 / job 139108436264 / 工件 `e2e-report-linux-chromium`
15009366075，v0.1.0-alpha.15）**

- `gh run view 45586189258 --attempt 1 --log-failed`：`Error: 框 p_mwvxg6ne417rd
  的 x 未到位`（第 22 行）、`Expected: <= 2`（26）、`Received: 49.3`（27）、
  `at support/business-calibrate.ts:91`（29）、`at dragPlacementToAnchor
  (.../business-calibrate.ts:91:71)`（38）。
- `error-context.md`（`test-results/business-acceptance-场景-C…-chromium/`）：
  第 15/19/20 行同签名；第 46 行版本 `v0.1.0-alpha.15 (213af1d)`；第 93 行
  `v1 · 3 页 · 24 个位置`；第 136 行 `第 2 / 3 页`；第 176 行选中
  `合同 · 争议解决`；第 292 行 `合同 · 争议解决 · 第 2 页 · 180×22 pt`；
  第 418 行 `> 91 | expect(Math.abs(style.left - target.x), …)`。
- `trace.zip` → `1-trace.trace`：
  - 第 6581 行（`dvfd@1978 before`，37063.4ms）：`#tplPages` `scrollTop=152`，
    框 `p_mwvxg6ne417rd` 样式 `left: 60px; top: 100px; width: 180px; height: 22px`。
  - 第 6584 行（`dvfd@1978 after`，37075.5ms）：`scrollTop=874`
    （`scrollTemplatePageToTop` 赋值后）。
  - 第 6591 行（`dvfd@1980 after`，37204.6ms）：`scrollTop=1063`
    （`waitForTimeout(120)` 结束、量测前的状态）。
  - 第 6604/6609/6614/6619 行：`mouseMove (397.34375, 103.125)` →
    `mouseDown` → `mouseMove (446.64375, 61.725, steps 12)` → `mouseUp`；
    dx = 446.64375 − 397.34375 = 49.3，dy = 61.725 − 103.125 = −41.4。
  - 第 6624 行：`Evaluate` 读回 `style.left/top`（仍为 60/100）后断言失败。
- `trace.zip` → `test.trace` 第 1868 行：error 事件，堆栈
  `business-calibrate.ts:91:71 dragPlacementToAnchor`。
- `screencast/` 帧：页间空隙 y 从 885–902（37007.6ms）→ 696–713（37129.9ms）
  → 834–851（37148.4ms 起稳定至 37584.7ms），即固定等待期间滚动位置仍在变化，
  最终停在页 2/页 3 交界处（`scrollTop≈1063`）。

**240px（run 46150672933 / job 140996495588 / 工件 `e2e-report-linux-chromium`
15265881332）**

- `gh run view 46150672933 --attempt 1 --log-failed`：`Error: 框 p_mx0gmg2vhoo44
  的 x 未到位`（第 56 行）、`Expected: <= 2`（60）、`Received: 240`（61）、
  `at dragBoxToPoint (.../template-assist.spec.ts:166:5)`（70）、
  `at .../template-assist.spec.ts:292:5`（71）；重试同样失败（第 93–108 行
  `p_mx0gmkq8njiqa` 240）。
- `error-context.md`（`test-results/template-assist-模板制作辅助：占位符-…-chromium/`）：
  第 15/19/20 行同签名；第 434–435 行 `> 166 | ).toBeLessThanOrEqual(2);`
  与报错。
- `trace.zip` → `1-trace.trace`：
  - 第 650 行（`vueg@1858 after`，67895.0ms）：`scrollTop=43`，框
    `p_mx0gmg2vhoo44` 样式 `left: 60px; top: 100px; width: 180px; height: 22px`。
  - 第 654 行（`vueg@1860 after`，67906.0ms）：`scrollTop=874`
    （`scrollPageToTop` 赋值后）。
  - 第 661 行（`vueg@1862 after`，68068.3ms）：`scrollTop=1000`
    （`waitForTimeout(150)` 结束、量测前的状态，滚动已到最大值）。
  - 第 676/681/687/697 行：`mouseMove (397.359375, 166.125)` → `mouseDown` →
    `mouseMove (637.359375, 716.125, steps 12)` → `mouseUp`；
    dx = 637.359375 − 397.359375 = 240，dy = 550。
  - 第 702 行：读回 `style.left/top`（仍为 60/100）后断言失败。
- `trace.zip` → `test.trace` 第 202 行：error 事件，堆栈
  `template-assist.spec.ts:166:5 dragBoxToPoint` ← `template-assist.spec.ts:292:5`
  （调用点 `dragBoxToPoint(page, field2, 2, 300, 650)`）。

### 数字对账

- 49.3：`|60 − 109.3| = 49.3`。默认 `x=60` 来自
  `frontend/src/components/templates/placements.ts:27`（旧版同值）；`target.x=109.3`
  为第 2 页字段锚点「争议解决：」的 PDF 点 x；trace 鼠标 dx = 49.3 与
  `pageBox.x + target.x − boxBox.x = target.x − 60` 一致。
- 240：`|60 − 300| = 240`。`template-assist.spec.ts:292` 传 `xPt=300`；
  trace 鼠标 dx = 240 与 `300 − 60` 一致。
- 框中心 y 与滚动：`#tplPages` 顶边 173.25px；第 2 页新建框中心视口 y
  约为 `1166.14 − scrollTop`（Linux Chromium 探针与 trace 一致）：
  scrollTop=1063 → 103.14（trace 实测 103.125）；scrollTop=1000 → 166.14
  （trace 实测 166.125）。两者均小于 173.25，起点在滚动容器可视区外。

### 本地 Linux Chromium 复现（OQ-5）

- 环境：macOS arm64 宿主 Docker 29.8.2，镜像
  `mcr.microsoft.com/playwright:v1.65.1-noble`（linux/arm64，Playwright 1.65.1，
  Chromium 1255）；被测二进制由主仓 `v0.2.0-alpha.58 (d7fecc1)` 以
  `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/tengshou-cli` 重建；
  夹具 `e2e/fixtures/template-assist.pdf`，viewport 1440×960。
- 探针按旧 helper 时序（新增位置 → 点列表项触发
  `scrollIntoView({behavior:"smooth"})` → 逐 rAF 采 `#tplPages.scrollTop` 与
  框 `getBoundingClientRect()` → 设 `scrollTop` 到第 2 页顶 − 8 → 固定
  `waitForTimeout(150)` → 量 `boundingBox` → `elementFromPoint` 校验）：
  - 固定等待后滚动仍在继续：rAF 采样 `scrollTop` 0 → 2 → 11 → 891/892
    （42ms 内完成）；CI x86_64 慢机上同一时序推进到最大值（240：1000；
    49.3：1063），见上 trace 快照。
  - 按 CI trace 实测 `scrollTop` 复现命中：设 `scrollTop=1000`（240 实测值）时
    框 rect y=155.13、中心 166.125 在容器顶边 173.25 之上，
    `elementFromPoint(397.359375, 166.125)` 返回 `DIV.tpl-toolbar`，
    `elementFromPoint(397.34375, 103.125)` 返回 `DIV.modal-head`，均不返回
    `.tpl-box`；设 `scrollTop=1063`（49.3 实测值）时框 y=92.13–114.13，
    整体位于容器顶边之上。
  - 对照组：滚动稳定、框在可视区内时同一拖拽成功（`style.left=300,
    top=650`，xDiff=0），说明产品拖拽逻辑本身正常，失效条件是起点不在滚动
    容器可视区内。
- 说明：本机 Docker 为 linux/arm64，CI 为 linux/x86_64；CI 慢机上滚动推进到
  最大值由 trace 快照直接证明，本机探针补证「固定等待后滚动仍在动」与
  「记录起点命中弹窗 chrome 而非框」两环。

### 开放问题收口

- **OQ-1 根因归属**：在 E2E 测试辅助的坐标量测与等待（固定等待短于平滑滚动
  时长 + 无命中校验）；模板编辑器 `scrollIntoView({behavior:"smooth"})` 是
  触发条件，产品拖拽逻辑本身正常，不改产品代码。
- **OQ-2 多轮阈值**：按计划/评审取每端 ≥3 轮，由 WI-05 执行并记录。
- **OQ-3 240px 同源**：已确认同源——同一失效形态（固定等待后滚动继续 → 起点
  在 `#tplPages` 可视区外 → `mouse.down` 落空 → `style.left` 停在默认 60），
  `240=|60−300|` 与 `49.3=|60−109.3|` 同一公式；一并由 WI-02 统一 helper 修复。
- **OQ-4 现有重试为何无效**：前提有误——5 个 49.3 run 全部早于 `8782024`，
  未执行其加固；`8782024` 未修改 `dragBoxToPoint`，之后 240 失败都发生在该
  未加固 helper。
- **OQ-5 Linux 复现**：已在本机 Docker Linux Chromium（linux/arm64）跑探针 +
  CI trace（linux/x86_64）闭环；三端 ≥3 轮回归验证由 WI-05 执行。

### 修复（WI-02：共享确定性拖拽 helper）

- 在 `e2e/tests/support/business-calibrate.ts` 收敛唯一共享
  `dragBoxToPoint(page, placementId, pageNumber, xPt, yPt)`（:86），每次
  attempt 依次：
  1. `scrollPageToTop(page, pageNumber)`（:203）：把 `#tplPages.scrollTop`
     设为该页顶部 − 8，保留 120ms 缓冲。
  2. `waitForScrollSettled(page, box)`（:166）：rAF 等滚动稳定（连续 3 帧
     `scrollTop` 差 < 0.5，最多 90 帧），再等标定框布局稳定
     （`box.boundingBox()` 连续两次采样 x/y/width/height 差均 ≤ 0.5，最多约
     30 次采样，变化则重计）。
  3. 稳定后重新量 `pageBox` / `boxBox`，按 `#tplZoom` 显式换算；起终点换算
     由 `e2e/tests/support/calibrate-drag-math.ts` 的 `dragStartX/Y`、
     `dragEndX/Y` 提供（:105-108）：
     `endX = pageBox.x + xPt * scale + boxBox.width / 2`、
     `endY = pageBox.y + yPt * scale + boxBox.height / 2`（不假设 1px = 1pt）。
  4. `document.elementFromPoint(startX, startY)` 必须命中本框
     （`closest(".tpl-box").dataset.id === placementId`）才 `mouse.down`，
     否则本轮不按下、重新测量重试。
  5. `mouse.move → down → move(steps:12) → up` 后等 2 个 rAF 读
     `style.left/top`，按 `withinDragTolerance(left / scale, xPt) &&
     withinDragTolerance(top / scale, yPt)` 判定到位（`|实际 − 目标| <= 2`）。
- 最多 3 次 attempt（:95），耗尽抛
  `框 <id> 拖动未到位：目标 (<xPt>, <yPt>)，实际 (<left>, <top>)`（:142-145）。
- `dragPlacementToAnchor`（:69）只做 `targetFor(spec)` 后转调
  `dragBoxToPoint`（:75），不再有自己的拖拽/重试实现；
  `template-assist.spec.ts` 删除本地 `dragBoxToPoint` / `scrollPageToTop`
  副本，改从 `./support/business-calibrate` import（:19-20），4 个调用点不变
  （:225 / :227 / :235 / :237）。两处调用点零差异（REQ-002、REQ-003）。
- 门禁不放松：阈值保持 `<= 2px`，不 skip/quarantine、不删断言、不改
  `e2e/playwright.config.ts` 的 retries；未改产品业务代码、未引入新依赖
  （REQ-005、REQ-006）。
- 回归覆盖（WI-03）：`e2e/tests/template-calibrate-drag.spec.ts`（滚动未稳 /
  布局未稳 / 起点未命中三种形态）与 `e2e/tools/calibrate-drag-math.test.mjs`
  （0.75 / 1 / 1.25 / 1.5 / 2 缩放换算自检）由 WI-03 补齐，结果以 WI-03 记录为准。
  评审修复 SR-01（2026-12-26，提交 `d5b1a44`）：数学自检改为直接 import 共享
  helper 实际调用的 `e2e/tests/support/calibrate-drag-math.ts`（`dragStartX/Y`、
  `dragEndX/Y`、`withinDragTolerance`），删除测试内公式副本与源码正则守卫；
  `e2e/tools` 79 tests / 79 pass（反例：临时破坏 `dragEndX` 的 scale 换算后
  3 条数字用例转红，还原后全绿）。

### 三端验证结果

三端多轮验证（Linux Chromium / Windows Chromium / macOS WebKit，每端 ≥3 轮）
由汇聚工作项 WI-05 执行并记录。worktree `te-wxfs3` 先并入 WI-02 `31801e1`、
WI-03 `1b3c90e`、WI-04 `78acbc8`（merge 提交 `60e198d`），被测 CLI 由该
worktree 重建：`腾手 v0.2.0-alpha.58 (60e198d)`。

统一命令（计划 Verification 3）：

```bash
cd e2e && E2E_BROWSER=<browser> npx playwright test tests/business-acceptance.spec.ts tests/template-assist.spec.ts --grep "场景 C|重叠提醒" --repeat-each=3
```

说明：`--grep "重叠提醒"` 同时匹配 `template-assist.spec.ts` 的 describe 标题
「占位符提示 / 重叠提醒 / 白底遮盖」，因此每轮实际运行该 spec 全部 3 条 +
场景 C 1 条；`--repeat-each=3` 每端共 12 条用例。

| 端 | 环境与命令 | 轮次 | 结果 |
| --- | --- | --- | --- |
| Linux · Chromium | Docker 29.8.2（macOS arm64 宿主）镜像 `tengshou-e2e-linux:v1.65.1`（基于 `mcr.microsoft.com/playwright:v1.65.1-noble`，Ubuntu 24.04.5、Playwright 1.65.1、Chromium 1255、linux/arm64；加装 LibreOffice 24.2.7.2、fonts-arphic-uming、fonts-noto-cjk、ffmpeg 含 overlay 与 libvpx-vp9）；CLI `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/tengshou-cli`；`E2E_BROWSER=chromium E2E_REQUIRE_DOCX=1 TENGHSHOU_FONT=/usr/share/fonts/truetype/arphic/uming.ttc` | 3（`--repeat-each=3`） | **12 passed (3.8m)**（场景 C 3/3：1.6m / 1.6m / 1.4m；template-assist 9/9） |
| macOS · WebKit | 本机 Darwin 27.3.0 arm64，Playwright 1.65.1，WebKit 2388；`go run ./tools/tengshoubuild build cli` 产物；`E2E_BROWSER=webkit` | 3（`--repeat-each=3`） | **12 passed (4.5m)**（场景 C 3/3：2.3m / 2.2m / 1.7m；template-assist 9/9） |
| Windows · Chromium | 本环境无 Windows runner，且本步 `push=false` 不触发远端 CI | — | **未执行（accepted risk / F-TE-1 waiver）**：starter review synthesis 已按 accepted risk 处置；待在 CI `windows-latest`（`ci.yml` / `e2e-full.yml`）用同一命令复跑确认 |

回归用例 `e2e/tests/template-calibrate-drag.spec.ts` 的 Linux Chromium 多轮记录
（评审修复 SR-02，2026-12-26，worktree `te-wxfs3` @ `d5b1a44`；CLI 由该 worktree
以 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o /tmp/ts-linux/tengshou-cli ./cmd/tengshou-cli`
重建，镜像与环境同 Linux 行，另设 `TENGHSHOU_CLI=/usr/local/bin/tengshou-cli`）：

| 端 | 命令 | 轮次 | 结果 |
| --- | --- | --- | --- |
| Linux · Chromium | `cd e2e && npx playwright test tests/template-calibrate-drag.spec.ts --repeat-each=3 --output=/tmp/pw-out` | 3（`--repeat-each=3`） | **9 passed (57.1s)**（3 条 × 3 轮全绿） |

此前 WI-03 记录的同 spec macOS Chromium `9 passed (27.6s)` 与 macOS WebKit
`9 passed (27.0s)` 仍然有效（SR-01 行为不变，仅自检改为复用真实换算函数）。

修复后已完成的本地冒烟（WI-02，worktree `te-vn1u6` 提交 `31801e1`，被测二进制
由该 worktree 重建）：

| 端 | 命令 | 结果 |
| --- | --- | --- |
| macOS · WebKit | `cd e2e && npx playwright test tests/template-assist.spec.ts` | 3 passed (13.3s) |
| macOS · Chromium | `cd e2e && E2E_BROWSER=chromium npx playwright test tests/template-assist.spec.ts` | 3 passed (9.2s) |
| macOS · WebKit | `cd e2e && npx playwright test tests/business-acceptance.spec.ts --grep "场景 C"` | 1 passed (1.7m) |
| 用例清单 | `cd e2e && npx playwright test --list` | 98 tests in 42 files（基线未丢） |

补充说明：

- Linux 侧为 linux/arm64 容器（CI 为 linux/x86_64）；原失败用例在
  `--repeat-each=3` 下 3 轮全绿，未出现 49.3px / 240px 失败；回归 spec
  `template-calibrate-drag.spec.ts` 同端 `--repeat-each=3` 9 passed (57.1s)。
- Windows 侧：本 worktree 无 Windows 执行环境且本步不 push 到远端
  （`push=false`、`open_pr=false`），未实跑；starter review synthesis 已按
  accepted risk 处置（F-TE-1 waiver），记录为剩余风险，待 CI windows-latest
  用同一命令复跑确认。

### 修复与再遇口径

- 修复详情见上「修复（WI-02：共享确定性拖拽 helper）」；门禁不变：保持
  `<= 2px`，不 skip/quarantine、不删断言、不改 `playwright.config.ts` 的
  retries。
- 修复合入前再遇同签名 flake：按既有口径 `gh run rerun --failed` 放行，并在
  `docs/e2e-flake-ledger.md` 记录。
