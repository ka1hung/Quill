/** 右鍵選單項目（與元件分開，讓選單內容可在單元測試中組出來）。 */
export interface MenuItem {
  label: string;
  onClick?: () => void;
  items?: MenuItem[];
  disabled?: boolean;
  shortcut?: string;
}

/** 分隔線 */
export const SEPARATOR: MenuItem = { label: "-" };
