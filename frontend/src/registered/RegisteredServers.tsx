import { Icon } from "../explorer/NodeIcon";
import { useCallback, useEffect, useState } from "react";
import { RegisteredService } from "../../bindings/quill/internal/service";
import type { RegisteredServer } from "../../bindings/quill/internal/service/models";
import { ContextMenu, SEPARATOR, type MenuItem } from "../app/ContextMenu";
import { deferDestructive } from "../app/undo";
import type { UserError } from "../app/errors";
import { toUserError } from "../app/errors";
import { useI18n } from "../i18n";
import { NameDialog } from "./NameDialog";
import { RegisterDialog } from "./RegisterDialog";
import { TransferDialog } from "./TransferDialog";

const ROW = 22;

interface Props {
  /** 雙擊或右鍵「新增查詢」：以註冊的連線開新查詢視窗。 */
  onConnect: (s: RegisteredServer) => void;
  onClose: () => void;
  onError: (e: UserError) => void;
}

type Selected =
  { kind: "group"; name: string } | { kind: "server"; id: string } | undefined;

type Dialog =
  | { kind: "newGroup" }
  | { kind: "renameGroup"; name: string }
  | { kind: "register"; group: string; edit?: RegisteredServer }
  | { kind: "transfer"; mode: "export" | "import"; group: string }
  | undefined;

