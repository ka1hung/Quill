/**
 * 範本總管（Ctrl+Alt+T）的內建範本。參數寫成 `<名稱, 類型, 預設值>`，
 * 開啟後按 Ctrl+Shift+M「指定範本參數的值」一次填入。
 */
export interface Template {
  name: { zh: string; en: string };
  text: string;
}

export interface TemplateFolder {
  name: { zh: string; en: string };
  items: Template[];
}

export type TemplateDialect = "mssql" | "sqlite";

const mssql: TemplateFolder[] = [
  {
    name: { zh: "資料庫", en: "Database" },
    items: [
      {
        name: { zh: "建立資料庫", en: "Create Database" },
        text: `-- 建立資料庫
USE master
GO

IF DB_ID(N'<Database_Name, sysname, Database_Name>') IS NULL
    CREATE DATABASE [<Database_Name, sysname, Database_Name>]
GO
`,
      },
      {
        name: { zh: "卸除資料庫", en: "Drop Database" },
        text: `-- 卸除資料庫（無法復原，請先確認已備份）
USE master
GO

IF DB_ID(N'<Database_Name, sysname, Database_Name>') IS NOT NULL
BEGIN
    ALTER DATABASE [<Database_Name, sysname, Database_Name>] SET SINGLE_USER WITH ROLLBACK IMMEDIATE
    DROP DATABASE [<Database_Name, sysname, Database_Name>]
END
GO
`,
      },
    ],
  },
  {
    name: { zh: "資料表", en: "Table" },
    items: [
      {
        name: { zh: "建立資料表", en: "Create Table" },
        text: `-- 建立資料表
CREATE TABLE [<schema_name, sysname, dbo>].[<table_name, sysname, table_name>]
(
    [<column1_name, sysname, id>] <column1_datatype, , int> IDENTITY(1,1) NOT NULL,
    [<column2_name, sysname, name>] <column2_datatype, , nvarchar(50)> <column2_nullability, , NULL>,
    CONSTRAINT [PK_<table_name, sysname, table_name>] PRIMARY KEY ([<column1_name, sysname, id>])
)
GO
`,
      },
      {
        name: { zh: "加入資料行", en: "Add Column" },
        text: `-- 加入資料行
ALTER TABLE [<schema_name, sysname, dbo>].[<table_name, sysname, table_name>]
    ADD [<new_column_name, sysname, column_name>] <new_column_datatype, , int> <new_column_nullability, , NULL>
GO
`,
      },
      {
        name: { zh: "卸除資料表", en: "Drop Table" },
        text: `-- 卸除資料表（無法復原）
IF OBJECT_ID(N'[<schema_name, sysname, dbo>].[<table_name, sysname, table_name>]', N'U') IS NOT NULL
    DROP TABLE [<schema_name, sysname, dbo>].[<table_name, sysname, table_name>]
GO
`,
      },
    ],
  },
  {
    name: { zh: "檢視", en: "View" },
    items: [
      {
        name: { zh: "建立檢視", en: "Create View" },
        text: `-- 建立檢視
CREATE OR ALTER VIEW [<schema_name, sysname, dbo>].[<view_name, sysname, view_name>]
AS
SELECT <select_list, , *>
FROM [<schema_name, sysname, dbo>].[<source_table, sysname, table_name>]
GO
`,
      },
    ],
  },
  {
    name: { zh: "預存程序", en: "Stored Procedure" },
    items: [
      {
        name: { zh: "建立預存程序", en: "Create Procedure" },
        text: `-- 建立預存程序
CREATE OR ALTER PROCEDURE [<schema_name, sysname, dbo>].[<procedure_name, sysname, procedure_name>]
    @<param1, sysname, p1> <param1_datatype, , int> = <param1_default, , 0>,
    @<param2, sysname, p2> <param2_datatype, , int> = <param2_default, , 0>
AS
BEGIN
    SET NOCOUNT ON;

    SELECT @<param1, sysname, p1>, @<param2, sysname, p2>
END
GO
`,
      },
      {
        name: { zh: "執行預存程序", en: "Execute Procedure" },
        text: `-- 執行預存程序
EXEC [<schema_name, sysname, dbo>].[<procedure_name, sysname, procedure_name>]
    @<param1, sysname, p1> = <param1_value, , 0>
GO
`,
      },
    ],
  },
  {
    name: { zh: "函數", en: "Function" },
    items: [
      {
        name: { zh: "建立純量值函數", en: "Create Scalar-valued Function" },
        text: `-- 建立純量值函數
CREATE OR ALTER FUNCTION [<schema_name, sysname, dbo>].[<function_name, sysname, function_name>]
(
    @<param1, sysname, p1> <param1_datatype, , int>
)
RETURNS <return_datatype, , int>
AS
BEGIN
    RETURN @<param1, sysname, p1>
END
GO
`,
      },
      {
        name: {
          zh: "建立內嵌資料表值函數",
          en: "Create Inline Table-valued Function",
        },
        text: `-- 建立內嵌資料表值函數
CREATE OR ALTER FUNCTION [<schema_name, sysname, dbo>].[<function_name, sysname, function_name>]
(
    @<param1, sysname, p1> <param1_datatype, , int>
)
RETURNS TABLE
AS
RETURN
(
    SELECT <select_list, , *>
    FROM [<schema_name, sysname, dbo>].[<source_table, sysname, table_name>]
    WHERE <filter_column, sysname, id> = @<param1, sysname, p1>
)
GO
`,
      },
    ],
  },
  {
    name: { zh: "索引", en: "Index" },
    items: [
      {
        name: { zh: "建立索引", en: "Create Index" },
        text: `-- 建立非叢集索引
CREATE NONCLUSTERED INDEX [<index_name, sysname, IX_table_column>]
    ON [<schema_name, sysname, dbo>].[<table_name, sysname, table_name>] ([<column_name, sysname, column_name>])
GO
`,
      },
      {
        name: { zh: "卸除索引", en: "Drop Index" },
        text: `-- 卸除索引
DROP INDEX IF EXISTS [<index_name, sysname, IX_table_column>]
    ON [<schema_name, sysname, dbo>].[<table_name, sysname, table_name>]
GO
`,
      },
    ],
  },
  {
    name: { zh: "觸發程序", en: "Trigger" },
    items: [
      {
        name: { zh: "建立 DML 觸發程序", en: "Create DML Trigger" },
        text: `-- 建立 DML 觸發程序
CREATE OR ALTER TRIGGER [<schema_name, sysname, dbo>].[<trigger_name, sysname, trigger_name>]
ON [<schema_name, sysname, dbo>].[<table_name, sysname, table_name>]
AFTER <data_modification_statements, , INSERT, UPDATE>
AS
BEGIN
    SET NOCOUNT ON;
    -- inserted／deleted 為異動前後的資料列
END
GO
`,
      },
    ],
  },
  {
    name: { zh: "備份", en: "Backup" },
    items: [
      {
        name: { zh: "完整備份資料庫", en: "Backup Database" },
        text: `-- 完整備份資料庫（路徑是「伺服器上」的路徑）
BACKUP DATABASE [<Database_Name, sysname, Database_Name>]
TO DISK = N'<backup_file, nvarchar(4000), C:\\Backup\\Database_Name.bak>'
WITH COPY_ONLY, INIT, STATS = 10
GO
`,
      },
    ],
  },
];

