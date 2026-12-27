# 计费规则与账单口径（billing）

本文说明合同计费引擎（`internal/service/billing_rules.go`、`billing_engine.go`）的
规则模型、日期语义、折算与尾差口径，以及需求开放问题的正式决议。

> 边界说明：本文针对 `bills` 账单的计费口径；既有合同资产租金计价
> （`contracts.termination_receivable`、`TerminationSettlement`）仍遵循
> [`docs/rental-billing.md`](rental-billing.md)，两者互不引用、互不影响。
> `rate_cents` 预填只把 `contract_assets` 签约快照作为建议单价来源，不改变账单计费引擎口径。

## 1. 规则模型（7 项可配置字段）

`BillingRules` 共 7 项可配置字段（其中 `day_to_month` 含两个子字段），金额一律以
**整数分（`int64`）** 保存与计算：

| 字段 | JSON 键 | 取值 | 默认值 |
| --- | --- | --- | --- |
| 计费单位 | `unit` | `month` / `day` / `night` | `month` |
| 月租口径 | `month_basis` | `calendar`（自然月）/ `contract`（合同月） | `calendar` |
| 折算分母 | `prorate_denominator` | `actual`（当月实际天数）/ `30`（固定 30 天） | `actual` |
| 退租边界 | `boundary` | `head_only`（算头不算尾）/ `head_tail`（算头算尾） | `head_only` |
| 日转月 | `day_to_month` | `{enabled: bool, month_days: int}` | `{enabled: false, month_days: 30}` |
| 退租折算 | `termination_prorate` | `true` / `false` | `true` |
| 单价 | `rate_cents` | 正整数（分），必填 | `0`（未配置，生成前必填） |

校验规则（`BillingRules.Validate`）：
- 4 个枚举字段必须落在上述取值集合内；2 个布尔字段为布尔值。
- `day_to_month.month_days` 允许 **1～31** 的整数，越界报中文校验错误。
- `rate_cents` 必须 `> 0`，缺失或非正数报中文校验错误。

## 2. 有效规则解析与来源

解析链：`contract_billing.rules_json` → `app_meta.billing_rules_default` → 内置默认。
- `ResolveBillingRules` 返回有效规则与 `source`（`global` 全局默认 / `contract` 合同覆盖），
  供合同表单与详情标注「全局默认 / 合同覆盖」。
- 合同级覆盖支持部分字段合并到全局默认后保存完整规则；`contract_billing.rate_cents`
  始终与 `rules_json.rate_cents` 保持一致。

## 3. 日期语义与分段算法

所有计费周期均为**闭区间 `[start, end]`**，计费天数 `= end - start + 1`：
- `lease_start` 为起租日（计费第一天），`lease_end` 为到期日（自然到期恒含尾）。
- `boundary` **只作用于 `terminated_on`（提前退租交还日）**：
  - `head_only`（默认）：最后计费日为 `terminated_on - 1`；
  - `head_tail`：最后计费日为 `terminated_on`；
  - 无论哪种边界，最后计费日都不超过 `lease_end`；自然到期不受 `boundary` 影响。

分段算法：
- **月租·自然月（`calendar`）**：按自然月切首段 / 中间整月 / 末段；整月段按
  `rate_cents`，不足整月段按 `round_half_up(rate_cents × 段天数 ÷ 段所在自然月实际天数)`。
  例：月租 3000 元，2026-01-15 起租、01-31 到期 → `17/31` 天折算 = 1645.16 元。
- **月租·合同月（`contract`）**：以合同起租日（分段请求的 `start`）为锚点逐月 +1 月，
  遇月底取月末（1/31 → 2/28 → 3/31 → 4/30），即「下一个对日为下一合同月首日」。
  整月段按 `rate_cents`；首末不足段按 `prorate_denominator` 折算，**不足段跨自然月时
  按自然月再分段**，分别以各自然月实际天数（或固定 30）为分母逐项舍入。
- **日租 / 间夜（`day` / `night`）**：单位数 `= end - start + 1`（今天入住明天离店，
  租期止写今天，即为 1 间夜），每单位 `rate_cents`。默认不自动转月租；开启
  `day_to_month.enabled` 时先按 `month_days` 折算整月、剩余天数按日租（如 31 天、
  `month_days=30` → 1 个月 + 1 天）。

## 4. 舍入、尾差吸收与规则快照

- **整数舍入**：全部金额均为整数分，使用自实现的整数 half-up（`roundHalfUpDiv`），
  计算过程**不引入任何 float 金额运算**。
- **明细行 `BillDetailLine`**：包含 `kind`（`rule` / `full_month` / `prorated` /
  `daily` / `termination_full_month` / `tail_adjustment`）、`label`（中文计算过程说明）、
  `days`、`denominator`、`rate_cents`、`amount_cents`，逐行展示规则、整月部分、折算部分，
  各项之和等于账单总额。
- **尾差吸收**：
  - `whole` 整段模式只出 1 张账单，`amount_cents` 即全段总额，不存在「末期吸收尾差」。
  - `monthly` 按月批量生成时，先按各期规则逐期计算，**末期 = 全段一次性总额 − 前 N−1 期
    合计**，保证 `Σ 各期 == 全段一次性总额`（例如 1000 分按月 3 期 → 333、333、334）。
  - 单独逐期手工调用且账单末期对齐合同最后计费日时，末期同样以「剩余期间全段总额 −
    同合同已生成 `generated` 账单合计」吸收尾差。
- **规则快照**：账单生成时冻结 `rule_snapshot_json`（包含完整规则、`source`、起止日期、
  明细行与总额），后续修改全局或合同规则不影响已生成账单的明细读取。
