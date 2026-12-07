import { useCallback, useEffect, useState, type ReactNode } from "react";
import { ExplorerService } from "../../bindings/quill/internal/service";
import {
  ScriptKind,
  type ObjectRef,
  type TableInfo,
} from "../../bindings/quill/internal/driver/models";
import type { TreeNode } from "./tree";
import { useI18n } from "../i18n";
import { toUserError, type UserError } from "../app/errors";

const refLabel = (r: ObjectRef) => (r.schema ? r.schema + "." : "") + r.name;

/**
 * 表結構檢視（資料表右鍵 › 設計）：唯讀列出資料行、索引、外部索引鍵與觸發程序。
 * 版面照 SSMS 資料表設計工具（資料行名稱／資料類型／允許 Null）；要修改結構請編寫指令碼。
 */
export function StructureView({
  node,
  active,
  onScript,
  onError,
}: {
  node: TreeNode;
  active: boolean;
  onScript: (text: string) => void;
  onError: (e: UserError) => void;
}) {
  const { t } = useI18n();
  const [info, setInfo] = useState<TableInfo | null>();
  const [loading, setLoading] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    ExplorerService.Describe(node.serverId, node.ref)
      .then((ti) => setInfo(ti))
      .catch((e) => onError(toUserError(e)))
      .finally(() => setLoading(false));
  }, [node, onError]);

  useEffect(() => {
    load();
  }, [load]);

  const script = () =>
    void ExplorerService.Script(
      node.serverId,
      node.ref,
      ScriptKind.ScriptCreate,
    )
      .then(onScript)
      .catch((e) => onError(toUserError(e)));

  const pk = new Set(info?.primaryKey ?? []);
  const fkCols = new Set(
    (info?.foreignKeys ?? []).flatMap((f) => f.columns ?? []),
  );
  const th =
    "border-b border-border px-2 py-1 text-left font-normal text-fg-muted";
  const td = "border-b border-border px-2 py-1 align-top";
  const btn =
    "border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50";

  const section = (title: string, count: number, body: ReactNode) => (
    <section className="mb-4">
      <h2 className="mb-1 font-semibold">
        {title} <span className="font-normal text-fg-muted">({count})</span>
      </h2>
      {count ? (
        body
      ) : (
        <div className="text-fg-muted">{t("structure.none")}</div>
      )}
    </section>
  );

  return (
    <div
      className={`flex h-full flex-col text-[13px] ${active ? "" : "hidden"}`}
    >
      <div className="flex items-center gap-2 border-b border-border bg-chrome px-3 py-1.5">
        <span className="min-w-0 flex-1 truncate text-fg-muted">
          {t("structure.readOnly")}
        </span>
        <button className={btn} onClick={script}>
          {t("structure.scriptCreate")}
        </button>
        <button className={btn} disabled={loading} onClick={load}>
          {t("explorer.refresh")}
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-3 select-text">
        {info === undefined ? (
          <div className="text-fg-muted">{t("structure.loading")}</div>
        ) : info === null ? (
          <div className="text-fg-muted">{t("structure.notFound")}</div>
        ) : (
          <>
            {section(
              t("structure.columns"),
              info.columns?.length ?? 0,
              <table className="w-full border-collapse border border-border">
                <thead className="bg-chrome">
                  <tr>
                    <th className={th + " w-10"} />
                    <th className={th}>{t("structure.columnName")}</th>
                    <th className={th}>{t("structure.dataType")}</th>
                    <th className={th + " text-center"}>
                      {t("structure.allowNulls")}
                    </th>
                    <th className={th}>{t("structure.default")}</th>
                    <th className={th}>{t("structure.description")}</th>
                  </tr>
                </thead>
                <tbody>
                  {(info.columns ?? []).map((c) => (
                    <tr key={c.name}>
                      <td className={td + " text-fg-muted"}>
                        {[
                          pk.has(c.name) ? "PK" : "",
                          fkCols.has(c.name) ? "FK" : "",
                        ]
                          .filter(Boolean)
                          .join(", ")}
                      </td>
                      <td className={td}>{c.name}</td>
                      <td className={td}>
                        {c.type}
                        {c.identity ? (
                          <span className="text-fg-muted">
                            {" "}
                            ({t("structure.identity")})
                          </span>
                        ) : null}
                        {c.computed ? (
                          <span className="text-fg-muted">
                            {" "}
                            ({t("structure.computed")})
                          </span>
                        ) : null}
                      </td>
                      <td className={td + " text-center"}>
                        <input
                          type="checkbox"
                          checked={c.nullable}
                          readOnly
                          tabIndex={-1}
                          aria-label={t("structure.allowNulls")}
                        />
                      </td>
                      <td className={td}>{c.default ?? ""}</td>
                      <td className={td}>{c.description ?? ""}</td>
                    </tr>
                  ))}
                </tbody>
              </table>,
            )}
            {section(
              t("structure.indexes"),
              info.indexes?.length ?? 0,
              <table className="w-full border-collapse border border-border">
                <thead className="bg-chrome">
                  <tr>
                    <th className={th}>{t("structure.name")}</th>
                    <th className={th}>{t("structure.keyColumns")}</th>
                    <th className={th}>{t("structure.indexType")}</th>
                  </tr>
                </thead>
                <tbody>
                  {(info.indexes ?? []).map((x) => (
                    <tr key={x.name}>
                      <td className={td}>{x.name}</td>
                      <td className={td}>{(x.columns ?? []).join(", ")}</td>
                      <td className={td}>
                        {x.primary
                          ? t("structure.primaryKey")
                          : x.unique
                            ? t("structure.unique")
                            : t("structure.nonUnique")}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>,
            )}
            {section(
              t("structure.foreignKeys"),
              info.foreignKeys?.length ?? 0,
              <table className="w-full border-collapse border border-border">
                <thead className="bg-chrome">
                  <tr>
                    <th className={th}>{t("structure.name")}</th>
                    <th className={th}>{t("structure.keyColumns")}</th>
                    <th className={th}>{t("structure.references")}</th>
                  </tr>
                </thead>
                <tbody>
                  {(info.foreignKeys ?? []).map((f, i) => (
                    <tr key={f.name || i}>
                      <td className={td}>{f.name}</td>
                      <td className={td}>{(f.columns ?? []).join(", ")}</td>
                      <td className={td}>
                        {refLabel(f.refTable)}
                        {f.refColumns?.length
                          ? " (" + f.refColumns.join(", ") + ")"
                          : ""}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>,
            )}
            {section(
              t("structure.triggers"),
              info.triggers?.length ?? 0,
              <ul className="list-disc pl-6">
                {(info.triggers ?? []).map((x) => (
                  <li key={x}>{x}</li>
                ))}
              </ul>,
            )}
          </>
        )}
      </div>
    </div>
  );
}
