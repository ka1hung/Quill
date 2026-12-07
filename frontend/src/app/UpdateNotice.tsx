import { useEffect, useState } from "react";
import { Browser } from "@wailsio/runtime";
import { AppService } from "../../bindings/quill/internal/service";
import type { Info } from "../../bindings/quill/internal/update/models";
import { useI18n } from "../i18n";
import { useCommands } from "../keymap/keymap";
import { getSetting } from "./settings";

const SKIP_KEY = "quill.skipVersion";

function skippedVersion(): string {
  try {
    return localStorage.getItem(SKIP_KEY) ?? "";
  } catch {
    return "";
  }
}

type Notice =
  | { kind: "available"; info: Info }
  | { kind: "message"; text: string };

/**
 * 新版通知：啟動時（設定開啟時）與「檢查更新...」指令查詢 GitHub Releases。
 * 只提示並開啟下載頁，不自動安裝；自動檢查時略過使用者選擇略過的版本。
 */
export function UpdateNotice() {
  const { t } = useI18n();
  const [notice, setNotice] = useState<Notice | null>(null);

  const check = async (manual: boolean) => {
    if (manual) setNotice({ kind: "message", text: t("update.checking") });
    try {
      const info = await AppService.CheckUpdate();
      if (!info.enabled) {
        if (manual) setNotice({ kind: "message", text: t("update.disabled") });
        return;
      }
      if (info.available && (manual || info.latest !== skippedVersion())) {
        setNotice({ kind: "available", info });
        return;
      }
      if (manual)
        setNotice({ kind: "message", text: t("update.upToDate", { current: info.current }) });
    } catch {
      // 自動檢查失敗（離線等）不打擾使用者
      if (manual) setNotice({ kind: "message", text: t("update.failed") });
    }
  };

  useCommands({ "app.checkUpdates": () => void check(true) });

  useEffect(() => {
    if (!getSetting("autoUpdateCheck")) return;
    const timer = setTimeout(() => void check(false), 5000);
    return () => clearTimeout(timer);
    // 只在啟動時檢查一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 一般訊息幾秒後自動消失
  useEffect(() => {
    if (notice?.kind !== "message" || notice.text === t("update.checking")) return;
    const timer = setTimeout(() => setNotice(null), 5000);
    return () => clearTimeout(timer);
  }, [notice, t]);

  if (!notice) return null;
  const close = () => setNotice(null);
  return (
    <div className="pointer-events-none fixed right-4 bottom-8 z-[70]">
      <div
        role="status"
        className="pointer-events-auto flex items-center gap-3 border border-border bg-chrome px-3 py-2 text-[13px] shadow-lg"
      >
        {notice.kind === "message" ? (
          <span>{notice.text}</span>
        ) : (
          <>
            <span>
              {t("update.available", {
                latest: notice.info.latest,
                current: notice.info.current,
              })}
            </span>
            <button
              className="font-semibold text-accent hover:underline"
              onClick={() => {
                void Browser.OpenURL(notice.info.url);
                close();
              }}
            >
              {t("update.download")}
            </button>
            <button
              className="text-accent hover:underline"
              onClick={() => {
                try {
                  localStorage.setItem(SKIP_KEY, notice.info.latest);
                } catch {
                  /* 無法儲存時只影響本次 */
                }
                close();
              }}
            >
              {t("update.skip")}
            </button>
          </>
        )}
        <button
          className="px-1 text-fg-muted hover:text-fg"
          aria-label={t("update.close")}
          title={t("update.close")}
          onClick={close}
        >
          ×
        </button>
      </div>
    </div>
  );
}
