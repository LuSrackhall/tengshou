import type { SettlementPreview } from "../../api/types";
import { amountText } from "../payments/format";

/** 终止成功后的结算结论一句话：应收 / 已收（租金净额）/ 应补缴|应退|已结清 / 押金已收（参考）+ 押金退还说明。 */
export function settlementConclusionText(preview: SettlementPreview): string {
  const outcome =
    preview.outstanding > 0
      ? `应补缴 ¥${amountText(preview.outstanding)}`
      : preview.refund_due > 0
        ? `应退 ¥${amountText(preview.refund_due)}`
        : "已结清";
  return (
    `应收 ¥${amountText(preview.receivable)}，` +
    `已收（租金净额）¥${amountText(preview.received)}，${outcome}，` +
    `押金已收（参考）¥${amountText(preview.deposit_received)}；` +
    "押金单独统计、不并入应收，退还请到收款区块开退款收据"
  );
}
