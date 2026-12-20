# E2E 可靠性治理

依据：`plans/e2e-reliability/requirements.md`、`plans/e2e-reliability/implementation-plan.md`
与 `plans/e2e-reliability/windows-e2e-flake-special.md`（2026-12-20 数据）。

## 目标

E2E 不再用 38 个 spec 全量当 blocking 主门禁，改为两层，并把 flake 变成可观测、
可治理的账：

- **核心冒烟（blocking）**：`e2e/smoke.list.json` 白名单（≤10 条，当前 4 个文件
  7 条用例），CI 的 `E2E 界面测试（Windows · Chromium / Linux · Chromium）` job
  只跑 `npm run test:smoke`。job 名与 required 语义不变。
- **扩展全量（非阻塞）**：`.github/workflows/e2e-full.yml`（每日 UTC 18:00
  schedule + `workflow_dispatch`，Windows/Linux 两端）跑 `npm run test:full`
  全量 38 spec；不配 `pull_request` 触发，不进 required checks，失败只作观察与
  flake 台账输入。
- 不删 E2E 覆盖、不改产品业务代码、不引入外部服务。

## 核心冒烟选择

- `e2e/smoke.list.json` 是核心冒烟的唯一事实源：`entries[].file` 相对 `e2e/`
  根，`entries[].titleRegex` 可选（匹配 Playwright 完整标题）。
  当前条目：`tests/contract-flow.spec.ts`、`tests/workbench-home.spec.ts`、
  `tests/payments-receipts.spec.ts`、`tests/contract-lifecycle.spec.ts`
  （4 个文件 7 条 test，符合 ≤10 条预算；覆盖合同主流程、工作台首页、收款收据、
  合同生命周期四条发布形态关键路径）。按实际耗时优先级：
  contract-flow > workbench-home > payments-receipts > contract-lifecycle。
- `e2e/tests/support/smoke-selection.ts` 读取白名单并应用 `e2e/quarantine.txt`
  的排除（`selectSmokeTests`）；`e2e/playwright.smoke.config.ts` 把它变成
  Playwright 的 `testMatch` + `grep: /@smoke/` + `grepInvert`，仅
  `npm run test:smoke` 使用。白名单 spec 的 describe 加 `@smoke` 标记（只加标记，
  不改断言）：`npx playwright test --list --grep @smoke` 只列白名单。
- `npm run test:full` = `playwright test`（原命令原样可用），跑全量 38 spec。
- **改 smoke 的审批规则**：`e2e/smoke.list.json` 的任何增删改需 PR 说明并 review；
  白名单只收发布形态关键路径（≤10 条）；新增 @smoke 只加标记不改断言；全量
  extended 仍由 e2e-full 每日跑。quarantine 命中项不进 blocking 冒烟（见下）。

## flake 报告与台账

- `e2e/tests/support/flake-reporter.ts` 是 Playwright Reporter，每次运行结束写
  `e2e/test-results/e2e-flake-report.json`：`schemaVersion: 1`、`generatedAt`、
  `tests[]`，每条记录 `file`、`titlePath`、`projectName`、`line`、`attempts`、
  `firstAttemptStatus`、`finalStatus`、`flaky`、`durationMs`。
  - `attempts` = result.retry 次数 + 1（含首次 attempt）；`firstAttemptStatus`
    是首次 attempt 的 status（不被 retry 掩盖）；`finalStatus` 是最后一次 status。
  - `flaky` = firstAttemptStatus 非 `passed` 且 finalStatus 为 `passed`
    （first attempt 失败、retry 通过）。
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
  `isQuarantined`）。当前按规则入表：`tests/asset-rent-schemes.spec.ts`、
  `tests/contract-inline-archive.spec.ts`（2026-12-20 窗口各 2 次）。
- 周度度量：每周汇总 flake 率（attempts、firstAttemptFailRate、top 用例）；
  目标核心冒烟 0 flake。

## 38 个 spec 逐文件分类表

分类：`smoke`（blocking 核心冒烟白名单）/ `extended`（扩展层全量非阻塞）/
`downshift-to-go`（纯数据/接口断言已下沉 Go 测试，E2E 覆盖保留不删）。
合计 38 个：smoke 4、extended 31、downshift-to-go 3。

