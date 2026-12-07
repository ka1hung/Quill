import {
  FolderKind,
  ObjectKind,
  ScriptKind,
} from "../../bindings/quill/internal/driver/models";
import type { TFunction } from "../i18n";
import { SEPARATOR, type MenuItem } from "../app/menuItem";
import type { TreeNode } from "./tree";
import type { TaskKind } from "./TaskDialogs";

export type ScriptTarget = "window" | "file" | "clipboard";

/** 安全性節點的動作：新增登入／使用者／資料庫角色、屬性、刪除。 */
export type AccountMode =
  "newLogin" | "newUser" | "newRole" | "edit" | "delete";

/** 物件總管右鍵選單觸發的動作（由 App 實作：開新查詢視窗、剪貼簿等）。 */
export interface ExplorerActions {
  newQuery(n: TreeNode): void;
  script(n: TreeNode, kind: ScriptKind, target: ScriptTarget): void;
  selectTop(n: TreeNode): void;
  editTop(n: TreeNode): void;
  execProc(n: TreeNode): void;
  properties(n: TreeNode): void;
  disconnect(n: TreeNode): void;
  /** 伺服器節點「註冊…」：加入已註冊的伺服器。 */
  register(n: TreeNode): void;
  /** 資料庫節點「找這個值在哪裡...」。 */
  findValue(n: TreeNode): void;
  /** 資料庫節點「工作」子選單：備份、還原、匯入資料、匯出資料、產生指令碼。 */
  task(n: TreeNode, kind: TaskKind): void;
  /** 資料表「設計」：表結構檢視（唯讀）。 */
  design(n: TreeNode): void;
  /** 安全性（登入、使用者、資料庫角色）；done 在變更完成後重新整理物件總管。 */
  account(n: TreeNode, mode: AccountMode, done?: () => void): void;
}

/**
 * 依節點種類組出與 SSMS 相同的右鍵選單。
 * supportsAlter：資料庫是否有 ALTER VIEW 等語法（SQLite 沒有），由伺服器節點的能力決定。
 */
