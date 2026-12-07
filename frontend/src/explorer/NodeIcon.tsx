import type { ReactElement } from "react";
import { ObjectKind } from "../../bindings/quill/internal/driver/models";
import type { TreeNode } from "./tree";

/**
 * 物件總管圖示：自繪 16×16 SVG（仿 SSMS 的扁平圖示）。
 * 不用 emoji／符號字元，避免 macOS 與 Windows 字型渲染差異。
 */
export type IconName =
  | "server"
  | "database"
  | "folder"
  | "table"
  | "view"
  | "column"
  | "key"
  | "constraint"
  | "trigger"
  | "index"
  | "procedure"
  | "function";

const LINE = "#7c8796";

const PATHS: Record<IconName, ReactElement> = {
  server: (
    <>
      <rect x="3.5" y="1.5" width="9" height="13" rx="1" fill="#e4e8ee" stroke={LINE} />
      <path d="M5.5 4.5h5M5.5 6.5h5" stroke={LINE} />
      <circle cx="8" cy="11.5" r="1.2" fill="#3fae5a" />
    </>
  ),
  database: (
    <>
      <path
        d="M2.5 4v8c0 1.4 2.5 2.5 5.5 2.5s5.5-1.1 5.5-2.5V4"
        fill="#e9edf2"
        stroke={LINE}
      />
      <ellipse cx="8" cy="4" rx="5.5" ry="2.5" fill="#f2c14e" stroke="#b8902e" />
      <path d="M2.5 8c0 1.4 2.5 2.5 5.5 2.5s5.5-1.1 5.5-2.5" fill="none" stroke={LINE} />
    </>
  ),
  folder: (
    <>
      <path d="M1.5 3.5h5l1.5 1.5h6.5v8.5h-13z" fill="#e8b84a" stroke="#b88a2a" />
      <path d="M1.5 6.5h13" stroke="#f6d98a" />
    </>
  ),
  table: (
    <>
      <rect x="1.5" y="2.5" width="13" height="11" fill="#fff" stroke="#4a78b0" />
      <rect x="1.5" y="2.5" width="13" height="3" fill="#4a86c8" stroke="#4a78b0" />
      <path d="M1.5 9.5h13M6 5.5v8M10.5 5.5v8" stroke="#9db4cf" />
    </>
  ),
  view: (
    <>
      <rect x="1.5" y="2.5" width="13" height="11" fill="#fff" stroke="#3d8f86" />
      <rect x="1.5" y="2.5" width="13" height="3" fill="#47a89d" stroke="#3d8f86" />
      <circle cx="5.5" cy="10" r="2" fill="none" stroke="#3d8f86" />
      <circle cx="10.5" cy="10" r="2" fill="none" stroke="#3d8f86" />
      <path d="M7.5 10h1" stroke="#3d8f86" />
    </>
  ),
  column: (
    <>
      <rect x="2.5" y="1.5" width="11" height="13" fill="#fff" stroke="#9db4cf" />
      <rect x="6" y="1.5" width="4" height="13" fill="#4a86c8" stroke="#4a78b0" />
    </>
  ),
  key: (
    <>
      <circle cx="5" cy="8" r="3" fill="#f2c14e" stroke="#b8902e" />
      <circle cx="4.5" cy="8" r="0.9" fill="#fff" />
      <path d="M8 8h6.5M12 8v2.5M14 8v2" stroke="#b8902e" strokeWidth="1.5" />
    </>
  ),
  constraint: (
    <>
      <rect x="1.5" y="1.5" width="13" height="13" rx="2" fill="#e9f5ec" stroke="#3fae5a" />
      <path d="M4.5 8.2l2.3 2.3 4.7-5" fill="none" stroke="#2f8f47" strokeWidth="1.6" />
    </>
  ),
  trigger: <path d="M9.5 1L3.5 9h4l-1 6 6-8h-4z" fill="#f2b130" stroke="#b97f16" strokeLinejoin="round" />,
  index: (
    <>
      <rect x="1.5" y="1.5" width="13" height="13" fill="#fff" stroke="#8a6fc0" />
      <path d="M4 4.5h8M4 7h6M4 9.5h7M4 12h4" stroke="#8a6fc0" strokeWidth="1.2" />
    </>
  ),
  procedure: (
    <>
      <circle cx="8" cy="8" r="4.5" fill="#cfd8e3" stroke="#5b6b80" />
      <path
        d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4"
        stroke="#5b6b80"
        strokeWidth="1.4"
      />
      <circle cx="8" cy="8" r="1.6" fill="#fff" stroke="#5b6b80" />
    </>
  ),
  function: (
    <>
      <rect x="1.5" y="1.5" width="13" height="13" rx="2" fill="#efe9fa" stroke="#8a6fc0" />
      <text
        x="8"
        y="11.6"
        textAnchor="middle"
        fontSize="9"
        fontStyle="italic"
        fontWeight="700"
        fontFamily="Georgia, serif"
        fill="#6a4fa8"
      >
        fx
      </text>
    </>
  ),
};

const KIND_ICON: Record<string, IconName> = {
  [ObjectKind.KindServer]: "server",
  [ObjectKind.KindDatabase]: "database",
  [ObjectKind.KindFolder]: "folder",
  [ObjectKind.KindTable]: "table",
  [ObjectKind.KindView]: "view",
  [ObjectKind.KindColumn]: "column",
  [ObjectKind.KindKey]: "key",
  [ObjectKind.KindConstraint]: "constraint",
  [ObjectKind.KindTrigger]: "trigger",
  [ObjectKind.KindIndex]: "index",
  [ObjectKind.KindProcedure]: "procedure",
  [ObjectKind.KindFunction]: "function",
};

/** 節點對應的圖示名稱；主索引鍵資料行顯示鑰匙。 */
export function nodeIconName(n: TreeNode): IconName | undefined {
  if (n.ref.kind === ObjectKind.KindColumn && n.obj?.column?.pk) return "key";
  return KIND_ICON[n.ref.kind ?? ""];
}

export function Icon({ name, className = "" }: { name: IconName; className?: string }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width="16"
      height="16"
      className={`inline-block shrink-0 align-[-3px] ${className}`}
      aria-hidden
    >
      {PATHS[name]}
    </svg>
  );
}

export function NodeIcon({ node, className }: { node: TreeNode; className?: string }) {
  const name = nodeIconName(node);
  return name ? <Icon name={name} className={className} /> : null;
}
