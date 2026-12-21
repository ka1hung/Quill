import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { getUiZoom, subscribeUiZoom } from "./uiZoom";

/** 介面縮放改變時在右下角短暫顯示目前比例（數字不需翻譯）。 */
export function UiZoomIndicator() {
  const zoom = useSyncExternalStore(subscribeUiZoom, getUiZoom);
  const [visible, setVisible] = useState(false);
  const first = useRef(true);

  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    setVisible(true);
    const id = setTimeout(() => setVisible(false), 1200);
    return () => clearTimeout(id);
  }, [zoom]);

  if (!visible) return null;
  return (
    <div className="pointer-events-none fixed top-12 left-1/2 z-50 -translate-x-1/2 rounded border border-border bg-chrome px-3 py-1 tabular-nums shadow" role="status">
      {zoom}%
    </div>
  );
}