- **生成与作废（由 WI-03 服务编排层执行）**：`GenerateBills` 持有 `s.writeLock()`
  并在单个 SQLite 事务内完成「周期查重 → `billing_no_seq:BZ-YYYY-` 高水位取号 → 插入账单 →
  写变更记录」，内部调用本包的 `ComputeBillSnapshots` / `TerminationBillPlan`。同合同同
  `[period_start, period_end]` 至多一张 `generated` 账单；作废仅 `generated → voided` 并保留
  `bill_no` 与快照，作废后可重新生成同周期新记录。

## 5. 开放问题决议

1. **`termination_prorate=false` 时的口径**：
   - 仅作用于**提前退租末期**（`CalculateBill` 的 `isTermination=true` 或
     `TerminationBillPlan` / `ComputeFinalPeriodSnapshot` 路径）；日常整段或按月
     生成仍按 `prorate_denominator` 正常折算。
   - 提前退租末期不足一个完整周期的末段沿用整月规则计费（按整月单价 `rate_cents`
     计整月，明细行 `termination_full_month`）。
   - **不引入退款单**：系统只出具末期账单，不生成负数退款单；调用方通过已生成账单
     合计（`priorBilledCents`）在末期中抵扣/吸收尾差。
2. **`day_to_month.month_days` 取值范围**：允许 **1～31** 的任意整数，默认 30；
   小于 1 或大于 31 时校验报错。
3. **与 Package 3（WI-03 服务层编排）的分工**：本包提供纯计算与解析接口
   （`CalculateBill`、`ComputeBillSnapshots`、`ComputeFinalPeriodSnapshot`、
   `TerminationBillPlan`、`ResolveBillingRules`、`DetectContractRateCents` 以及
   `DetailJSON` / `SnapshotJSON`），均不持有 `s.writeLock()`、不写数据库。
   WI-03 的 `GenerateBills` / `VoidBill` / `TerminateContract` 在持有 `s.writeLock()`
   的写事务内直接调用上述不加锁引擎函数，完成周期查重、`billing_no_seq:BZ-YYYY-`
   高水位取号与写入；终止时若末期账单生成失败，终止事务整体回滚，不半成功提交。
   进入已终止只能经终止动作（编辑保存/新建/导入设置已终止会被拒绝 `invalid_status`），
   因此退租末期账单只随终止动作在同一事务内生成、失败整体回滚。

## 6. 导出函数一览（供 WI-03 及 UI/HTTP 层调用）

- `DefaultBillingRules()` / `BillingRules.Validate()` / `MergeBillingRules(base, override)`
- `ResolveBillingRules(ctx, contractID)` → `(BillingRules, source, error)`，只读解析链
- `EffectiveBillingEnd(rules, leaseEnd, terminatedOn)` → 闭区间最后计费日
- `CalculateBill(rules, start, end, isTermination...)` → `*RuleSnapshot`（含分段明细与总额）
- `SplitBillingPeriods(rules, mode, start, end)` → 期次列表（`mode` 取 `BillingModeWhole` / `BillingModeMonthly`）
- `ComputeBillSnapshots(rules, mode, start, end, priorGeneratedCents, isTermination)`
  → 按期次冻结的快照（批量 `monthly` 末期自动吸收尾差，`Σ 各期 == 全段一次性总额`）
- `ComputeFinalPeriodSnapshot(rules, leaseStart, start, end, priorBilledCents, isTermination)`
  → 单独逐期手工生成末期时的尾差吸收快照
- `TerminationBillPlan(rules, leaseStart, leaseEnd, terminatedOn, priorBilledCents)`
  → 提前退租末期区间与快照（不加锁，供 `TerminateContract` 在写事务内调用）
- `BillDetailLines(snap)` / `snap.DetailJSON()` / `snap.SnapshotJSON()` /
  `ParseBillDetailJSON` / `ParseRuleSnapshotJSON`
- `DetectContractRateCents(data, fields)` → `(rateCents, ok)`（`rate_cents` 预填）

### `rate_cents` 预填来源（`prefill_state`）

`ContractBillingView.prefill_state`（`omitempty`）标明 `prefill_cents` 的来源与口径：

| `prefill_state` | 来源与口径 |
| --- | --- |
| `contract_field` | 合同级动态字段命中（`DetectContractRateCents`，精确） |
| `assets_monthly` | `pricing_mode=assets` 且合同级字段未命中：`contract_assets` 签约快照全部 `natural_month` 月租合计（精确） |
| `assets_estimated` | 同上，含至少一件 `annual_average`：年租 ÷ 12 四舍五入到分（估算/合计口径） |
| `assets_unconvertible` | 有资产签约快照但含 `daily_to_month`、未知方案或租金缺失/非法，无法折算为单一固定月租（`prefill_found=false`，无 `prefill_cents`） |
| 空（省略） | 无任何来源：`manual` 合同无租金字段，或 `assets` 合同无资产快照 |

- 合同级动态字段（`contract.Data` 的 `rent` / `monthly_rent` / `daily_rent` 或 label 含「月租金」/「日租金」的金额字段）始终优先。
- 仅未命中且 `pricing_mode=assets` 时读 `contract.Assets` 签约快照（`GetContract` 已按 `position` 加载，不读资产档案现值，不按退租过滤；已终止合同仍按签约快照预填）。
- `daily_to_month`（各月 = `daily_rent × 当月天数`）无固定月租，不编造预填值；混合方案中只要含 `daily_to_month` 即按 `assets_unconvertible` 处理。
- `GetContractBilling`、`UpdateContractBilling`（未给 `rate_cents` 时回填）、`GenerateBills`（未传 `rate_cents` 时回填）与 `PrefillContractRateCents` 共用同一推导；预填只把 `contract_assets` 快照作为建议单价来源，不改变账单计费引擎口径。

