// 房产资产档案契约。
//
// 来源（与 Go 侧逐字段核对）：
//   internal/model/model.go     Asset / AssetTypeHouse / LeaseStatus*
//   internal/service/assets.go  AssetInput
//
// v0.2 只做房产（asset_type=house）；在租/空置（lease_status）由后端按
// 合同派生，前端只读展示，不提供手工修改。v0.5 字段内核重划后只有名称是
// 内核列；地址、房号、面积、备注等全部是普通字段，值与用户自定义资产字段
// 一样存 data，键由字段定义（entity=asset）决定。

import type { ISODateTime } from "./common";

export type AssetType = "house";

/** 租赁状态：存在生效中且未终止的合同=在租，否则空置。 */
export type LeaseStatus = "rented" | "vacant";

export interface Asset {
  id: string;
  asset_type: AssetType;
  name: string;
  /** 资产字段值，键为字段定义的 key；地址、房号、面积、备注也在其中。 */
  data: Record<string, unknown>;
  enabled: boolean;
  lease_status: LeaseStatus;
  created_at: ISODateTime;
  updated_at: ISODateTime;
}
