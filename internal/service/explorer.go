package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"path/filepath"
	"strings"
	"sync"

	"quill/internal/driver"
)

// EventExplorerServers 在物件總管的伺服器清單變動時送出。
const EventExplorerServers = "explorer:servers"

// ServerNode 是物件總管最上層的一個伺服器（或 SQLite 檔案）。
type ServerNode struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Driver   string `json:"driver"`
	Server   string `json:"server"` // MSSQL 伺服器名稱或 SQLite 檔案路徑
	User     string `json:"user,omitempty"`
	Color    string `json:"color,omitempty"`
	ReadOnly bool   `json:"readOnly"`
}

// ServersEvent 是 EventExplorerServers 的內容。
type ServersEvent struct {
	Servers []ServerNode `json:"servers"`
}

// ExplorerService 是物件總管：每個伺服器有自己的連線（同 SSMS，與查詢視窗分開），
// 第一次展開時才連線，之後重複使用。
type ExplorerService struct {
	emit  Emitter
	query *QueryService

	mu      sync.Mutex
	servers []*explorerServer
}

type explorerServer struct {
	node ServerNode
	cfg  driver.ConnConfig // 密碼只在記憶體中

	mu   sync.Mutex
	sess driver.Session
}

// NewExplorerService 建立服務，並讓查詢視窗連線成功時自動把伺服器加入物件總管。
func NewExplorerService(emit Emitter, q *QueryService) *ExplorerService {
	e := &ExplorerService{emit: emit, query: q}
	q.onConnected = e.add
	return e
}

func serverID(cfg driver.ConnConfig) string {
	key := strings.ToLower(strings.Join([]string{cfg.Driver, cfg.Server, cfg.FilePath, string(cfg.Auth), cfg.User}, "\x00"))
	sum := sha1.Sum([]byte(key))
	return hex.EncodeToString(sum[:8])
}

// add 加入（或更新）伺服器。已存在時更新連線設定（例如新密碼），不重複加入。
func (e *ExplorerService) add(cfg driver.ConnConfig, color string) {
	cfg.Database = "" // 物件總管連到預設資料庫，資料庫由樹狀結構選擇
	node := ServerNode{ID: serverID(cfg), Driver: cfg.Driver, Server: cfg.Server, User: cfg.User, Color: color, ReadOnly: cfg.ReadOnly}
	if node.User == "" && cfg.Auth == driver.AuthWindows {
		node.User = osUserName()
	}
	if cfg.FilePath != "" {
		node.Server = cfg.FilePath
		node.Label = filepath.Base(cfg.FilePath)
	} else {
		node.Label = cfg.Server
		if node.User != "" {
			node.Label += " (" + node.User + ")"
		}
	}

	e.mu.Lock()
	var found bool
	for _, s := range e.servers {
		if s.node.ID == node.ID {
			s.mu.Lock()
			s.node, s.cfg = node, cfg
			s.mu.Unlock()
			found = true
			break
		}
	}
	if !found {
		e.servers = append(e.servers, &explorerServer{node: node, cfg: cfg})
	}
	e.mu.Unlock()
	e.emitServers()
}

func (e *ExplorerService) emitServers() {
	if e.emit != nil {
		e.emit.Emit(EventExplorerServers, ServersEvent{Servers: e.Servers()})
	}
}

// Servers 回傳物件總管中的伺服器（依加入順序）。
func (e *ExplorerService) Servers() []ServerNode {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]ServerNode, len(e.servers))
	for i, s := range e.servers {
		s.mu.Lock()
		out[i] = s.node
		s.mu.Unlock()
	}
	return out
}

func (e *ExplorerService) server(id string) (*explorerServer, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.servers {
		if s.node.ID == id {
			return s, nil
		}
	}
	return nil, driver.NewError(driver.CodeQuery, "物件總管中已沒有這個伺服器。", "請重新連接。", nil)
}

// session 回傳伺服器的連線，第一次使用時才連線。
func (s *explorerServer) session(ctx context.Context) (driver.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess != nil {
		return s.sess, nil
	}
	sess, err := driver.Open(ctx, s.cfg)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	s.sess = sess
	return sess, nil
}

func (s *explorerServer) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess != nil {
		s.sess.Close()
		s.sess = nil
	}
}

// Children 列出節點的子節點。parent 為空（Kind 空白）表示伺服器本身。
func (e *ExplorerService) Children(ctx context.Context, serverID string, parent driver.ObjectRef) ([]driver.Object, error) {
	s, err := e.server(serverID)
	if err != nil {
		return nil, err
	}
	sess, err := s.session(ctx)
	if err != nil {
		return nil, err
	}
	objs, err := sess.ListObjects(ctx, parent)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	if objs == nil {
		objs = []driver.Object{}
	}
	return objs, nil
}

