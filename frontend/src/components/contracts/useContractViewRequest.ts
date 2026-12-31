// 只读详情请求编排（issue #261）：与编辑表单请求分离，detailSeq 丢弃过期响应，
// 保证快速连点合同编号时详情只展示最后一次点击的结果。
import { ref } from "vue";
import { getContract } from "../../api/endpoints";
import type { Contract, ContractDetail } from "../../api/types";
import { errorMessage, toast } from "../../bridge/app";

export interface DetailRequest {
  key: number;
  contract: Contract;
  detail: ContractDetail | null;
}

export function useContractViewRequest(
  isFormOpen: () => boolean,
  openEdit: (contract: Contract) => Promise<void>,
) {
  const viewRequest = ref<DetailRequest | null>(null);
  let detailSeq = 0;

  async function openView(contract: Contract): Promise<void> {
    if (isFormOpen()) {
      return;
    }
    const key = ++detailSeq;
    try {
      const detail = await getContract(contract.id);
      if (key !== detailSeq || isFormOpen()) {
        return;
      }
      viewRequest.value = { key, contract: detail.contract ?? contract, detail };
    } catch (error) {
      toast(errorMessage(error), true);
    }
  }

  function closeView(): void {
    viewRequest.value = null;
  }

  function onEditFromDetail(contract: Contract): void {
    closeView();
    void openEdit(contract);
  }

  return { viewRequest, openView, closeView, onEditFromDetail };
}