export function buildMenu(
  n: TreeNode,
  t: TFunction,
  a: ExplorerActions,
  refresh: () => void,
  supportsAlter: boolean,
  readOnly = false,
): MenuItem[] {
  const to = (kind: ScriptKind): MenuItem => ({
    label: t(`explorer.script.${kind}` as "explorer.script.create"),
    items: [
      {
        label: t("explorer.toNewWindow"),
        onClick: () => a.script(n, kind, "window"),
      },
      {
        label: t("explorer.toFile"),
        onClick: () => a.script(n, kind, "file"),
      },
      {
        label: t("explorer.toClipboard"),
        onClick: () => a.script(n, kind, "clipboard"),
      },
    ],
  });
  // SSMS 中不適用的項目顯示為停用（例如資料表的 ALTER 至）
  const off = (kind: ScriptKind): MenuItem => ({
    label: t(`explorer.script.${kind}` as "explorer.script.create"),
    disabled: true,
  });
  const refreshItem: MenuItem = {
    label: t("explorer.refresh"),
    onClick: refresh,
    shortcut: "F5",
  };
  const props: MenuItem = {
    label: t("term.properties"),
    onClick: () => a.properties(n),
    shortcut: "F4",
  };
  // SQLite 沒有 ALTER VIEW／CREATE OR ALTER
  const alter = supportsAlter
    ? [to(ScriptKind.ScriptAlter), to(ScriptKind.ScriptCreateOrAlter)]
    : [];
  // CREATE、ALTER、CREATE OR ALTER、DROP、DROP 和 CREATE（SSMS 順序）
  const ddl = [
    to(ScriptKind.ScriptCreate),
    ...alter,
    to(ScriptKind.ScriptDrop),
    to(ScriptKind.ScriptDropCreate),
  ];

  // 安全性：唯讀連線不能新增或刪除（Go 端也會擋）
  const acc = (label: string, mode: AccountMode): MenuItem => ({
    label,
    disabled: readOnly && mode !== "edit",
    onClick: () => a.account(n, mode),
  });
  const accountScript = (label: string): MenuItem => ({
    label,
    items: [
      to(ScriptKind.ScriptCreate),
      to(ScriptKind.ScriptDrop),
      to(ScriptKind.ScriptDropCreate),
    ],
  });
  const accountProps: MenuItem = {
    label: t("term.properties"),
    onClick: () => a.account(n, "edit"),
  };

  switch (n.ref.kind) {
    case ObjectKind.KindFolder:
      switch (n.ref.folder) {
        case FolderKind.FolderSecurity:
          return [
            {
              label: t("sec.new"),
              items: n.ref.database
                ? [
                    acc(t("sec.newUser"), "newUser"),
                    acc(t("sec.newRole"), "newRole"),
                  ]
                : [acc(t("sec.newLogin"), "newLogin")],
            },
            SEPARATOR,
            refreshItem,
          ];
        case FolderKind.FolderLogins:
          return [acc(t("sec.newLogin"), "newLogin"), SEPARATOR, refreshItem];
        case FolderKind.FolderUsers:
          return [acc(t("sec.newUser"), "newUser"), SEPARATOR, refreshItem];
        case FolderKind.FolderDatabaseRoles:
          return [acc(t("sec.newRole"), "newRole"), SEPARATOR, refreshItem];
      }
      return [refreshItem];
    case ObjectKind.KindLogin:
      return [
        acc(t("sec.newLogin"), "newLogin"),
        SEPARATOR,
        accountScript(t("sec.scriptLoginAs")),
        SEPARATOR,
        acc(t("sec.delete"), "delete"),
        SEPARATOR,
        refreshItem,
        accountProps,
      ];
    case ObjectKind.KindUser:
      return [
        acc(t("sec.newUser"), "newUser"),
        SEPARATOR,
        accountScript(t("sec.scriptUserAs")),
        SEPARATOR,
        acc(t("sec.delete"), "delete"),
        SEPARATOR,
        refreshItem,
        accountProps,
      ];
    case ObjectKind.KindRole:
      return [
        acc(t("sec.newRole"), "newRole"),
        SEPARATOR,
        accountScript(t("sec.scriptRoleAs")),
        SEPARATOR,
        acc(t("sec.delete"), "delete"),
        SEPARATOR,
        refreshItem,
        accountProps,
      ];
    case ObjectKind.KindServer:
      return [
        { label: t("term.newQuery"), onClick: () => a.newQuery(n) },
        SEPARATOR,
        { label: t("explorer.disconnect"), onClick: () => a.disconnect(n) },
        { label: t("registered.register"), onClick: () => a.register(n) },
        SEPARATOR,
        refreshItem,
      ];
    case ObjectKind.KindDatabase:
      return [
        { label: t("term.newQuery"), onClick: () => a.newQuery(n) },
        ...(supportsAlter
          ? [
              {
                label: t("explorer.scriptDbAs"),
                items: [
                  to(ScriptKind.ScriptCreate),
                  to(ScriptKind.ScriptDrop),
                  to(ScriptKind.ScriptDropCreate),
                ],
              },
            ]
          : []),
        { label: t("findValue.menu"), onClick: () => a.findValue(n) },
        SEPARATOR,
        {
          // 唯讀連線只開放備份、匯出資料、產生指令碼（Go 端也會擋寫入）
          label: t("term.tasks"),
          items: [
            {
              label: t("term.backUp") + "...",
              onClick: () => a.task(n, "backup"),
            },
            {
              label: t("term.restore"),
              disabled: readOnly,
              items: [
                {
                  label: t("task.restoreDb"),
                  onClick: () => a.task(n, "restore"),
                },
              ],
            },
            SEPARATOR,
            {
              label: t("term.generateScripts") + "...",
              onClick: () => a.task(n, "scripts"),
            },
            SEPARATOR,
            {
              label: t("term.importData") + "...",
              disabled: readOnly,
              onClick: () => a.task(n, "import"),
            },
            {
              label: t("term.exportData") + "...",
              onClick: () => a.task(n, "export"),
            },
          ],
        },
        SEPARATOR,
        refreshItem,
        props,
      ];
    case ObjectKind.KindTable:
      return [
        { label: t("structure.menu"), onClick: () => a.design(n) },
        { label: t("term.selectTop1000Rows"), onClick: () => a.selectTop(n) },
        { label: t("term.editTop200Rows"), onClick: () => a.editTop(n) },
        {
          label: t("term.scriptTableAs"),
          items: [
            to(ScriptKind.ScriptCreate),
            off(ScriptKind.ScriptAlter),
            to(ScriptKind.ScriptDrop),
            to(ScriptKind.ScriptDropCreate),
            SEPARATOR,
            to(ScriptKind.ScriptSelect),
            to(ScriptKind.ScriptInsert),
            to(ScriptKind.ScriptUpdate),
            to(ScriptKind.ScriptDelete),
            SEPARATOR,
            off(ScriptKind.ScriptExecuteTo),
          ],
        },
        SEPARATOR,
        refreshItem,
        props,
      ];
    case ObjectKind.KindView:
      return [
        { label: t("term.selectTop1000Rows"), onClick: () => a.selectTop(n) },
        { label: t("term.editTop200Rows"), onClick: () => a.editTop(n) },
        {
          label: t("explorer.scriptViewAs"),
          items: [
            ...ddl,
            SEPARATOR,
            to(ScriptKind.ScriptSelect),
            to(ScriptKind.ScriptInsert),
            to(ScriptKind.ScriptUpdate),
            to(ScriptKind.ScriptDelete),
          ],
        },
        SEPARATOR,
        refreshItem,
        props,
      ];
    case ObjectKind.KindProcedure:
      return [
        {
          label: t("term.modify"),
          onClick: () => a.script(n, ScriptKind.ScriptAlter, "window"),
        },
        {
          label: t("term.executeStoredProcedure") + "...",
          onClick: () => a.execProc(n),
        },
        {
          label: t("explorer.scriptProcAs"),
          items: [...ddl, SEPARATOR, to(ScriptKind.ScriptExecuteTo)],
        },
        SEPARATOR,
        refreshItem,
        props,
      ];
    case ObjectKind.KindFunction:
      return [
        {
          label: t("term.modify"),
          onClick: () => a.script(n, ScriptKind.ScriptAlter, "window"),
        },
        {
          label: t("explorer.scriptFuncAs"),
          items: ddl,
        },
        SEPARATOR,
        refreshItem,
        props,
      ];
    case ObjectKind.KindTrigger:
    case ObjectKind.KindIndex:
      return [
        {
          label: t("explorer.scriptAs"),
          items: [
            to(ScriptKind.ScriptCreate),
            to(ScriptKind.ScriptDrop),
            to(ScriptKind.ScriptDropCreate),
          ],
        },
        SEPARATOR,
        refreshItem,
      ];
  }
  return [refreshItem];
}