/** 已註冊的伺服器（Ctrl+Alt+G）：依案場把連線分群組；雙擊連線。 */
export function RegisteredServers({ onConnect, onClose, onError }: Props) {
  const { t } = useI18n();
  const [tree, setTree] = useState<{
    groups: string[];
    servers: RegisteredServer[];
  }>({ groups: [], servers: [] });
  // 等待復原中的刪除：畫面先隱藏，5 秒後才真正刪除
  const [hiddenGroups, setHiddenGroups] = useState<Set<string>>(new Set());
  const [hiddenServers, setHiddenServers] = useState<Set<string>>(new Set());
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<Selected>();
  const [menu, setMenu] = useState<{
    x: number;
    y: number;
    items: MenuItem[];
  }>();
  const [dialog, setDialog] = useState<Dialog>();

  const reload = useCallback(() => {
    RegisteredService.Tree()
      .then((tr) =>
        setTree({ groups: tr.groups ?? [], servers: tr.servers ?? [] }),
      )
      .catch((e: unknown) => onError(toUserError(e)));
  }, [onError]);

  useEffect(() => reload(), [reload]);

  const run = (p: Promise<unknown>) =>
    p.then(reload).catch((e: unknown) => {
      onError(toUserError(e));
      reload();
    });

  const deleteGroup = (name: string) => {
    setHiddenGroups((s) => new Set(s).add(name));
    deferDestructive(
      t("registered.groupDeleted", { name }),
      () => run(RegisteredService.DeleteGroup(name)),
      () =>
        setHiddenGroups((s) => {
          const n = new Set(s);
          n.delete(name);
          return n;
        }),
    );
  };
  const unregister = (s: RegisteredServer) => {
    setHiddenServers((h) => new Set(h).add(s.id));
    deferDestructive(
      t("registered.serverDeleted", { name: s.name }),
      () => run(RegisteredService.Unregister(s.id)),
      () =>
        setHiddenServers((h) => {
          const n = new Set(h);
          n.delete(s.id);
          return n;
        }),
    );
  };

  const groups = tree.groups.filter((g) => !hiddenGroups.has(g));
  const servers = tree.servers.filter(
    (s) => !hiddenServers.has(s.id) && !hiddenGroups.has(s.group),
  );
  const ungrouped = servers.filter((s) => !s.group);

  // 工作 › 匯出／匯入（同 SSMS 已註冊的伺服器）
  const tasks = (group: string): MenuItem => ({
    label: t("term.tasks"),
    items: [
      {
        label: t("registered.export"),
        onClick: () => setDialog({ kind: "transfer", mode: "export", group }),
      },
      {
        label: t("registered.import"),
        onClick: () => setDialog({ kind: "transfer", mode: "import", group }),
      },
    ],
  });
  const rootMenu = (): MenuItem[] => [
    {
      label: t("registered.newGroup"),
      onClick: () => setDialog({ kind: "newGroup" }),
    },
    {
      label: t("registered.newRegistration"),
      onClick: () => setDialog({ kind: "register", group: "" }),
    },
    SEPARATOR,
    tasks(""),
    SEPARATOR,
    { label: t("explorer.refresh"), onClick: reload },
  ];
  const groupMenu = (name: string): MenuItem[] => [
    {
      label: t("registered.newRegistration"),
      onClick: () => setDialog({ kind: "register", group: name }),
    },
    {
      label: t("registered.newGroup"),
      onClick: () => setDialog({ kind: "newGroup" }),
    },
    SEPARATOR,
    tasks(name),
    SEPARATOR,
    {
      label: t("registered.rename"),
      onClick: () => setDialog({ kind: "renameGroup", name }),
    },
    { label: t("registered.delete"), onClick: () => deleteGroup(name) },
  ];
  const serverMenu = (s: RegisteredServer): MenuItem[] => [
    { label: t("term.newQuery"), onClick: () => onConnect(s) },
    SEPARATOR,
    {
      label: t("registered.moveTo"),
      items: [
        {
          label: t("registered.topLevel"),
          disabled: !s.group,
          onClick: () =>
            void run(RegisteredService.Register({ ...s, group: "" })),
        },
        ...groups.map((g) => ({
          label: g,
          disabled: g === s.group,
          onClick: () =>
            void run(RegisteredService.Register({ ...s, group: g })),
        })),
      ],
    },
    { label: t("registered.delete"), onClick: () => unregister(s) },
    SEPARATOR,
    {
      label: t("term.properties"),
      onClick: () => setDialog({ kind: "register", group: s.group, edit: s }),
    },
  ];

  const serverRow = (s: RegisteredServer, depth: number) => {
    const isSel = selected?.kind === "server" && selected.id === s.id;
    return (
      <div
        key={s.id}
        role="treeitem"
        aria-selected={isSel}
        className={`flex cursor-default items-center whitespace-nowrap pr-2 ${isSel ? "bg-selection" : "hover:bg-surface-alt"}`}
        style={{ height: ROW, paddingLeft: 4 + depth * 16 + 16 }}
        title={s.user ? `${s.server} (${s.user})` : s.server}
        onMouseDown={() => setSelected({ kind: "server", id: s.id })}
        onDoubleClick={() => onConnect(s)}
        onContextMenu={(e) => {
          e.preventDefault();
          e.stopPropagation();
          setSelected({ kind: "server", id: s.id });
          setMenu({ x: e.clientX, y: e.clientY, items: serverMenu(s) });
        }}
      >
        <span
          className="mr-1 inline-flex w-4 shrink-0 justify-center"
          aria-hidden
        >
          <Icon name="server" />
        </span>
        <span
          className="truncate"
          style={s.color ? { borderBottom: `2px solid ${s.color}` } : undefined}
        >
          {s.name}
        </span>
      </div>
    );
  };

  return (
    <div
      className="flex h-full min-w-0 flex-col bg-surface"
      data-keymap-context="registered"
    >
      <div className="flex h-7 shrink-0 items-center border-b border-border bg-chrome px-2 font-semibold">
        <span className="flex-1">{t("term.registeredServers")}</span>
        <button
          className="px-1 font-normal text-fg-muted hover:text-fg"
          title={t("dialog.close")}
          aria-label={t("dialog.close")}
          onClick={onClose}
        >
          ×
        </button>
      </div>
      <div
        role="tree"
        tabIndex={0}
        aria-label={t("term.registeredServers")}
        className="min-h-0 flex-1 overflow-auto outline-none"
        onContextMenu={(e) => {
          e.preventDefault();
          setMenu({ x: e.clientX, y: e.clientY, items: rootMenu() });
        }}
      >
        {groups.length === 0 && servers.length === 0 ? (
          <div className="p-2 text-fg-muted">{t("registered.empty")}</div>
        ) : null}
        {groups.map((g) => {
          const open = !collapsed.has(g);
          const isSel = selected?.kind === "group" && selected.name === g;
          const toggle = () =>
            setCollapsed((c) => {
              const n = new Set(c);
              if (n.has(g)) n.delete(g);
              else n.add(g);
              return n;
            });
          return (
            <div key={`g:${g}`}>
              <div
                role="treeitem"
                aria-expanded={open}
                aria-selected={isSel}
                className={`flex cursor-default items-center whitespace-nowrap pr-2 ${isSel ? "bg-selection" : "hover:bg-surface-alt"}`}
                style={{ height: ROW, paddingLeft: 4 }}
                onMouseDown={() => setSelected({ kind: "group", name: g })}
                onDoubleClick={toggle}
                onContextMenu={(e) => {
                  e.preventDefault();
                  e.stopPropagation();
                  setSelected({ kind: "group", name: g });
                  setMenu({ x: e.clientX, y: e.clientY, items: groupMenu(g) });
                }}
              >
                <span
                  className="inline-block w-4 shrink-0 text-center text-fg-muted"
                  onMouseDown={(e) => {
                    e.stopPropagation();
                    toggle();
                  }}
                >
                  {open ? "▾" : "▸"}
                </span>
                <span
                  className="mr-1 inline-flex w-4 shrink-0 justify-center"
                  aria-hidden
                >
                  <Icon name="folder" />
                </span>
                <span className="truncate">{g}</span>
              </div>
              {open
                ? servers
                    .filter((s) => s.group === g)
                    .map((s) => serverRow(s, 1))
                : null}
            </div>
          );
        })}
        {ungrouped.map((s) => serverRow(s, 0))}
      </div>
      {menu ? (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          items={menu.items}
          onClose={() => setMenu(undefined)}
        />
      ) : null}
      {dialog?.kind === "newGroup" ? (
        <NameDialog
          title={t("registered.newGroup").replace("...", "")}
          label={t("registered.groupName")}
          onOk={(name) =>
            RegisteredService.AddGroup(name).then(
              () => (setDialog(undefined), reload()),
            )
          }
          onCancel={() => setDialog(undefined)}
        />
      ) : null}
      {dialog?.kind === "renameGroup" ? (
        <NameDialog
          title={t("registered.rename")}
          label={t("registered.groupName")}
          initial={dialog.name}
          onOk={(name) =>
            RegisteredService.RenameGroup(dialog.name, name).then(
              () => (setDialog(undefined), reload()),
            )
          }
          onCancel={() => setDialog(undefined)}
        />
      ) : null}
      {dialog?.kind === "transfer" ? (
        <TransferDialog
          mode={dialog.mode}
          group={dialog.group}
          groups={groups}
          onDone={() => {
            setDialog(undefined);
            reload();
          }}
          onCancel={() => setDialog(undefined)}
        />
      ) : null}
      {dialog?.kind === "register" ? (
        <RegisterDialog
          groups={groups}
          group={dialog.group}
          edit={dialog.edit}
          onDone={() => {
            setDialog(undefined);
            reload();
          }}
          onCancel={() => setDialog(undefined)}
        />
      ) : null}
    </div>
  );
}
