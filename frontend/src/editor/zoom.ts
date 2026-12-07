/** 縮放（同 SSMS：每個查詢視窗各自縮放，20%～400%）。 */
export const BASE_FONT_PX = 13;
const ZOOM_MIN = 20;
const ZOOM_MAX = 400;
/** Ctrl+Shift+. ／ Ctrl+Shift+, 依序切換的縮放比例（同 SSMS 下拉的選項）。 */
const ZOOM_STEPS = [20, 50, 70, 100, 150, 200, 400];

export function nextZoom(cur: number, dir: 1 | -1): number {
  if (dir > 0) return ZOOM_STEPS.find((z) => z > cur) ?? ZOOM_MAX;
  return [...ZOOM_STEPS].reverse().find((z) => z < cur) ?? ZOOM_MIN;
}

/** 滑鼠滾輪：每格 10%。 */
export function wheelZoom(cur: number, deltaY: number): number {
  const z = Math.round(cur / 10) * 10 + (deltaY < 0 ? 10 : -10);
  return Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, z));
}
