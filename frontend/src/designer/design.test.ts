import { describe, expect, it } from "vitest";
import { autoJoins, uniqueAlias } from "./design";

describe("查詢設計工具", () => {
  it("別名不重複", () => {
    expect(uniqueAlias("Orders", [])).toBe("Orders");
    expect(uniqueAlias("Orders", ["orders", "Orders1"])).toBe("Orders2");
  });

  it("依外鍵自動建立關聯（雙向、多欄）", () => {
    const customers = {
      alias: "Customers",
      schema: "dbo",
      name: "Customers",
      fks: [],
    };
    const orders = {
      alias: "Orders",
      schema: "dbo",
      name: "Orders",
      fks: [
        {
          name: "FK_O_C",
          columns: ["CustomerId", "Region"],
          refTable: { schema: "dbo", name: "customers" },
          refColumns: ["Id", "Region"],
        },
      ],
    };
    expect(autoJoins(orders, [customers])).toEqual([
      {
        left: "Orders",
        leftColumn: "CustomerId",
        right: "Customers",
        rightColumn: "Id",
        type: "inner",
      },
      {
        left: "Orders",
        leftColumn: "Region",
        right: "Customers",
        rightColumn: "Region",
        type: "inner",
      },
    ]);
    // 先加 Orders 再加 Customers：一樣建立
    expect(autoJoins(customers, [orders])).toHaveLength(2);
    expect(
      autoJoins(customers, [{ ...customers, alias: "Customers1" }]),
    ).toEqual([]);
  });
});
