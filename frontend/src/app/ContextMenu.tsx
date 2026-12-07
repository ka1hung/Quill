import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useCommands, useModal } from "../keymap/keymap";

export interface MenuItem {
  label: string;
  onClick?: () => void;
  items?: MenuItem[];
  disabled?: boolean;
  shortcut?: string;
}

/** 分隔線 */
export const SEPARATOR: MenuItem = { label: "-" };

function MenuList({ items, x, y, onClose }: { items: MenuItem[]; x: number; y: number; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ x, y });
  const [open, setOpen] = useState<number>();
  const [active, setActive] = useState(-1);
  const [subPos, setSubPos] = useState({ x: 0, y: 0 });

  // 超出視窗時往左／往上移
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    setPos({ x: Math.max(0, Math.min(x, window.innerWidth - r.width - 4)), y: Math.max(0, Math.min(y, window.innerHeight - r.height - 4)) });
  }, [x, y]);

  useEffect(() => ref.current?.focus(), []);

  const openSub = (i: number, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    setSubPos({ x: r.right - 2, y: r.top - 3 });
    setOpen(i);
  };

  const activate = (i: number, el?: HTMLElement | null) => {
    const it = items[i];
    if (!it || it.disabled || it.label === "-") return;
    if (it.items) {
      if (el) openSub(i, el);
      return;
    }
    onClose();
    it.onClick?.();
  };

  // 選單本身的方向鍵與 Enter（Windows 選單的標準操作）
  const onKeyDown = (e: React.KeyboardEvent) => {
    const step = (d: number) => {
      let i = active;
      for (let n = 0; n < items.length; n++) {
        i = (i + d + items.length) % items.length;
        if (items[i].label !== "-" && !items[i].disabled) break;
      }
      setActive(i);
    };
    if (e.key === "ArrowDown") step(1);
    else if (e.key === "ArrowUp") step(-1);
    else if (e.key === "Enter" || e.key === "ArrowRight") activate(active, ref.current?.children[active] as HTMLElement);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };

  return (
    <>
      <div
        ref={ref}
        tabIndex={-1}
        role="menu"
        className="fixed z-[60] min-w-52 border border-border bg-surface py-1 text-[13px] shadow-lg outline-none"
        style={{ left: pos.x, top: pos.y }}
        onKeyDown={onKeyDown}
        onContextMenu={(e) => e.preventDefault()}
      >
        {items.map((it, i) =>
          it.label === "-" ? (
            <div key={i} className="my-1 h-px bg-border" />
          ) : (
            <div
              key={i}
              role="menuitem"
              aria-disabled={it.disabled}
              className={`flex cursor-default items-center gap-6 px-6 py-1 ${it.disabled ? "text-fg-muted" : i === active || i === open ? "bg-selection" : ""}`}
              onMouseEnter={(e) => {
                setActive(i);
                if (it.items) openSub(i, e.currentTarget);
                else setOpen(undefined);
              }}
              onClick={(e) => activate(i, e.currentTarget)}
            >
              <span className="flex-1 whitespace-nowrap">{it.label}</span>
              {it.shortcut ? <span className="text-fg-muted">{it.shortcut}</span> : null}
              {it.items ? <span aria-hidden>›</span> : null}
            </div>
          ),
        )}
      </div>
      {open !== undefined && items[open]?.items ? <MenuList items={items[open].items!} x={subPos.x} y={subPos.y} onClose={onClose} /> : null}
    </>
  );
}

/** 右鍵選單：點外面或 Esc 關閉。 */
export function ContextMenu({ items, x, y, onClose }: { items: MenuItem[]; x: number; y: number; onClose: () => void }) {
  useModal();
  useCommands({ "dialog.cancel": onClose });
  return (
    <>
      <div className="fixed inset-0 z-[59]" onMouseDown={onClose} onContextMenu={(e) => (e.preventDefault(), onClose())} />
      <MenuList items={items} x={x} y={y} onClose={onClose} />
    </>
  );
}
