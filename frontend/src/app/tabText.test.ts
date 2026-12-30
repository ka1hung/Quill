import { describe, expect, it } from "vitest";
import { tabCaption } from "./tabText";

describe("tabCaption", () => {
  it("shows only file and database on the tab, SSMS full text in the tooltip", () => {
    const c = tabCaption("SQLQuery1.sql", { driver: "mssql", server: "srv01", database: "Sales", user: "sa" }, true, "未連線");
    expect(c.short).toBe("SQLQuery1.sql - Sales*");
    expect(c.full).toBe("SQLQuery1.sql - srv01.Sales (sa)*");
  });

  it("uses the database file name for SQLite", () => {
    const c = tabCaption("SQLQuery2.sql", { driver: "sqlite", server: "C:\\data\\shop.db", database: "main" }, false, "未連線");
    expect(c.short).toBe("SQLQuery2.sql - shop.db");
    expect(c.full).toBe("SQLQuery2.sql - shop.db.main");
  });

  it("marks a disconnected window", () => {
    expect(tabCaption("SQLQuery3.sql", undefined, false, "未連線").short).toBe("SQLQuery3.sql - 未連線");
  });
});
