import { useEffect, useReducer, useRef, useState } from "react";
import type { TextLine } from "../../bindings/quill/internal/service";
import type { RowCache } from "./rowCache";
import { useMessageText } from "./MessagesList";
import { useI18n } from "../i18n";

const LINE_HEIGHT = 18;

/**
 * 結果到文字（Ctrl+T）：SSMS 的等寬文字排版由 Go 端產生，這裡只做虛擬捲動顯示，
 * 捲動到哪裡才向 Go 取哪幾行（不把整份結果放進 React state）。
 */
export function TextResults({ cache, lines }: { cache: RowCache<TextLine>; lines: number }) {
  const { t } = useI18n();
  const messageText = useMessageText();
  const box = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [height, setHeight] = useState(300);
  const [, redraw] = useReducer((x: number) => x + 1, 0);

  useEffect(() => cache.onLoaded(() => redraw()), [cache]);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setHeight(el.clientHeight));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const first = Math.max(0, Math.floor(scrollTop / LINE_HEIGHT) - 5);
  const last = Math.min(lines, Math.ceil((scrollTop + height) / LINE_HEIGHT) + 5);
  useEffect(() => cache.ensure(first, last), [cache, first, last, lines]);

  const render = (l: TextLine): { text: string; color: string } => {
    const m = l.msg;
    if (!m) return { text: l.text, color: "" };
    const color = m.kind === "error" ? "text-danger" : m.kind === "warning" ? "text-amber-600 dark:text-amber-400" : "";
    if (l.header) {
      const p = { number: m.number ?? 0, severity: m.severity ?? 0, state: m.state ?? 0, line: m.line ?? 0 };
      return { text: m.line ? t("results.serverError", p) : t("results.serverErrorNoLine", p), color };
    }
    // 只有一行的訊息依語系顯示；多行訊息（PRINT 含換行）照原文逐行顯示
    const localized = messageText(m);
    return { text: (l.part ?? 0) === 0 && !localized.includes("\n") ? localized : l.text, color };
  };

  const rows = [];
  for (let i = first; i < last; i++) {
    const l = cache.get(i);
    const { text, color } = l ? render(l) : { text: "", color: "" };
    rows.push(
      <div key={i} className={`absolute left-0 whitespace-pre px-2 ${color}`} style={{ top: i * LINE_HEIGHT, height: LINE_HEIGHT, lineHeight: `${LINE_HEIGHT}px` }}>
        {text}
      </div>,
    );
  }

  return (
    <div ref={box} className="h-full min-h-0 overflow-auto bg-surface font-mono text-[13px] select-text" onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}>
      <div className="relative" style={{ height: lines * LINE_HEIGHT }}>
        {rows}
      </div>
    </div>
  );
}