// Details 列出節點的子節點，並附資料列數與建立日期（物件總管詳細資料 F7）。
func (e *ExplorerService) Details(ctx context.Context, serverID string, parent driver.ObjectRef) ([]driver.Object, error) {
	s, err := e.server(serverID)
	if err != nil {
		return nil, err
	}
	sess, err := s.session(ctx)
	if err != nil {
		return nil, err
	}
	objs, err := sess.Details(ctx, parent)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	if objs == nil {
		objs = []driver.Object{}
	}
	return objs, nil
}

// Describe 讀取資料表或檢視的結構。
func (e *ExplorerService) Describe(ctx context.Context, serverID string, obj driver.ObjectRef) (*driver.TableInfo, error) {
	s, err := e.server(serverID)
	if err != nil {
		return nil, err
	}
	sess, err := s.session(ctx)
	if err != nil {
		return nil, err
	}
	info, err := sess.Describe(ctx, obj)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	return info, nil
}

// OpenQuery 為查詢視窗連到物件總管中的伺服器與資料庫（「新增查詢」、「選取前 1000 個資料列」等）。
func (e *ExplorerService) OpenQuery(ctx context.Context, serverID, windowID, database string) (ConnInfo, error) {
	s, err := e.server(serverID)
	if err != nil {
		return ConnInfo{}, err
	}
	s.mu.Lock()
	cfg, color := s.cfg, s.node.Color
	s.mu.Unlock()
	if database != "" {
		cfg.Database = database
	}
	return e.query.connect(ctx, windowID, cfg, color)
}

// Disconnect 中斷伺服器的連線並從物件總管移除。
func (e *ExplorerService) Disconnect(serverID string) {
	e.mu.Lock()
	var removed *explorerServer
	for i, s := range e.servers {
		if s.node.ID == serverID {
			removed = s
			e.servers = append(e.servers[:i], e.servers[i+1:]...)
			break
		}
	}
	e.mu.Unlock()
	if removed != nil {
		removed.close()
		e.emitServers()
	}
}

// ServiceShutdown 關閉所有物件總管連線（Wails 在程式結束時呼叫）。
func (e *ExplorerService) ServiceShutdown() error {
	e.mu.Lock()
	ss := e.servers
	e.servers = nil
	e.mu.Unlock()
	for _, s := range ss {
		s.close()
	}
	return nil
}

// Script 產生物件的指令碼（右鍵「編寫…的指令碼為」、「選取前 1000 個資料列」等）。
func (e *ExplorerService) Script(ctx context.Context, serverID string, obj driver.ObjectRef, kind driver.ScriptKind) (string, error) {
	sess, err := e.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	text, err := sess.Script(ctx, obj, kind)
	if err != nil {
		return "", driver.AsUserError(err)
	}
	return text, nil
}

// Parameters 回傳預存程序的參數（「執行預存程序」對話框）。
func (e *ExplorerService) Parameters(ctx context.Context, serverID string, obj driver.ObjectRef) ([]driver.Parameter, error) {
	sess, err := e.sessionFor(ctx, serverID)
	if err != nil {
		return nil, err
	}
	p, err := sess.Parameters(ctx, obj)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	return p, nil
}

// ApplyEdit 寫回「編輯前 200 個資料列」的一筆變更（參數化、交易、衝突偵測，唯讀連線一律拒絕）。
// 新增時回傳實際存入的列（欄位名稱 → 值）。
func (e *ExplorerService) ApplyEdit(ctx context.Context, serverID string, edit driver.RowEdit) (map[string]any, error) {
	sess, err := e.sessionFor(ctx, serverID)
	if err != nil {
		return nil, err
	}
	row, err := sess.ApplyEdit(ctx, edit)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	return row, nil
}

// EditScript 回傳變更的 SQL（暫存模式的預覽）。
func (e *ExplorerService) EditScript(ctx context.Context, serverID string, edits []driver.RowEdit) (string, error) {
	sess, err := e.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	lines := make([]string, len(edits))
	for i, ed := range edits {
		lines[i] = sess.EditScript(ed)
	}
	return strings.Join(lines, "\n"), nil
}

func (e *ExplorerService) sessionFor(ctx context.Context, serverID string) (driver.Session, error) {
	s, err := e.server(serverID)
	if err != nil {
		return nil, err
	}
	return s.session(ctx)
}
