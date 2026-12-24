// 场景 C：真实业务场景验收（E2E-2a）。
//
// 业务主线：一份房屋租赁合同从 Word 模板 → 界面标定字段/签名/公章 →
// 建合同（出租方/承租方/房产三方选择 + 租期与租金押金）→ 手机扫码手写签名 →
// 导入公章并关联 → 预览 → 生成 → 下载。每一步记录「业务动作 / 预期结果 /
// 实际结果 / 判定 + 截图」，测试结束（含失败与跳过）生成自包含中文报告
// `业务验收报告.html` 与最终合同 PDF。
//
// 本场景在 Linux / Windows / macOS 三端 CI 都真实运行（e2e job 安装
// LibreOffice，Windows 亦可使用已安装的 Microsoft Word）。本机没有可用
// 转换器且未设 E2E_REQUIRE_DOCX=1 时以中文原因跳过；CI 三端均设
// E2E_REQUIRE_DOCX=1，转换器缺失必须失败而不是跳过。
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { expect, test } from "./support/business-fixture";
import { repoRoot } from "./support/app";
import { captureFirstOpen } from "./support/business-first-open";
import {
  activateContract,
  recordPaymentAndPrintReceipt,
  runAssetLeaseViewStep,
  runPerformanceDashboardStep,
} from "./support/business-lease-ops";
import type { PlacementBox } from "./support/business-pdf";
import {
  converterNameLabel,
  describeConverters,
  describeDefaultApp,
  readConverterSelection,
  saveConverterMode,
} from "./support/business-converters";
import {
  AcceptanceReport,
  assertEmbeddedPhoneVideos,
} from "./support/business-report";
import {
  ASSET_NAME,
  CONTRACT_TITLE,
  PARTY_A_NAME,
  PARTY_B_NAME,
  PLACEMENTS,
  TEMPLATE_NAME,
} from "./support/business-scenario";
import {
  calibrateTemplate,
  createAsset,
  createBothParties,
  createContract,
  createFields,
  fetchTemplatePlacements,
  generateContract,
  importAndAttachSeal,
  importTemplate,
  previewContract,
  saveCalibration,
  signByPhone,
  verifyFinalPdf,
} from "./support/business-ui";
import { runPosterEnrollStep } from "./support/business-enroll-poster";
import { browserLabel, platformLabel } from "./support/platform-label";
import { installClickVisuals, isTutorialMode } from "./support/tutorial-visuals";
import { trackConsoleErrors } from "./support/ui";

const REQUIRE_DOCX = process.env.E2E_REQUIRE_DOCX === "1";
const TUTORIAL = isTutorialMode();
const OUTPUT_DIR = join(repoRoot(), "e2e", "test-results", "business-acceptance");
const PDF_NAME = "房屋租赁合同-已签字盖章.pdf";

// 教程录制模式（E2E_TUTORIAL=1）为每步加 1 秒标题卡与约 1.2 秒停顿，
// 整体时长明显变长，单独放宽用例超时；业务断言不变。
test.describe.configure({ timeout: TUTORIAL ? 900_000 : 600_000 });

