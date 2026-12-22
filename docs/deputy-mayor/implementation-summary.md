---
schema: gc.build.implementation-summary.v1
workflow:
  id: te-sj9ql
  formula: do-work
methodology:
  pack: gascity
  name: build-basic
producer:
  formula: do-work
  stage: implement
  attempt: 1
status: approved
trace:
  upstream:
    - path: beads/te-vmo0n
      hash: bead:te-vmo0n
      ids:
        - REQ-001
        - REQ-002
        - REQ-003
        - REQ-004
        - REQ-005
        - REQ-006
        - REQ-007
    - path: plans/deputy-mayor-automation/requirements.md
      hash: git:c17bb5829ed6ee978dba4723cac4a3fdbcb3787b
    - path: plans/deputy-mayor-automation/implementation-plan.md
      hash: git:c17bb5829ed6ee978dba4723cac4a3fdbcb3787b
  coverage:
    - id: REQ-001
      status: covered
    - id: REQ-002
      status: covered
    - id: REQ-003
      status: covered
    - id: REQ-004
      status: covered
    - id: REQ-005
      status: covered
    - id: REQ-006
      status: covered
    - id: REQ-007
      status: covered
---

## Summary

实现副市长后台自动推进所需的城市配置、patrol formula、city-scoped order 与常驻会话。产物只配置既有 Gas City 角色与 GitHub 工作流，不修改腾手产品代码，也不自行合入 PR 或发版。

## Intended Behavior

`deputy-mayor-patrol` order 每 20 分钟（cron `4,24,44 * * * *`）做一次本地状态检查：只有状态有变化或 60 分钟无变化看门狗（仍有 in_progress 工作）才向 mayor 投递「【副市长推进班】」轻通知，deputy-mayor active 时跳过；无变化不打扰、不唤醒。市长只把推进提示转给 `deputy-mayor` 后结束回合。副市长是市长的全权代市长，拥有市长全部能力与授权：可规划、建 bead、sling 任意 formula、协调 agent/order、做日常决策（含门禁满足后的 squash 合入与发版核验），主动推进项目改进（不限于 `user-view-review` Issue）。每轮按 `mol-deputy-mayor-patrol` 的 survey→drive→report 三步，全量扫描 PR 队列、在途 bead/workflow、worker/session、CI、Issue、发版与改进机会，选最高价值目标贯穿到底；所有 mail ≤5 行中文，详细证据写 bead 备注。硬边界：不改产品代码（走 formula）、不跳门禁、不碰 LingGan/wang_pu_tong、不注册 runner、不付费。

## Changed Files

- `docs/deputy-mayor/gc.deputy-mayor/agent.toml`：副市长角色定义（fresh wake、独立 work_dir、单活跃会话、默认 sling formula）。
- `docs/deputy-mayor/gc.deputy-mayor/prompt.template.md`：每 tick 单一 Issue、汇报义务、合入与范围边界、暂停/恢复说明。
- `formulas/mol-deputy-mayor-patrol.formula.toml`：graph.v2 patrol formula，含 `scan` / `drive-to-done` / `report` 三步；`dry_run` 变量支持只读验证。
- `orders/deputy-mayor-patrol.toml`：city-scoped cron order，`4,24,44 * * * *`，本地状态变化/60 分钟看门狗门控后向 mayor 投递轻通知。
- `orders/scripts/nudge-deputy-mayor.sh`：本地状态指纹 + watchdog + deputy-active 跳过；有变化才向 mayor 会话投递「副市长巡检班」轻通知，市长只转发 deputy-mayor，不执行巡检。
- 城市运行时安装（未入库）：`~/my-city/agents/deputy-mayor/`、`~/my-city/formulas/`、`~/my-city/orders/`，并创建别名 `deputy-mayor` 的持久会话。

## Verification

首条验证命令：`gc config show --city /Users/srackhalllu/my-city`（开始时通过，加载现有配置）。

最终证明命令：

```bash
bash -n orders/scripts/nudge-deputy-mayor.sh \
  && gc order show deputy-mayor-patrol --city /Users/srackhalllu/my-city >/dev/null \
  && gc formula show mol-deputy-mayor-patrol --city /Users/srackhalllu/my-city --json >/dev/null \
  && gc config show --city /Users/srackhalllu/my-city >/dev/null 2>&1 \
  && echo ALL_CONFIG_CHECKS_PASS
```

观察结果：`ALL_CONFIG_CHECKS_PASS`（pass）。另验证：`gc formula show mol-deputy-mayor-patrol --var dry_run=true --json` 通过；`gc formula cook mol-deputy-mayor-patrol --dry_run=true` 成功生成 5 个 bead 并全部关闭；`gc prime deputy-mayor --strict` 渲染正确 prompt；`gc session new deputy-mayor --alias deputy-mayor` 创建持久会话；`gc order check` 显示 `deputy-mayor-patrol cooldown yes never run`。dry-run 扫描确认 #147/#148/#149 已有当前 body hash 的 triage 评论，不会重复起 triage；#146 已归档排除。

| ID | Status |
| --- | --- |
| REQ-001 | covered |
| REQ-002 | covered |
| REQ-003 | covered |
| REQ-004 | covered |
| REQ-005 | covered |
| REQ-006 | covered |
| REQ-007 | covered |

## Remaining Risks

- 尚未按验收手动跑完整 #147 fix PR → CI → 市长合入 → alpha.42 → PIPELINE_ALL_PASS 真机轮；cooldown 保持未实际运行，需市长在场时执行 `gc order run deputy-mayor-patrol --var dry_run=true` 后再放开真实轮。
- 副市长会话当前为 `start-pending`；真正接收 nudge 需 runtime reconciler 将它拉起。
- 本地 pack 定义与 formula/order 安装位于 `~/my-city`，本次提交只保存可追溯源文件；另一台机器需按文档重新安装。
