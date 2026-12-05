// 收款域共用的收据操作接线：新建/退款表单请求、收据打印请求、作废确认，
// 以及收款/合同数据变更后的防抖刷新。收款 Tab 与合同收款区块只保留各自
// 的表格与区块渲染，收据动作全部走这里，避免两处实现再次漂移。
import { onBeforeUnmount, onMounted, ref } from "vue";
import { voidPayment } from "../../api/endpoints";
import type { PaymentView } from "../../api/types";
import {
  errorMessage,
  refreshAfterWrite,
  subscribeDataChanged,
  toast,
} from "../../bridge/app";
import { amountText } from "./format";

export interface FormRequest {
  key: number;
  contractId: string;
  refundOf: PaymentView | null;
}

export interface PrintRequest {
  key: number;
  payment: PaymentView;
  relatedReceiptNo: string;
}

export interface ReceiptActionsOptions {
  /** 组件当前的收据列表，用于回填原收据号；每次动作时重新读取。 */
  payments: () => readonly PaymentView[];
  /** 数据变更（本域或外部 agent 写入）后的重取；本函数统一 150ms 防抖。 */
  reload: () => void;
  /** 「记一笔收款」预填的合同；合同收款区块传当前合同，收款 Tab 不传。 */
  contractId?: () => string;
}

export function useReceiptActions(options: ReceiptActionsOptions) {
  const formRequest = ref<FormRequest | null>(null);
  const printRequest = ref<PrintRequest | null>(null);
  const voiding = ref("");

  let unsubscribe: (() => void) | null = null;
  let reloadTimer: ReturnType<typeof setTimeout> | undefined;

  function relatedReceiptNo(payment: PaymentView): string {
    if (!payment.related_payment_id) {
      return "";
    }
    return (
      options
        .payments()
        .find((item) => item.id === payment.related_payment_id)?.receipt_no ??
      ""
    );
  }

  function scheduleReload(delay: number): void {
    if (reloadTimer !== undefined) {
      clearTimeout(reloadTimer);
    }
    reloadTimer = setTimeout(() => {
      reloadTimer = undefined;
      options.reload();
    }, delay);
  }

  function openCreate(): void {
    formRequest.value = {
      key: Date.now(),
      contractId: options.contractId?.() ?? "",
      refundOf: null,
    };
  }

  function openRefund(payment: PaymentView): void {
    formRequest.value = {
      key: Date.now(),
      contractId: payment.contract_id,
      refundOf: payment,
    };
  }

  function closeForm(): void {
    formRequest.value = null;
  }

  function onSaved(payment: PaymentView): void {
    printRequest.value = {
      key: Date.now(),
      payment,
      relatedReceiptNo: relatedReceiptNo(payment),
    };
    scheduleReload(0);
  }

  function openPrint(payment: PaymentView): void {
    printRequest.value = {
      key: Date.now(),
      payment,
      relatedReceiptNo: relatedReceiptNo(payment),
    };
  }

  function closePrint(): void {
    printRequest.value = null;
  }

  async function voidReceipt(payment: PaymentView): Promise<void> {
    const confirmed = window.confirm(
      `确定作废收据 ${payment.receipt_no}（¥${amountText(payment.amount)}）吗？作废后号码保留、不可复用，收据显示「作废」。`,
    );
    if (!confirmed || voiding.value) {
      return;
    }
    voiding.value = payment.id;
    try {
      const result = await voidPayment(payment.id, "");
      toast(`收据 ${result.item.receipt_no} 已作废`);
      await refreshAfterWrite();
      scheduleReload(0);
    } catch (error) {
      toast(errorMessage(error), true);
    } finally {
      voiding.value = "";
    }
  }

  onMounted(() => {
    unsubscribe = subscribeDataChanged((detail) => {
      const entities = detail.entities;
      if (
        entities.length === 0 ||
        entities.includes("payment") ||
        entities.includes("contract")
      ) {
        scheduleReload(150);
      }
    });
  });

  onBeforeUnmount(() => {
    unsubscribe?.();
    unsubscribe = null;
    if (reloadTimer !== undefined) {
      clearTimeout(reloadTimer);
      reloadTimer = undefined;
    }
  });

  return {
    formRequest,
    printRequest,
    voiding,
    openCreate,
    openRefund,
    closeForm,
    onSaved,
    openPrint,
    closePrint,
    voidReceipt,
  };
}