test.describe("场景 C：真实业务场景验收（Word 合同 → 签字盖章 → 最终 PDF）", () => {
  test("Word 模板导入 → 标定字段/签名/公章 → 建合同（三方）→ 扫码签名 → 公章 → 预览 → 生成 → 下载", async ({
    app,
    page,
    context,
  }, testInfo) => {
    if (TUTORIAL) {
      // 教程录像的点击圆点 + 波纹：注入 context 后对手机签名页同样生效。
      await installClickVisuals(page.context());
    }
    const consoleErrors = trackConsoleErrors(page);
    const report = new AcceptanceReport(
      {
        title: "业务验收报告 · 房屋租赁合同",
        scenario:
          "真实业务场景：幸福村股份经济合作社把幸福村 3 组 12 号 101 出租给王建国，" +
          "从 Word 租赁合同模板开始，在腾手里完成字段标定、双方与资产档案、合同录入" +
          "（三方选择 + 租期租金）、手机手写签名、公章落位，最终生成并下载可打开的合同 PDF。",
        environment:
          `${platformLabel()} · ${browserLabel(testInfo.project.name)} · ` +
          "发布形态 tengshou-cli serve",
        startedAt: new Date(),
        appVersion: "读取中…",
      },
      // 手机侧录像先写到报告目录再读入内嵌，临时文件随即删除。
      OUTPUT_DIR,
    );
    let pdfPath = "";
    const pdfDetails: string[] = [];

    // try 包住整个场景（含转换器预检与 test.skip）：无论成功、失败还是跳过，
    // finally 都会写出报告并 attach，失败原因出现在「实际结果」里。
    try {
      const health = await page.request.get(`${app.baseURL}/api/v1/health`);
      const appVersion =
        ((await health.json()) as { version?: string }).version ?? "未知";
      report.setAppVersion(appVersion);

      await report.runStep(
        page,
        testInfo,
        {
          action: "确认 Word → PDF 转换器可用",
          expected:
            "本机已安装可用的转换器；导入时能明确看到将使用哪个（系统默认 / 手动 / 唯一可用），" +
            "单一可用时不会被强制选择。",
          allowEmptyFrames: true,
        },
        async (frames) => {
          let converterData = await readConverterSelection(page, app.baseURL);
          const items = converterData.items ?? [];
          const usable = items.find((item) => item.available);
          if (!usable) {
            const reason =
              "本机未安装可用的 Word→PDF 转换器（Microsoft Word、WPS 或 LibreOffice），" +
              "无法把 Word 合同模板转成 PDF；真实业务场景验收需要转换器。" +
              "请安装 LibreOffice（macOS / Windows / Linux 均可）或 Windows 上的 " +
              "Microsoft Word / WPS 后重试。";
            if (REQUIRE_DOCX) {
              throw new Error(
                `${reason}（E2E_REQUIRE_DOCX=1：CI 必须真实运行本场景）`,
              );
            }
            test.skip(true, reason);
          }
          if (REQUIRE_DOCX && converterData.selection_required) {
            // CI 只装 LibreOffice，必须是「唯一可用」而不是强制选择。
            throw new Error(
              "CI 环境只应有一个可用转换器（唯一可用），不应要求先选择",
            );
          }
          if (converterData.selection_required) {
            // 多个可用且无法跟随系统默认时按用户路径选一次（会持久化）。
            converterData = await saveConverterMode(
              page,
              app.baseURL,
              usable?.name ?? "libreoffice",
            );
            if (converterData.selection_required) {
              throw new Error("选择了可用转换器后 selection_required 仍为 true");
            }
          }
          const effective = converterData.effective ?? "";
          if (!effective) {
            throw new Error("转换器 API 没有返回当前生效的转换器");
          }
          const effectiveLabel = converterData.effective_label ?? "";
          const configured = converterData.configured ?? "auto";
          const defaultText = describeDefaultApp(converterData.default_app);
          frames.card({
            title: "环境检查（这一步不是用户操作，是后续步骤的前提）",
            tone: "info",
            lines: [
              `转换器 API 状态：${describeConverters(items)}`,
              `系统默认 .docx 程序：${defaultText}；configured=${configured}；` +
                `effective=${effective}${effectiveLabel ? `（${effectiveLabel}）` : ""}`,
              "用途：导入 Word 合同时按这个选择把文档转成 PDF，界面再在 PDF 上标定字段、签名与公章。",
            ],
          });
          return (
            `转换器 API 状态：${describeConverters(items)}。` +
            `系统默认 .docx 程序：${defaultText}；当前生效：` +
            `${effectiveLabel || effective}（configured=${configured}）。` +
            "实际使用的转换器在模板导入后以模板详情的 converter 字段为准。"
          );
        },
      );

      const docxPath = join(
        repoRoot(),
        "e2e",
        "fixtures",
        "contracts",
        "房屋租赁合同.docx",
      );
      const sealPath = join(
        repoRoot(),
        "e2e",
        "fixtures",
        "contracts",
        "出租方公章.png",
      );
      let templateId = "";
      let templatePageCount = 0;
      let calibratedTemplateId = "";
      let contractId = "";
      let contractNo = "";
      let partyAId = "";
      let assetId = "";

      await report.runStep(
        page,
        testInfo,
        {
          action: "打开发布形态界面",
          expected: "腾手界面正常打开：日常打开即工作台（全新数据目录先进入新手引导），顶部标签栏与实时状态可见。",
        },
        async (frames) => {
          const response = await page.goto(`${app.baseURL}/app/`, {
            waitUntil: "domcontentloaded",
          });
          expect(response?.status()).toBe(200);
          await expect(page.locator("#tabs")).toBeVisible();
          await expect(page.locator(".live-status")).toBeVisible();
          await captureFirstOpen(page, frames);
          return `界面已打开（${app.baseURL}/app/），顶栏标签与实时状态正常；转换器预检见上一步。`;
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "导入 Word 合同模板",
          expected:
            "选择仓库内的 .docx 后，产品把它转换成 PDF 并自动打开标定编辑器。",
        },
        async (frames) => {
          const imported = await importTemplate(
            page,
            docxPath,
            TEMPLATE_NAME,
            frames,
          );
          templateId = imported.templateId;
          templatePageCount = imported.pageCount;
          expect(imported.converter).not.toBe("");
          return (
            `Word 文档已转为 PDF 并打开标定编辑器，共 ${templatePageCount} 页；` +
            `模板「${TEMPLATE_NAME}」v1 已入库；实际使用的转换器：` +
            `${converterNameLabel(imported.converter)}` +
            `（模板详情 converter=${imported.converter}）。`
          );
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "建立租赁合同字段与业务分组",
          expected:
            "在「字段」页建立 12 个租赁合同字段，并按「租期 / 租金与押金 / 费用与违约 / 其他约定」分组，保存后立即可用。",
        },
        async (frames) => await createFields(page, frames),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "建立出租方、承租方档案",
          expected:
            "出租方（单位）与承租方（个人）的名称、证件号、地址、电话分别保存为两份档案。",
        },
        async (frames) => {
          partyAId = await createBothParties(page, frames);
          return (
            `出租方档案「${PARTY_A_NAME}（单位）」与承租方档案「${PARTY_B_NAME}（个人）」已保存；` +
            "证件号、地址与电话写入各自档案。"
          );
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "打印自助录入海报，租户手机扫码建档",
          expected:
            "档案页生成长期有效的自助录入海报；租户用手机扫码填写企业资料、上传证件照、签名章与公章后提交，" +
            "档案自动出现在桌面列表，图片标记来源为手机自助录入。",
        },
        async (frames) =>
          await runPosterEnrollStep(page, context, frames, app.baseURL, sealPath),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "建立资产档案",
          expected:
            "出租房产的地址、房号与面积保存为资产档案，新建合同时可直接选择。",
        },
        async (frames) => {
          assetId = await createAsset(page, frames);
          expect(assetId).not.toBe("");
          return (
            `资产档案「${ASSET_NAME}」已保存（房号 101、建筑面积 80 平方米）；` +
            "新建合同时可从资产档案选择这套房。"
          );
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "在 PDF 页面上逐框标定字段、签名与公章位置",
          expected:
            "按定稿模板的 24 个锚点，把 22 个字段、乙方签名与甲方公章位置逐个拖到对应框内。",
        },
        async (frames) =>
          await calibrateTemplate(page, templateId, PLACEMENTS, frames),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "保存标定为新模板版本",
          expected: "点击「保存为新版本」后生成 v2，位置列表保留全部 24 个位置。",
        },
        async (frames) => {
          const saved = await saveCalibration(
            page,
            PLACEMENTS.length,
            frames,
          );
          calibratedTemplateId = saved.templateId;
          return `标定已保存为新版本：${saved.label}；旧版本 v1 保留。`;
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "新建合同：选择出租方、承租方与房产，填写租期与租金",
          expected:
            "合同保存为草稿，编号自动分配；出租方=幸福村股份经济合作社，承租方=王建国，房产=幸福村 3 组 12 号 101；" +
            "租期 2026-12-01 → 2027-11-30，月租金/押金/违约金各 1,500.00 元，月租金与押金大写自动生成；" +
            "合同金额按资产租金自动计算为 18,000.00 元（12 个月 × 1,500.00）。",
        },
        async (frames) => {
          const created = await createContract(page, partyAId, assetId, frames);
          contractId = created.contractId;
          contractNo = created.contractNo;
          // 教程分镜：台账默认关键列与「列设置」入口（te-iuns4）。
          await page.locator("#contractTable thead #ledgerColumnsBtn").click();
          const columnsDialog = page
            .getByRole("dialog")
            .filter({ has: page.getByRole("heading", { name: "台账列设置" }) });
          await expect(columnsDialog).toBeVisible();
          await frames.capture(
            "⑤ 台账默认显示 10 个关键列，表头最右侧「列设置」可增减列",
            { region: columnsDialog },
          );
          await columnsDialog.getByRole("button", { name: "完成" }).click();
          await expect(columnsDialog).toBeHidden();
          return (
            `合同 ${contractNo}「${CONTRACT_TITLE}」已保存为草稿；` +
            `出租方=${created.detail.party_a?.name}，承租方=${created.detail.party_b?.name}，` +
            `房产=${created.detail.asset?.name}；租期 2026-12-01 → 2027-11-30，` +
            "月租金 1,500.00 元、押金 1,500.00 元、违约金 1,500.00 元；" +
            "合同金额 18,000.00 元（12 个月 × 1,500.00 自动计算）。台账默认显示 10 个关键列，列设置弹层可增减列。"
          );
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "把合同推进为「生效」（签订）",
          expected:
            "在台账点开刚保存的草稿合同，把状态从「草稿」改为「生效」并保存；" +
            "合同进入生效态后双方、房产、租期、金额、押金等内容全部锁定，房产转为在租。",
        },
        async (frames) =>
          await activateContract(page, contractId, contractNo, frames),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "扫码手写签名：手机页提交，桌面端收到",
          expected:
            "生成一次性二维码后，手机页点「手写签名」进入全屏手写多笔，确认后回填缩略图并提交；手机页显示「签名已提交」，桌面弹窗显示「签名已保存」。",
        },
        async (frames) => {
          const signed = await signByPhone(
            page,
            app.baseURL,
            contractId,
            frames,
          );
          return signed.actual;
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "导入白底公章图片并关联到合同",
          expected:
            "白底红章被产品自动去底并裁剪，卡片出现在「公章」页，且已关联到本合同。",
        },
        async (frames) =>
          await importAndAttachSeal(
            page,
            sealPath,
            partyAId,
            contractId,
            frames,
          ),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "用目标合同预览版式",
          expected: "生成面板默认选中已标定的模板版本，预览 PDF 能正常打开显示。",
        },
        async (frames) => await previewContract(page, contractId, frames),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "生成最终合同 PDF 并下载",
          expected:
            "生成成功后，生成历史出现「成功」，下载得到以 %PDF- 开头的合同文件。",
        },
        async (frames) => {
          pdfPath = testInfo.outputPath(PDF_NAME);
          const generated = await generateContract(page, pdfPath, frames);
          frames.card({
            title: "下载文件信息",
            tone: "pass",
            lines: [
              `文件名：${PDF_NAME}`,
              `大小：${generated.file.sizeKB} KB`,
              `文件头：${generated.file.header}（可被任何 PDF 阅读器打开）`,
            ],
          });
          return generated.actual;
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "核对最终合同 PDF",
          expected:
            "页数与模板一致；文本包含双方名称与证件号、房产地址/房号/面积、租期、月租金/押金及大写；签名与公章两张图片确实套印。",
          requirePdfPages: true,
        },
        async (frames) => {
          const bytes = await readFile(pdfPath);
          let placements: PlacementBox[] = [];
          try {
            placements = calibratedTemplateId
              ? await fetchTemplatePlacements(page, calibratedTemplateId)
              : [];
          } catch (error) {
            frames.card({
              title: "PDF 标定框读取提示",
              tone: "info",
              lines: [
                "读取模板标定位置失败，第 3 页签名/公章框可能缺失：" +
                  (error instanceof Error ? error.message : String(error)),
              ],
            });
          }
          const verified = await verifyFinalPdf(
            page,
            bytes,
            templatePageCount,
            contractNo,
            { placements, frames },
          );
          pdfDetails.push(...verified.details);
          return verified.actual;
        },
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "记录一笔租金收款并打印三联收据",
          expected:
            "在「收款」页给已生效合同记一笔 8,000.00 元租金收款，服务端分配首张收据号 SJ-01-000001；" +
            "收据为一张 A4 三联（存根联/收据联/记账联），金额小写与中文大写一致，注明非财政票据、非发票；" +
            "合同收款区块显示 已收（租金）¥8,000.00，并按自然月期初的「到期应收」展示欠款或预收与收款状态。",
        },
        async (frames) =>
          await recordPaymentAndPrintReceipt(page, contractId, contractNo, frames),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "打开履约看板核对三维状态",
          expected:
            "「履约看板」以三维短徽标（租期/收款/待办）展示合同，汇总卡给出合同应收/到期应收/已收/欠款/预收金额；" +
            "「已到期仍欠款」快捷预设只筛出到期未收款的合同；阈值调整后租期徽标与剩余天数颜色即时变化；" +
            "行点击打开对应合同。",
        },
        async (frames) =>
          await runPerformanceDashboardStep(page, contractId, contractNo, frames),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "查看资产在租视图",
          expected:
            "资产台账显示 当前租户=王建国、当前合同号、合同到期 2027-11-30、剩余天数、空置天数=—、租赁状态=在租；" +
            "「在租」筛选与在租月租金合计（1,500.00 元）可用。",
        },
        async (frames) => await runAssetLeaseViewStep(page, contractNo, frames),
      );

      await report.runStep(
        page,
        testInfo,
        {
          action: "检查浏览器控制台",
          expected:
            "从打开界面到完成收款、看板与资产视图，全程没有 console error 或未捕获异常。",
          allowEmptyFrames: true,
        },
        async (frames) => {
          expect(
            consoleErrors,
            `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
          ).toEqual([]);
          frames.card({
            title: "浏览器控制台检查通过",
            tone: "pass",
            lines: [
              "全程无 console error",
              "无未捕获异常（pageerror）",
            ],
          });
          return "全程未发现浏览器 console error 或未捕获异常。";
        },
      );
    } finally {
      const artifact = pdfPath
        ? { path: pdfPath, name: PDF_NAME, details: pdfDetails }
        : undefined;
      const written = await report.write(OUTPUT_DIR, artifact);
      // 常驻断言（软断言）：真实生成的报告/教程必须各内嵌两段手机侧录像，
      // 采集链路回归时测试变红，而不是在报告里静默降级为「手机侧录像缺失」。
      await assertEmbeddedPhoneVideos(written.reportPath, "业务验收报告");
      if (written.tutorialPath) {
        await assertEmbeddedPhoneVideos(written.tutorialPath, "使用教程");
      }
      await testInfo.attach("业务验收报告.html", {
        path: written.reportPath,
        contentType: "text/html",
      });
      if (written.tutorialPath) {
        await testInfo.attach("腾手使用教程.html", {
          path: written.tutorialPath,
          contentType: "text/html",
        });
      }
      if (pdfPath) {
        await testInfo.attach("最终合同.pdf", {
          path: pdfPath,
          contentType: "application/pdf",
        });
      }
    }
  });
});
