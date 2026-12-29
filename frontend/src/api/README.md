# App API 客户端与契约类型

本目录是前端访问后端 `/app/api/v1` 的唯一入口（阶段 1 起）：

```
frontend/src/api/
  client.ts            fetch 封装：base、JSON、错误信封、query、超时/断连
  endpoints.ts         按域导出的 typed 调用面（barrel）
  endpoints/
    onboarding.ts      bootstrap / onboarding / events
    records.ts         fields / parties / contracts / changelog
    assets.ts          assets（资产档案）
    assetRevenue.ts    资产收益（只读）
    billing.ts         settings/billing-rules / contracts/{id}/billing / bills
    seals.ts           seals
    imports.ts         excel 导入导出
    templates.ts       templates / generation / batch / documents / converters
    jobs.ts            长操作后台任务（导入/生成/批量/Excel 的 job 化端点）
    signing.ts         signature-sessions / signature export
    system.ts          mcp / settings/font / settings/archive-reuse / settings/converter / settings/billing-rules / backup / integrity
  types.ts             契约类型 barrel（统一从 `api/types` 引入）
  types/
    assets.ts          Asset / AssetType / LeaseStatus
    assetRevenue.ts    AssetRevenueRow / AssetRevenueSummary / AssetRevenueQuery / AssetRevenueResponse
    billing.ts         BillingRules / BillDetailLine / Bill / BillingRulesView
    bootstrap.ts       Bootstrap
    common.ts          List / 错误信封 / Stats / ChangeLog / 查询基类
    documents.ts       Signature / OutputDocument / Preflight / Batch
    imports.ts         Excel 导入预览与提交
    jobs.ts            后台任务快照与 202 启动响应
    onboarding.ts      Onboarding / 自检
    records.ts         Party / Contract / FieldDefinition / Seal / Template
    requests.ts        写入请求体与列表查询参数
    settings.ts        MCP / PDF 字体状态 / Backup / Integrity
    signing.ts         SignatureSession
    templates.ts       TemplateCheck / 预览 / 生成响应 / Converter
```

## 使用方式

```ts
import { ApiError } from "../api/client";
import { getBootstrap, listParties } from "../api/endpoints";

async function load(): Promise<void> {
  try {
    const bootstrap = await getBootstrap();
    const parties = await listParties({ limit: 500, q: "村" });
    console.log(bootstrap.current_year, parties.items.length);
  } catch (error) {
    if (error instanceof ApiError) {
      // error.fields 是 422 校验错误里的逐字段问题
      console.warn(error.code, error.message, error.fields);
    }
  }
}
```

- 组件里**禁止裸 `fetch`**；下载用 `getFile` / `postFile`，上传用
  `postForm`，SSE 用 `eventsUrl(after)`。
- 路径参数用 `encodePathSegment`（端点函数内部已处理）。
- query 只用字符串/数字；`undefined`、`null` 与空串会被省略，布尔值不
  自动转换（`archived` 请传 `"1"`）。
- 写操作自动带 `X-Tengshou-App: 1`；multipart 上传不设置 Content-Type。
- 禁止 `any`：动态字段值用 `Record<string, unknown>`，响应边界在
  `client.ts` 内做一次 `unknown → T` 断言。

## 错误处理

所有失败抛 `ApiError`（`api/client.ts`）：

| 场景 | `code` | `status` | 说明 |
| --- | --- | --- | --- |
| 服务端错误信封 | 服务端 `error.code`（如 `validation`、`conflict`） | HTTP 状态 | `fields` 为逐字段错误 |
| 非 JSON 错误响应 | `http_error` | HTTP 状态 | 消息回落为 `请求失败（<status>）` |
| 无法连接 | `network` | 0 | 服务未启动 / 连接被拒绝 |
| 超过 `timeoutMs` | `timeout` | 0 | 默认不设超时；长任务不要设 |
| 成功响应无法解析 | `invalid_response` | HTTP 状态 | 本地服务返回了非 JSON |

调用方传入的 `AbortSignal` 触发时，原样抛出 `AbortError`，不包装成
`ApiError`，便于区分「用户取消」与「请求失败」。

`POST /excel/commit` 的 422 响应同时携带 `error` 与 `result`；用
`ApiError.payload` 取 `ImportCommitErrorPayload`，即可展示逐行错误。

## 契约变更流程

1. 先改 Go 侧结构（或 handler 响应）并确认字段名/JSON tag；
2. **先改** `frontend/src/api/types/` 里对应的类型（以及必要时
   `requests.ts` 的请求体），再改 `endpoints/` 里的函数签名；
3. 调用点最后改；`npm run typecheck` 必须通过；
4. 契约变更写进 PR 说明；禁止用 `any` 兜底。

序列化约定：Go `int`/`float64` → `number`；`time.Time` → RFC3339 字符串；
`omitempty` → 可选属性；Go 的 nil slice 在 JSON 里是 `null`，类型按数组
声明，展示端对可能为空的列表（`warnings`/`issues`/`items`）用 `?? []`。