| 序号 | 文件 | 分类 | 说明 |
| ---: | --- | --- | --- |
| 1 | e2e/tests/asset-dynamic-fields.spec.ts | extended | 动态字段表单；top flake 治理 |
| 2 | e2e/tests/asset-lease-info.spec.ts | extended | 资产在租信息 |
| 3 | e2e/tests/asset-rent-schemes.spec.ts | extended | 租金方案；quarantine |
| 4 | e2e/tests/assets-crud.spec.ts | extended | 资产 CRUD |
| 5 | e2e/tests/brand-icon.spec.ts | extended | 品牌图标 |
| 6 | e2e/tests/business-acceptance.spec.ts | extended | 真实业务场景验收报告（长） |
| 7 | e2e/tests/business-report-html.spec.ts | extended | 报告 HTML 纯数据渲染断言 |
| 8 | e2e/tests/business-video-pip.spec.ts | extended | 画中画合成 |
| 9 | e2e/tests/contract-countdown.spec.ts | downshift-to-go | 剩余天数的纯数据断言已下沉 Go |
| 10 | e2e/tests/contract-flow.spec.ts | smoke | 场景 A 合同主流程 |
| 11 | e2e/tests/contract-form-groups.spec.ts | extended | 合同表单分组 |
| 12 | e2e/tests/contract-form-ui.spec.ts | extended | 合同表单 UI |
| 13 | e2e/tests/contract-inline-archive.spec.ts | extended | 档案内联新建；quarantine |
| 14 | e2e/tests/contract-ledger-columns.spec.ts | extended | 台账列设置 |
| 15 | e2e/tests/contract-lifecycle.spec.ts | smoke | 场景 G 合同生命周期 |
| 16 | e2e/tests/contract-multi-asset.spec.ts | extended | 多资产合同 |
| 17 | e2e/tests/contract-number.spec.ts | downshift-to-go | 合同编号的纯数据断言已下沉 Go |
| 18 | e2e/tests/contract-quick-party-a.spec.ts | extended | 空档案库内联建档；top flake 治理 |
| 19 | e2e/tests/enroll-poster-print.spec.ts | extended | 自助录入海报打印 |
| 20 | e2e/tests/enroll-poster-reuse.spec.ts | extended | 自助录入海报复用 |
| 21 | e2e/tests/field-delete.spec.ts | extended | 字段删除；top flake 治理 |
| 22 | e2e/tests/field-key-autogen.spec.ts | extended | 字段键自动生成 |
| 23 | e2e/tests/job-progress.spec.ts | extended | 长操作真实进度 |
| 24 | e2e/tests/mcp-activity.spec.ts | extended | MCP 跨层联动 |
| 25 | e2e/tests/money-words.spec.ts | downshift-to-go | 金额中文大写的纯数据断言已下沉 Go |
| 26 | e2e/tests/nav-groups.spec.ts | extended | 顶栏导航分组 |
| 27 | e2e/tests/party-documents.spec.ts | extended | 主体证件 |
| 28 | e2e/tests/party-enroll.spec.ts | extended | 主体登记 |
| 29 | e2e/tests/party-self-flag.spec.ts | extended | 主体自助标记 |
| 30 | e2e/tests/payments-receipts.spec.ts | smoke | 场景 S4 收款与收据 |
| 31 | e2e/tests/performance-dashboard.spec.ts | extended | 履约看板 |
| 32 | e2e/tests/realtime-fallback.spec.ts | extended | 实时事件降级 |
| 33 | e2e/tests/receipt-pdf.spec.ts | extended | 收据三联 PDF；top flake 治理 |
| 34 | e2e/tests/signature-reuse.spec.ts | extended | 签名复用 |
| 35 | e2e/tests/template-assist.spec.ts | extended | 模板标定辅助 |
| 36 | e2e/tests/termination-settlement.spec.ts | extended | 终止结算 |
| 37 | e2e/tests/tutorial-html.spec.ts | extended | 教程 HTML 纯数据渲染断言 |
| 38 | e2e/tests/workbench-home.spec.ts | smoke | 工作台首页 |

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
通过。同一 spec 连续 3 次通过留待 CI 复跑确认（见 Remaining Risks）。

## 本地轻量验证记录（2026-12-21）

- `node --check scripts/e2e-flake-ledger.mjs`：通过（exit 0）。
- `node --test e2e/tools/e2e-flake-ledger.test.mjs`：通过（7 tests）。
- `node --test e2e/tools/smoke-selection.test.mjs`：通过（5 tests）。
- `cd e2e && npx playwright test --list --grep @smoke`：通过（7 tests in 4 files，恰好白名单）。
- `cd e2e && npx playwright test --list`：通过（64 tests in 38 files，全量未丢）。
- `python3 -c "import yaml; yaml.safe_load(open('.github/workflows/e2e-full.yml'))"`：通过。
- `go test -count=1 ./internal/...`：全绿；`gofmt -l ./cmd ./internal ./tools`：空。
- `bash scripts/check-frontend-structure.sh`：通过。
- 按约定不在本地跑全量 E2E。
