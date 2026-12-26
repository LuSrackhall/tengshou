# E2E Flake 台账

规则见 [E2E 可靠性治理](e2e-reliability.md)。**首轮失败（first attempt）必须记录**：
first attempt 失败后 retry 通过 = flaky，不得只记 final 被 retry 掩盖。

每次 E2E 运行后执行 `node scripts/e2e-flake-ledger.mjs --report e2e/test-results/e2e-flake-report.json --ledger docs/e2e-flake-ledger.md`
把该次的 flaky / first-attempt 失败行追加到下表（`docs/e2e-flake-ledger.md` 的
`e2e-flake-ledger` 标记块由脚本维护，勿手工改动块内行）。

<!-- e2e-flake-ledger:start -->
| 日期 | Run | 用例（file:line） | 标题 | first attempt | attempts | final | 处置 |
| --- | --- | --- | --- | --- | --- | --- | --- |
<!-- e2e-flake-ledger:end -->

## 2026-12-20 已知 top flake 基线（人工记录，非脚本生成）

来源：`plans/e2e-reliability/windows-e2e-flake-special.md` 的 #146/#147/#148/#149
共 10 个失败窗口（failed + flaky 均计）：

| 用例（file:line） | 出现次数 | 处置 |
| --- | ---: | --- |
| receipt-pdf.spec.ts:182 | 7 | top flake 稳定性修复 |
| asset-dynamic-fields.spec.ts:184 | 4 | top flake 稳定性修复 |
| field-delete.spec.ts:159 | 3 | top flake 稳定性修复 |
| contract-quick-party-a.spec.ts:155 | 3 | top flake 稳定性修复 |
| asset-rent-schemes.spec.ts:169 | 2 | quarantine（e2e/quarantine.txt） |
| contract-inline-archive.spec.ts:320 | 2 | quarantine（e2e/quarantine.txt） |
| contract-multi-asset.spec.ts:124 | 1 | 观察 |
| money-words.spec.ts:122 | 1 | 观察 |
| job-progress.spec.ts:86 | 1 | 观察 |
| party-self-flag.spec.ts:129 | 1 | 观察 |
| mcp-activity.spec.ts:13 | 1 | 观察 |

## 2026-12-26 标定拖框 flake 记录（人工记录）

根因与证据见 [E2E 可靠性治理](e2e-reliability.md)「2026-12-26 标定拖框 flake
根因记录」。数据来源：各 run attempt 1 失败日志与 `e2e-report-linux-chromium`
工件；job 内 retry #1 同样失败，之后经 rerun 通过（45586189258 attempt 2
job 139116132069、46150672933 attempt 2 job 141000187609 均为 success）。
修复合入前再遇同签名 flake，按既有口径 `gh run rerun --failed` 放行并在本段
记录。

| 日期（UTC） | Run | 用例（file:line） | 标题 | first attempt | attempts | final | 处置 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 2026-11-25 | 45550535285 | business-acceptance.spec.ts:358 → support/business-calibrate.ts:91 | 场景 C：真实业务场景验收（标定拖框 x 未到位 49.3） | failed（49.3） | 2（均 failed） | failed（job 138990508334） | rerun 放行并记录；根因见 2026-12-26 节 |
| 2026-11-25 | 45586189258 | 同上（business-calibrate.ts:91） | 场景 C：真实业务场景验收（标定拖框 x 未到位 49.3） | failed（49.3） | 2（均 failed） | failed（job 139108436264） | rerun 放行并记录（attempt 2 success） |
| 2026-11-26 | 45743603474 | 同上（business-calibrate.ts:91） | 场景 C：真实业务场景验收（标定拖框 x 未到位 49.3） | failed（49.3） | 2（均 failed） | failed（job 139654345285） | rerun 放行并记录 |
| 2026-11-26 | 45743624433 | 同上（business-calibrate.ts:91） | 场景 C：真实业务场景验收（标定拖框 x 未到位 49.3） | failed（49.3） | 2（均 failed） | failed（job 139654418958） | rerun 放行并记录 |
| 2026-11-26 | 45865337687 | 同上（business-calibrate.ts:91） | 场景 C：真实业务场景验收（标定拖框 x 未到位 49.3） | failed（49.3） | 2（均 failed） | failed（job 140066799053） | rerun 放行并记录 |
| 2026-11-28 | 46150672933 | template-assist.spec.ts:253（dragBoxToPoint :166 ← :292） | 重叠提醒：同页公章压字段框保存告警可定位，跨页同坐标不提示（x 未到位 240） | failed（240） | 2（均 failed） | failed（job 140996495588） | rerun 放行并记录（attempt 2 success） |
| 2026-11-30 | 46462753330 | template-assist.spec.ts:253（dragBoxToPoint :166 ← :292） | 重叠提醒：同页公章压字段框保存告警可定位，跨页同坐标不提示（x 未到位 240） | failed（240） | 2（均 failed） | failed（job 142003300418） | rerun 放行并记录 |