## 类型 ↔ Go 源码对照清单

阶段 1 落地时逐字段核对了以下 Go 文件（截至 2026-11-23，main `e896825`）：

| 类型模块 | Go 来源 |
| --- | --- |
| `types/bootstrap.ts` | `internal/httpapi/appapi.go`（handleAppBootstrap）、`internal/model/model.go`（Stats/YearCount）、`internal/httpapi/onboarding.go` |
| `types/common.ts` | `internal/model/model.go`（List/Stats/YearCount/ChangeLog/FieldChange）、`internal/httpapi/handlers.go`（writeError/filter）、`internal/service/service.go`（FieldError/ValidationErrors） |
| `types/records.ts` | `internal/model/model.go`（Party/Contract/ContractAsset/FieldDefinition/Seal/Placement/Template/TemplateUsage/ContractDetail） |
| `types/assets.ts` | `internal/model/model.go`（Asset/AssetTypeHouse/LeaseStatus*、RentScheme） |
| `types/assetRevenue.ts` | `internal/model/asset_revenue.go`（AssetRevenueRow）、`internal/service/asset_revenue.go`（AssetRevenueSummary/AssetRevenueResult/AssetRevenueFilterEcho） |
| `types/documents.ts` | `internal/model/model.go`（Signature/OutputDocument/DocumentSignatureSnapshot）、`internal/overlay/overlay.go`（Warning）、`internal/service/documents.go`（Preflight/Batch） |
| `types/imports.ts` | `internal/service/excel.go`、`internal/httpapi/appapi.go`（importRequest） |
| `types/jobs.ts` | `internal/httpapi/jobs.go`（jobSnapshot）、`internal/service/progress.go`（Progress）、`internal/httpapi/jobapi.go`（启动请求体） |
| `types/onboarding.ts` | `internal/httpapi/onboarding.go`、`internal/service/onboarding.go` |
| `types/dashboard.ts` | `internal/model/performance.go`（PerformanceFilter/ContractPerformance/PerformanceSummary/PerformanceAmounts/PerformanceList）、`internal/service/performance.go`（DashboardContracts） |
| `types/payments.ts` | `internal/model/payments.go`（Payment/PaymentView/PaymentSummary/PaymentFilter）、`internal/service/payments.go`（PaymentInput/PaymentMethods）、`internal/service/contract_lifecycle.go`（TerminationSettlement） |
| `types/billing.ts` | `internal/service/billing_rules.go`（BillingRules/DayToMonthRules/BillDetailLine/RuleSnapshot）、`internal/service/bills.go`（BillingRulesView/ContractBillingView/BillingRulesInput/GenerateBillsInput/BillView/BillList） |
| `types/settings.ts` | `internal/httpapi/appapi.go`（MCP）、`internal/service/backup.go`、`internal/backup/backup.go`、`internal/httpapi/backupapi.go`、`internal/service/font_status.go`（PDFFontStatus） |
| `types/signing.ts` | `internal/sign/session.go`、`internal/httpapi/signapi.go` |
| `types/templates.ts` | `internal/service/onboarding.go`（TemplateCheck）、`internal/service/templates.go`、`internal/doctopdf/convert.go`、`internal/httpapi/templateapi.go` |
| `types/requests.ts` | `internal/service/parties.go`、`assets.go`、`contracts.go`、`contract_pricing.go`、`price_preview.go`、`fields.go`、`seals.go`、`renewal.go`、`internal/httpapi/templateapi.go`、`appapi.go`（filter） |

## 端点覆盖清单

`internal/httpapi/server.go` 的 `routes()` 注册了 `/app/api/v1` 的全部
路由（`PUT` 与 `POST /settings/mcp` 共用同一个 handler）。客户端按域封装
界面需要的端点（自描述根路径 `GET /app/api/v1` 除外）：

