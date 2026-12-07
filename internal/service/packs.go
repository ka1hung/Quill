package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"quill/internal/driver"
	"quill/internal/store"
)

// PackParam 是查詢包查詢的一個參數（使用者填的欄位）。
type PackParam struct {
	Name     string `json:"name"`  // SQL 中的 @名稱（不含 @）
	Label    string `json:"label"` // 表單上顯示的文字
	Type     string `json:"type"`  // string、number、date、datetime、bool
	Required bool   `json:"required,omitempty"`
	// Default 是預設值；date 可用 today、datetime 可用 now。
	Default string `json:"default,omitempty"`
}

// PackQuery 是查詢包中的一個查詢按鈕。
type PackQuery struct {
	ID     string      `json:"id"`
	Title  string      `json:"title"`
	Params []PackParam `json:"params,omitempty"`
	SQL    string      `json:"sql"`
	// Columns 是結果欄位的中文名稱（欄名 → 顯示名稱）。
	Columns map[string]string `json:"columns,omitempty"`
}

// Pack 是一個查詢包（通常一個系統一包，例如「VAM 常用查詢」）。
type Pack struct {
	Name    string      `json:"name"`
	Driver  string      `json:"driver"` // mssql 或 sqlite
	Queries []PackQuery `json:"queries"`
}

var (
	paramName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	paramType = map[string]bool{"": true, "string": true, "number": true, "date": true, "datetime": true, "bool": true}
)

// maxPackSize 是查詢包檔案大小上限（避免誤選大型檔案）。
const maxPackSize = 4 << 20

func packErr(format string, args ...any) error {
	return driver.NewError(driver.CodeQuery, "查詢包格式不正確："+fmt.Sprintf(format, args...),
		"請對照查詢包格式（附錄 B）修正後再載入。", nil)
}

// ParsePack 解析並檢查查詢包 JSON。
func ParsePack(data []byte) (Pack, error) {
	var p Pack
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Pack{}, driver.NewError(driver.CodeQuery, "查詢包格式不正確：不是有效的 JSON。",
			"請對照查詢包格式（附錄 B）修正後再載入。", err)
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return Pack{}, packErr("缺少 name（查詢包名稱）。")
	}
	if p.Driver != "mssql" && p.Driver != "sqlite" {
		return Pack{}, packErr("driver 必須是 mssql 或 sqlite。")
	}
	if len(p.Queries) == 0 {
		return Pack{}, packErr("沒有任何查詢（queries）。")
	}
	ids := map[string]bool{}
	for i, q := range p.Queries {
		where := fmt.Sprintf("第 %d 個查詢", i+1)
		if q.ID == "" || ids[q.ID] {
			return Pack{}, packErr("%s的 id 空白或重複。", where)
		}
		ids[q.ID] = true
		if strings.TrimSpace(q.Title) == "" {
			return Pack{}, packErr("%s缺少 title。", where)
		}
		if strings.TrimSpace(q.SQL) == "" {
			return Pack{}, packErr("%s（%s）缺少 sql。", where, q.Title)
		}
		names := map[string]bool{}
		for _, prm := range q.Params {
			if !paramName.MatchString(prm.Name) || names[strings.ToLower(prm.Name)] {
				return Pack{}, packErr("%s（%s）的參數名稱 %q 不合法或重複。", where, q.Title, prm.Name)
			}
			names[strings.ToLower(prm.Name)] = true
			if !paramType[prm.Type] {
				return Pack{}, packErr("%s（%s）的參數 %s 類型 %q 不支援（string、number、date、datetime、bool）。", where, q.Title, prm.Name, prm.Type)
			}
			if !strings.Contains(strings.ToLower(q.SQL), "@"+strings.ToLower(prm.Name)) {
				return Pack{}, packErr("%s（%s）的參數 @%s 沒有出現在 sql 中。", where, q.Title, prm.Name)
			}
		}
	}
	return p, nil
}

// PackService 管理查詢包（查詢按鈕）。
type PackService struct {
	store *store.Store
}

// NewPackService 建立服務。
func NewPackService(st *store.Store) *PackService { return &PackService{store: st} }

// List 回傳所有已載入的查詢包。損毀的內容略過。
func (s *PackService) List(ctx context.Context) ([]Pack, error) {
	bodies, err := s.store.PackBodies(ctx)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	out := []Pack{}
	for _, b := range bodies {
		if p, err := ParsePack([]byte(b)); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// Import 從檔案載入查詢包；同名的查詢包會被取代。
func (s *PackService) Import(ctx context.Context, path string) (Pack, error) {
	f, err := os.Open(path)
	if err != nil {
		return Pack{}, driver.NewError(driver.CodeQuery, "無法開啟查詢包檔案。", "", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPackSize+1))
	if err != nil {
		return Pack{}, driver.NewError(driver.CodeQuery, "無法讀取查詢包檔案。", "", err)
	}
	if len(data) > maxPackSize {
		return Pack{}, packErr("檔案超過 4 MB。")
	}
	return s.ImportJSON(ctx, string(data))
}

// ImportJSON 以 JSON 內容載入查詢包（也用於「復原」移除）。
func (s *PackService) ImportJSON(ctx context.Context, body string) (Pack, error) {
	p, err := ParsePack([]byte(strings.TrimPrefix(body, "\uFEFF")))
	if err != nil {
		return Pack{}, err
	}
	if err := s.store.PutPack(ctx, p.Name, strings.TrimPrefix(body, "\uFEFF")); err != nil {
		return Pack{}, driver.AsUserError(err)
	}
	return p, nil
}

// Export 回傳查詢包的 JSON（移除前保留，供復原）。
func (s *PackService) Export(ctx context.Context, name string) (string, error) {
	bodies, err := s.store.PackBodies(ctx)
	if err != nil {
		return "", driver.AsUserError(err)
	}
	for _, b := range bodies {
		if p, err := ParsePack([]byte(b)); err == nil && p.Name == name {
			return b, nil
		}
	}
	return "", driver.NewError(driver.CodeQuery, "找不到這個查詢包。", "", nil)
}

// Remove 移除查詢包。
func (s *PackService) Remove(ctx context.Context, name string) error {
	if err := s.store.DeletePack(ctx, name); err != nil {
		return driver.AsUserError(err)
	}
	return nil
}
