package driver

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

var (
	mu      sync.RWMutex
	drivers = map[string]Driver{}
)

// Register 登記一個 driver。重複名稱會 panic（屬程式錯誤）。
func Register(d Driver) {
	mu.Lock()
	defer mu.Unlock()
	name := d.Name()
	if _, dup := drivers[name]; dup {
		panic("driver: Register called twice for " + name)
	}
	drivers[name] = d
}

// Names 回傳已登記的 driver 名稱（排序）。
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(drivers))
	for n := range drivers {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Open 依 cfg.Driver 找到 driver 並開啟連線。上層服務只透過此函式取得 Session。
func Open(ctx context.Context, cfg ConnConfig) (Session, error) {
	mu.RLock()
	d, ok := drivers[cfg.Driver]
	mu.RUnlock()
	if !ok {
		return nil, NewError(CodeUnknownDriver, "不支援的伺服器類型。", "", fmt.Errorf("unknown driver %q", cfg.Driver))
	}
	return d.Open(ctx, cfg)
}