const sqlite: TemplateFolder[] = [
  {
    name: { zh: "資料表", en: "Table" },
    items: [
      {
        name: { zh: "建立資料表", en: "Create Table" },
        text: `-- 建立資料表
CREATE TABLE IF NOT EXISTS "<table_name, text, table_name>"
(
    "<column1_name, text, id>" INTEGER PRIMARY KEY,
    "<column2_name, text, name>" <column2_datatype, , TEXT> <column2_nullability, , NULL>
);
`,
      },
      {
        name: { zh: "加入資料行", en: "Add Column" },
        text: `-- 加入資料行
ALTER TABLE "<table_name, text, table_name>" ADD COLUMN "<new_column_name, text, column_name>" <new_column_datatype, , TEXT>;
`,
      },
      {
        name: { zh: "卸除資料表", en: "Drop Table" },
        text: `-- 卸除資料表（無法復原）
DROP TABLE IF EXISTS "<table_name, text, table_name>";
`,
      },
    ],
  },
  {
    name: { zh: "檢視", en: "View" },
    items: [
      {
        name: { zh: "建立檢視", en: "Create View" },
        text: `-- 建立檢視
CREATE VIEW IF NOT EXISTS "<view_name, text, view_name>" AS
SELECT <select_list, , *>
FROM "<source_table, text, table_name>";
`,
      },
    ],
  },
  {
    name: { zh: "索引", en: "Index" },
    items: [
      {
        name: { zh: "建立索引", en: "Create Index" },
        text: `-- 建立索引
CREATE INDEX IF NOT EXISTS "<index_name, text, ix_table_column>"
    ON "<table_name, text, table_name>" ("<column_name, text, column_name>");
`,
      },
    ],
  },
  {
    name: { zh: "觸發程序", en: "Trigger" },
    items: [
      {
        name: { zh: "建立觸發程序", en: "Create Trigger" },
        text: `-- 建立觸發程序（NEW／OLD 為異動前後的資料列）
CREATE TRIGGER IF NOT EXISTS "<trigger_name, text, trigger_name>"
AFTER <event, , INSERT> ON "<table_name, text, table_name>"
BEGIN
    SELECT 1;
END;
`,
      },
    ],
  },
  {
    name: { zh: "資料庫", en: "Database" },
    items: [
      {
        name: { zh: "附加資料庫", en: "Attach Database" },
        text: `-- 附加另一個 SQLite 檔案
ATTACH DATABASE '<file_path, text, other.db>' AS "<schema_name, text, other>";
`,
      },
      {
        name: { zh: "備份到檔案", en: "Backup to File" },
        text: `-- 把整個資料庫備份到新檔案（檔案不可已存在）
VACUUM INTO '<backup_file, text, backup.db>';
`,
      },
    ],
  },
];

export const TEMPLATES: Record<TemplateDialect, TemplateFolder[]> = {
  mssql,
  sqlite,
};
