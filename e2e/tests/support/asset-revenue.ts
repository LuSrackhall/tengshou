// 资产收益 E2E 共用：类型、API 造数、收益接口查询与页面打开辅助。
import { expect } from "@playwright/test";
import type { Locator, Page } from "@playwright/test";
import { DatabaseSync } from "node:sqlite";
import { join } from "node:path";
import type { AppHandle } from "./app";

const API_HEADERS = { "X-Tengshou-App": "1" };

export interface AssetRevenueRow {
  asset_id: string;
  asset_name: string;
  total_contracted_cents: number;
  total_contracted_text: string;
  active_contract_count: number;
  has_snapshot: boolean;
  no_snapshot_only: boolean;
  snapshot_count: number;
  legacy_snapshot_count?: number;
  latest_lease_start?: string;
  latest_lease_end?: string;
  latest_contract_no?: string;
  days_remaining?: number;
  lease_status?: string;
  expiry_state?: string;
  enabled: boolean;
  current_lease_end?: string;
  current_contract_no?: string;
}

export interface AssetRevenueSummary {
  total_contracted_cents: number;
  total_contracted_text: string;
  asset_count: number;
  has_snapshot_count: number;
  no_snapshot_count: number;
  ranking: AssetRevenueRow[];
}

export interface AssetRevenueResponse {
  items: AssetRevenueRow[];
  total: number;
  limit: number;
  offset: number;
  summary: AssetRevenueSummary;
}

export interface SeededAsset {
  id: string;
  name: string;
}

export interface SeededContract {
  id: string;
  contract_no: string;
}

export interface ContractDetail {
  contract: { id: string; status: string; amount: number; terminated_on?: string };
  payment_summary: Record<string, unknown>;
  payments: unknown[];
}

let stampSeq = 0;

export function newStamp(): string {
  stampSeq += 1;
  return `AR${Date.now().toString(36)}${stampSeq}`;
}

export async function api<T>(
  page: Page,
  app: AppHandle,
  method: "GET" | "POST" | "PUT",
  path: string,
  body?: unknown,
): Promise<T> {
  const response = await page.request.fetch(`${app.baseURL}/app/api/v1${path}`, {
    method,
    headers: API_HEADERS,
    data: body,
  });
  const text = await response.text();
  expect(response.ok(), `${method} ${path} 失败：${response.status()} ${text}`).toBeTruthy();
  return (text ? JSON.parse(text) : {}) as T;
}

export async function seedParty(page: Page, app: AppHandle, name: string): Promise<{ id: string }> {
  const payload = await api<{ item: { id: string } }>(page, app, "POST", "/parties", {
    kind: "person",
    name,
    id_number: `AR-${name}`,
  });
  return payload.item;
}

export async function seedAsset(
  page: Page,
  app: AppHandle,
  name: string,
  monthlyRent: number,
  options: { enabled?: boolean } = {},
): Promise<SeededAsset> {
  const body: Record<string, unknown> = {
    name,
    asset_type: "house",
    data: { address: `E2E 资产收益路 ${name}`, room_no: "101" },
    rent_scheme: "natural_month",
    monthly_rent: monthlyRent,
  };
  if (options.enabled !== undefined) {
    body.enabled = options.enabled;
  }
  const payload = await api<{ item: SeededAsset }>(page, app, "POST", "/assets", body);
  return payload.item;
}

export async function updateAssetMonthlyRent(
  page: Page,
  app: AppHandle,
  asset: SeededAsset,
  monthlyRent: number,
): Promise<void> {
  await api(page, app, "PUT", `/assets/${asset.id}`, {
    name: asset.name,
    asset_type: "house",
    data: { address: `E2E 资产收益路 ${asset.name}`, room_no: "101" },
    rent_scheme: "natural_month",
    monthly_rent: monthlyRent,
  });
}

export async function seedContract(
  page: Page,
  app: AppHandle,
  data: Record<string, unknown>,
): Promise<SeededContract> {
  const payload = await api<{ item: SeededContract }>(page, app, "POST", "/contracts", data);
  return payload.item;
}

export async function revenue(
  page: Page,
  app: AppHandle,
  query: Record<string, string | number | undefined> = {},
): Promise<AssetRevenueResponse> {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined) {
      params.set(key, String(value));
    }
  }
  const suffix = params.toString() === "" ? "" : `?${params.toString()}`;
  const response = await page.request.get(`${app.baseURL}/app/api/v1/asset-revenue${suffix}`);
  expect(response.ok()).toBeTruthy();
  return (await response.json()) as AssetRevenueResponse;
}

export function rowOf(data: AssetRevenueResponse, assetId: string): AssetRevenueRow {
  const found = data.items.find((row) => row.asset_id === assetId);
  if (!found) {
    throw new Error(`资产收益响应缺少资产 ${assetId}`);
  }
  return found;
}

export async function openAssets(page: Page, app: AppHandle): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="assets"]').click();
  await expect(page.locator("#view-assets")).toHaveClass(/active/);
  await expect(page.locator("#assetRevenuePanel")).toBeVisible();
}

export function revenueRow(page: Page, assetId: string): Locator {
  return page.locator(`#assetRevenueTable tbody tr[data-id="${assetId}"]`);
}

export function withDb<T>(app: AppHandle, fn: (db: DatabaseSync) => T): T {
  if (!app.dataDir) {
    throw new Error("本用例需要本地临时数据目录（app.dataDir）");
  }
  const db = new DatabaseSync(join(app.dataDir, "tengshou.db"));
  try {
    db.exec("PRAGMA busy_timeout = 5000");
    return fn(db);
  } finally {
    db.close();
  }
}

export function localDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

export async function assetCellByHeader(page: Page, row: Locator, label: string): Promise<Locator> {
  const headers = page.locator("#assetTable thead th");
  const count = await headers.count();
  for (let index = 0; index < count; index += 1) {
    const text = (await headers.nth(index).textContent())?.trim();
    if (text === label) {
      return row.locator("td").nth(index);
    }
  }
  throw new Error(`资产台账缺少列「${label}」`);
}