| 域 | 端点函数 | HTTP 路由 |
| --- | --- | --- |
| bootstrap | `getBootstrap` | GET `/bootstrap` |
| onboarding | `getOnboarding`、`getOnboardingCheck`、`updateOnboardingState` | GET `/onboarding`、`/onboarding/check`；POST `/onboarding/state` |
| 事件流 | `eventsUrl` | GET `/events`（SSE） |
| 字段 | `listFields`、`listFieldsForEntity`、`createField`、`updateField`、`archiveField` | GET/POST `/fields`；PUT `/fields/{id}`；POST `/fields/{id}/archive` |
| 相对方 | `listParties`、`getParty`、`createParty`、`updateParty`、`deleteParty` | GET/POST `/parties`；GET/PUT/DELETE `/parties/{id}` |
| 房产 | `listAssets`、`getAsset`、`createAsset`、`updateAsset`、`deleteAsset` | GET/POST `/assets`；GET/PUT/DELETE `/assets/{id}` |
| 资产收益 | `listAssetRevenue` | GET `/asset-revenue` |
| 合同 | `listContracts`、`getContract`、`createContract`、`updateContract`、`deleteContract`、`getContractYears`、`getRenewalDraft`、`previewContractPrice` | GET/POST `/contracts`；GET/PUT/DELETE `/contracts/{id}`；GET `/contracts/years`；GET `/contracts/{id}/renewal-draft`；POST `/contracts/price-preview` |
| 收款 | `listPayments`、`createPayment`、`getPayment`、`voidPayment`、`getContractSettlement` | GET/POST `/payments`；GET `/payments/{id}`；POST `/payments/{id}/void`；GET `/contracts/{id}/settlement` |
| 计费规则与账单 | `getBillingRules`、`updateBillingRules`、`getContractBilling`、`updateContractBilling`、`listContractBills`、`generateContractBills`、`getBill`、`voidBill` | GET/PUT `/settings/billing-rules`；GET/PUT `/contracts/{id}/billing`；GET/POST `/contracts/{id}/bills`；GET `/bills/{id}`；POST `/bills/{id}/void` |
| 履约看板 | `getPerformanceDashboard` | GET `/dashboard/contracts` |
| 变更记录 | `listChangelog` | GET `/changelog` |
| 公章 | `listSeals`、`getSeal`、`importSeal`、`updateSeal`、`replaceSealImage`、`deleteSeal`、`getSealContracts`、`attachSeal`、`detachSeal`、`sealImageUrl` | GET/POST `/seals`；GET/PUT/DELETE `/seals/{id}`；GET `/seals/{id}/image`、`/contracts`；POST `/seals/{id}/replace`、`/attach`、`/detach` |
| Excel | `excelTemplateUrl`、`excelLedgerUrl`、`downloadExcelTemplate`、`downloadExcelLedger`、`previewExcelImport`、`commitExcelImport` | GET `/excel/template`、`/excel/ledger`；POST `/excel/preview`、`/excel/commit` |
| 模板 | `listTemplates`、`getTemplate`、`importTemplate`、`deleteTemplate`、`saveTemplateMapping`、`getTemplateUsage`、`checkTemplate`、`fetchTemplatePdf`、`downloadTemplateSource`、`previewTemplate`、`preflightGeneration`、`generateContract`、`batchPreviewGeneration`、`batchGenerateContracts` | GET/POST `/templates`、`/templates/import`；GET/DELETE `/templates/{id}`；PUT `/templates/{id}/mapping`；GET `/templates/{id}/usage`、`/check`、`/pdf`、`/source`；POST `/templates/{id}/preview`、`/preflight`、`/generate`、`/batch/preview`、`/batch/generate` |
| 后台任务 | `startTemplateImportJob`、`startContractPreviewJob`、`startContractGenerateJob`、`startBatchPreviewJob`、`startBatchGenerateJob`、`startExcelPreviewJob`、`startExcelCommitJob`、`getJob` | POST `/jobs/templates/import`、`/jobs/contracts/{id}/preview`、`/jobs/contracts/{id}/generate`、`/jobs/templates/{id}/batch-preview`、`/jobs/templates/{id}/batch-generate`、`/jobs/excel/preview`、`/jobs/excel/commit`；GET `/jobs/{id}` |
| 生成记录 | `listDocuments`、`documentFileUrl`、`downloadDocumentFile`、`fetchDocumentFile` | GET `/documents`、`/documents/{id}/file` |
| 转换程序 | `listConverters`、`getConverterSettings`、`updateConverterSettings` | GET `/converters`、`/settings/converter`；POST `/settings/converter` |
| 扫码签名 | `createSignatureSession`、`getSignatureSession`、`cancelSignatureSession`、`signatureSessionQrUrl`、`exportSignature` | POST/GET/DELETE `/signature-sessions`、`/signature-sessions/{id}`；GET `/signature-sessions/{id}/qr.png`；POST `/signatures/{id}/export` |
| MCP | `getMCPStatus`、`updateMCPSettings` | GET `/mcp/status`；PUT/POST `/settings/mcp`（客户端用 POST） |
| PDF 字体 | `getPdfFontStatus` | GET `/settings/font` |
| 备份/一致性 | `backupExportUrl`、`downloadBackup`、`getBackupStatus`、`restoreBackup`、`getIntegrityReport` | GET `/backup/export`、`/backup/status`；POST `/backup/restore`；GET `/integrity` |

未封装的两类路由：

- `GET /app/api/v1`：接口自描述文档，界面不需要；
- `/api/v1/...`（无 app 前缀）与 `/sign/{token}`：分别面向 MCP/agent 与
  手机签名页，不属于 Vue 前端。

`POST /contracts/price-preview` 只用于表单展示（逐资产月数、尾段天数、
公式与合计），不落库；保存时服务端会重新计价。自动计价合同
（`pricing_mode = "assets"`）的金额以服务端快照为准，前端金额只读，
Excel 导入修改金额会被拒绝。