修复与验证：WI-02 在 `e2e/tests/support/business-calibrate.ts` 收敛唯一共享
`dragBoxToPoint`（`dragPlacementToAnchor` 与 `template-assist.spec.ts` 同调该
helper），门禁不放松；修复详情与三端 ≥3 轮验证结果见
[E2E 可靠性治理](e2e-reliability.md)「2026-12-26 标定拖框 flake 根因记录」的
「修复（WI-02：共享确定性拖拽 helper）」与「三端验证结果」小节。

WI-05 三端多轮验证记录（2026-12-26，worktree `te-wxfs3` 并入 WI-02/WI-03/WI-04，
CLI `腾手 v0.2.0-alpha.58 (60e198d)`；统一命令
`cd e2e && E2E_BROWSER=<browser> npx playwright test tests/business-acceptance.spec.ts tests/template-assist.spec.ts --grep "场景 C|重叠提醒" --repeat-each=3`）：

| 端 | 轮次 | 结果 |
| --- | --- | --- |
| Linux · Chromium（Docker `playwright:v1.65.1-noble` + LibreOffice 24.2.7.2，linux/arm64） | 3 | 12 passed (3.8m) |
| macOS · WebKit（本机 Darwin 27.3.0 arm64，Playwright 1.65.1） | 3 | 12 passed (4.5m) |
| Windows · Chromium | — | 未执行（synthesis 已按 accepted risk 处置，F-TE-1 waiver）：本环境无 Windows runner 且本步不 push 触发 CI，待 CI `windows-latest` 用同一命令复跑确认 |

通用门禁（同 worktree）：`gofmt -l ./cmd ./internal ./tools` 空、`go vet ./...`
无输出、`go test -count=1 ./...` 全绿、`cd frontend && npm run typecheck && npm run build`
通过、`bash scripts/check-frontend-structure.sh` 通过、`cd e2e && npm run test:tools`
79 pass、`cd e2e && npx playwright test --list` 101 tests in 43 files（基线
98 tests in 42 files，只增不减）；`git diff -- e2e/playwright.config.ts` 为空、
无新增 skip/fixme/quarantine、`<= 2px` 阈值原样保留。

评审修复补录（2026-12-26，worktree `te-wxfs3` @ `d5b1a44`，SR-01/02/03）：
`e2e/tests/template-calibrate-drag.spec.ts` 在 Linux Chromium（Docker
`tengshou-e2e-linux:v1.65.1`，linux/arm64）`cd e2e && npx playwright test
tests/template-calibrate-drag.spec.ts --repeat-each=3 --output=/tmp/pw-out`
→ 9 passed (57.1s)（3 条 × 3 轮）；`e2e/tools/calibrate-drag-math.test.mjs`
改为直接 import 共享 helper 的 `e2e/tests/support/calibrate-drag-math.ts`
（删除本地公式副本与源码正则守卫），`npm run test:tools` 79 tests / 79 pass；
Windows · Chromium 按 starter review synthesis 记 accepted risk（F-TE-1 waiver），
待 CI `windows-latest` 用同一命令复跑确认。
