import { useSyncExternalStore } from "react";

/** 破壞性操作可復原的秒數（DESIGN_CONSTITUTION 第 4 條）。 */
export const UNDO_MS = 5000;

export interface PendingAction {
  id: number;
  message: string;
  /** 時間到（或程式結束前）真正執行。 */
  commit: () => void | Promise<void>;
  /** 使用者按「復原」：還原畫面，commit 不會執行。 */
  undo: () => void;
}

let seq = 0;
let pending: PendingAction[] = [];
const timers = new Map<number, ReturnType<typeof setTimeout>>();
const listeners = new Set<() => void>();

function emit(): void {
  listeners.forEach((fn) => fn());
}

async function run(a: PendingAction): Promise<void> {
  clearTimeout(timers.get(a.id));
  timers.delete(a.id);
  pending = pending.filter((x) => x.id !== a.id);
  emit();
  try {
    await a.commit();
  } catch {
    /* commit 自行處理錯誤顯示 */
  }
}

/**
 * 破壞性操作：畫面立即反映（呼叫端先做），實際執行延後 5 秒；期間可按「復原」。
 */
export function deferDestructive(
  message: string,
  commit: PendingAction["commit"],
  undo: PendingAction["undo"],
): void {
  const a: PendingAction = { id: ++seq, message, commit, undo };
  pending = [...pending, a];
  timers.set(
    a.id,
    setTimeout(() => void run(a), UNDO_MS),
  );
  emit();
}

/** 復原一個尚未執行的操作。 */
export function undoAction(id: number): void {
  const a = pending.find((x) => x.id === id);
  if (!a) return;
  clearTimeout(timers.get(id));
  timers.delete(id);
  pending = pending.filter((x) => x.id !== id);
  emit();
  a.undo();
}

/** 程式結束前：立即執行所有等待中的操作。 */
export async function flushPending(): Promise<void> {
  for (const a of [...pending]) await run(a);
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function usePendingActions(): PendingAction[] {
  return useSyncExternalStore(subscribe, () => pending);
}
