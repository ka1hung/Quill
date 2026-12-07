import { describe, expect, it } from "vitest";
import { collectLabels, describeColumn } from "./labels";
import type { Pack } from "../../bindings/quill/internal/service/models";

const pack = (
  name: string,
  driver: string,
  columns: Record<string, string>,
): Pack =>
  ({
    name,
    driver,
    queries: [{ id: "q", title: "q", sql: "SELECT 1", columns }],
  }) as unknown as Pack;

describe("collectLabels", () => {
  it("依連線種類彙整，欄名不分大小寫，先載入的為準", () => {
    const l = collectLabels([
      pack("A", "sqlite", { CardNo: "卡號", Day: "日期" }),
      pack("B", "sqlite", { cardno: "卡片號碼" }),
      pack("C", "mssql", { CardNo: "卡號（MSSQL）" }),
    ]);
    expect(l.sqlite).toEqual({ cardno: "卡號", day: "日期" });
    expect(l.mssql).toEqual({ cardno: "卡號（MSSQL）" });
  });
});

describe("describeColumn", () => {
  const l = collectLabels([pack("A", "sqlite", { CardNo: "卡號" })]);
  it("資料庫說明優先", () => {
    expect(describeColumn(l, "sqlite", "CardNo", "卡片編號")).toBe("卡片編號");
  });
  it("沒有說明時用查詢包", () => {
    expect(describeColumn(l, "sqlite", "CARDNO")).toBe("卡號");
    expect(describeColumn(l, "mssql", "CardNo")).toBe("");
    expect(describeColumn(l, undefined, "CardNo")).toBe("");
  });
});
