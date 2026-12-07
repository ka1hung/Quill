import { describe, expect, it } from "vitest";
import { EditorState } from "@codemirror/state";
import { CompletionContext } from "@codemirror/autocomplete";
import { MSSQL, SQLite, schemaCompletionSource } from "@codemirror/lang-sql";
import { buildNamespace, cachedCatalog } from "./catalog";
import type { CatalogObject } from "../../bindings/quill/internal/driver/models";

const objs: CatalogObject[] = [
  { schema: "dbo", name: "Orders", kind: "table" as CatalogObject["kind"], columns: [{ name: "Id", type: "int" }, { name: "客戶", type: "nvarchar(50)" }] },
  { schema: "dbo", name: "p_add", kind: "procedure" as CatalogObject["kind"] },
];

async function complete(doc: string, dialect = MSSQL, list = objs) {
  const state = EditorState.create({ doc, extensions: dialect.language });
  const src = schemaCompletionSource({ dialect, schema: buildNamespace(list, (k) => k), defaultSchema: list[0]?.schema || undefined });
  const res = await src(new CompletionContext(state, doc.length, true));
  return res?.options.map((o) => o.label) ?? [];
}

describe("IntelliSense namespace", () => {
  it("completes tables and columns, including aliases", async () => {
    expect(await complete("SELECT * FROM ")).toEqual(expect.arrayContaining(["Orders", "p_add", "dbo"]));
    expect(await complete("SELECT * FROM dbo.")).toEqual(expect.arrayContaining(["Orders"]));
    expect(await complete("SELECT Orders.")).toEqual(["Id", "客戶"]);
  });

  it("resolves an alias declared after the cursor position", async () => {
    const doc = "SELECT o.";
    const full = doc + " FROM dbo.Orders o";
    const state = EditorState.create({ doc: full, extensions: MSSQL.language });
    const src = schemaCompletionSource({ dialect: MSSQL, schema: buildNamespace(objs, (k) => k), defaultSchema: "dbo" });
    const res = await src(new CompletionContext(state, doc.length, true));
    expect(res?.options.map((o) => o.label)).toEqual(["Id", "客戶"]);
  });

  it("puts SQLite objects at the top level", async () => {
    const list: CatalogObject[] = [{ schema: "", name: "t", kind: "table" as CatalogObject["kind"], columns: [{ name: "a", type: "INTEGER" }] }];
    expect(await complete("SELECT t.", SQLite, list)).toEqual(["a"]);
  });

  it("caches per key and refreshes on demand", async () => {
    let n = 0;
    const load = () => Promise.resolve([{ ...objs[0], name: `T${++n}` }]);
    expect((await cachedCatalog("k", load))[0].name).toBe("T1");
    expect((await cachedCatalog("k", load))[0].name).toBe("T1");
    expect((await cachedCatalog("k", load, true))[0].name).toBe("T2");
  });
});
