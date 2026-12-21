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
