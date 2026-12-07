import { useEffect, useState, useSyncExternalStore } from "react";
import { chordState } from "../keymap/keymap";
import type { QuerySnapshot } from "../query/model";
import { formatElapsed } from "../grid/format";
import { useI18n } from "../i18n";

function baseName(p: string): string {
  return p.split(/[\\/]/).pop() ?? p;
}

function subscribeChord(fn: () => void): () => void {
  chordState.listeners.add(fn);
  return () => chordState.listeners.delete(fn);
}

/** 依背景色選擇可讀的文字顏色（WCAG 相對亮度）。 */
export function contrastText(hex: string): string {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
  if (!m) return "";
  const n = parseInt(m[1], 16);
  const lin = (c: number) => {
    const v = c / 255;
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  };
  const l = 0.2126 * lin((n >> 16) & 255) + 0.7152 * lin((n >> 8) & 255) + 0.0722 * lin(n & 255);
  return l > 0.179 ? "#000000" : "#ffffff";
}

/** 查詢視窗狀態列：執行狀態、伺服器、登入、資料庫、耗時、資料列數。 */
export function StatusBar({ snap }: { snap?: QuerySnapshot }) {
  const { t } = useI18n();
  const [now, setNow] = useState(() => Date.now());
  const running = snap?.status === "running";

  useEffect(() => {
    if (!running) return;
    const id = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(id);
  }, [running]);

  const chord = useSyncExternalStore(subscribeChord, () => chordState.pending);
  if (chord) {
    // 和弦鍵第一段已按下（同 SSMS 狀態列提示）
    return <div className="flex h-6 shrink-0 items-center border-t border-border bg-chrome px-2 text-[12px]">{t("status.chordPending", { key: chord })}</div>;
  }
  if (!snap?.conn) {
    return <div className="flex h-6 shrink-0 items-center border-t border-border bg-chrome px-2 text-[12px] text-fg-muted">{t("status.notConnected")}</div>;
  }
  const conn = snap.conn;
  const elapsedNs = running && snap.startedAt ? (now - snap.startedAt) * 1e6 : snap.elapsedNs;
  const statusText = {
    idle: t("status.ready"),
    running: t("status.executing"),
    succeeded: t("status.succeeded"),
    failed: t("status.failed"),
    canceled: t("status.canceled"),
  }[snap.status];
  const icon = { idle: "", running: "⟳", succeeded: "✓", failed: "✕", canceled: "■" }[snap.status];
  // 連線設定「使用自訂色彩」時整條狀態列用該色（同 SSMS），文字自動取黑或白
  const fg = conn.color ? contrastText(conn.color) : "";
  const style = fg ? { background: conn.color, color: fg } : undefined;
  const server = conn.driver === "sqlite" ? baseName(conn.server) : conn.server;

  return (
    <div className="flex h-6 shrink-0 items-center gap-0 border-t border-border bg-chrome text-[12px]" style={style} data-testid="statusbar">
      <div className={`flex-1 truncate px-2 ${snap.status === "failed" && !style ? "text-danger" : ""}`}>
        {icon ? <span className="mr-1">{icon}</span> : null}
        {statusText}
      </div>
      {conn.readOnly ? <div className="border-l border-border px-2 font-semibold">{t("status.readOnly")}</div> : null}
      {snap.tranCount > 0 ? (
        <div className={`border-l border-border px-2 font-semibold ${style ? "" : "text-danger"}`}>{t("status.openTransactions", { n: snap.tranCount })}</div>
      ) : null}
      <div className="max-w-64 truncate border-l border-border px-2" title={conn.server}>
        {server}
      </div>
      {conn.user ? <div className="border-l border-border px-2">{conn.user}</div> : null}
      <div className="border-l border-border px-2">{conn.database}</div>
      <div className="border-l border-border px-2 tabular-nums">{formatElapsed(elapsedNs)}</div>
      <div className="border-l border-border px-2 tabular-nums">{t("status.rows", { n: snap.rowCount })}</div>
    </div>
  );
}
