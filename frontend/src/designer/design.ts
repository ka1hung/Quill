import type { DesignJoin } from "../../bindings/quill/internal/service/models";
import type { ForeignKey } from "../../bindings/quill/internal/driver/models";

interface TableLike {
  alias: string;
  schema?: string;
  name: string;
  fks: ForeignKey[];
}

/** 同一資料表加入第二次時別名為 名稱1、名稱2…（同 SSMS）。 */
export function uniqueAlias(name: string, existing: string[]): string {
  const taken = new Set(existing.map((a) => a.toLowerCase()));
  if (!taken.has(name.toLowerCase())) return name;
  for (let i = 1; ; i++) {
    const a = `${name}${i}`;
    if (!taken.has(a.toLowerCase())) return a;
  }
}

const same = (a?: string, b?: string) =>
  (a ?? "").toLowerCase() === (b ?? "").toLowerCase();
const refers = (fk: ForeignKey, t: TableLike) =>
  same(fk.refTable.name, t.name) &&
  (!fk.refTable.schema || !t.schema || same(fk.refTable.schema, t.schema));

/** 加入資料表時依外鍵自動建立的關聯（新資料表參照舊的、舊資料表參照新的；多欄外鍵每欄一條）。 */
export function autoJoins(
  added: TableLike,
  existing: TableLike[],
): DesignJoin[] {
  const out: DesignJoin[] = [];
  const pairs = (from: TableLike, fk: ForeignKey, to: TableLike) =>
    (fk.columns ?? []).forEach((c, i) => {
      const rc = fk.refColumns?.[i];
      if (rc)
        out.push({
          left: from.alias,
          leftColumn: c,
          right: to.alias,
          rightColumn: rc,
          type: "inner",
        });
    });
  for (const e of existing) {
    for (const fk of added.fks) if (refers(fk, e)) pairs(added, fk, e);
    for (const fk of e.fks) if (refers(fk, added)) pairs(e, fk, added);
  }
  return out;
}
