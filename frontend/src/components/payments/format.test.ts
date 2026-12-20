import assert from "node:assert/strict";
import { test } from "node:test";
import { currentMonthRange } from "./format.ts";

test("currentMonthRange uses the UTC month of the given instant", () => {
  assert.deepEqual(currentMonthRange("2026-12-20T09:42:00Z"), {
    dateFrom: "2026-12-01",
    dateTo: "2026-12-31",
  });
  assert.deepEqual(currentMonthRange("2026-02-05T23:30:00+08:00"), {
    dateFrom: "2026-02-01",
    dateTo: "2026-02-28",
  });
  assert.deepEqual(currentMonthRange(new Date("2024-02-29T00:00:00Z")), {
    dateFrom: "2024-02-01",
    dateTo: "2024-02-29",
  });
  assert.deepEqual(currentMonthRange("2025-01-01T00:00:00Z"), {
    dateFrom: "2025-01-01",
    dateTo: "2025-01-31",
  });
  assert.deepEqual(currentMonthRange("2025-12-31T23:59:59Z"), {
    dateFrom: "2025-12-01",
    dateTo: "2025-12-31",
  });
});
