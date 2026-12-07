// Package update 向 GitHub Releases 查詢是否有新版本（只查詢、不自動下載安裝）。
//
// 版本與 repo 由發行建置以 -ldflags 寫入（見 release.yml）：
//
//	-X quill/internal/update.Version=v1.2.0 -X quill/internal/update.Repo=owner/quill
//
// 本機開發建置沒有這兩個值，不會查詢。
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var (
	// Version 是目前的版本（發行建置寫入 tag，例如 v1.2.0）；空白或 dev 表示開發版本。
	Version = "dev"
	// Repo 是發行版本所在的 GitHub repo（owner/name）。
	Repo = ""
)

// apiBase 是 GitHub API 位址（測試時替換）。
var apiBase = "https://api.github.com"

// Info 是檢查的結果。
type Info struct {
	Enabled   bool   `json:"enabled"`   // false：開發版本或未設定 repo，不檢查
	Current   string `json:"current"`   // 目前版本
	Latest    string `json:"latest"`    // 最新發行版本的 tag
	Available bool   `json:"available"` // 有比目前新的版本
	URL       string `json:"url"`       // 發行頁面
	Notes     string `json:"notes"`     // 發行說明（Markdown 原文）
	Published string `json:"published"` // 發行時間（RFC 3339）
}

// Enabled 表示這個建置可以檢查更新。
func Enabled() bool {
	return Repo != "" && Version != "" && Version != "dev" && strings.Count(Repo, "/") == 1
}

// Check 查詢最新的正式發行版本（不含草稿與預先發行）。只送出必要的請求，不帶任何使用者資料。
func Check(ctx context.Context) (Info, error) {
	info := Info{Enabled: Enabled(), Current: Version}
	if !info.Enabled {
		return info, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Quill-update-check")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return info, nil // 還沒有任何發行版本
	}
	if resp.StatusCode != http.StatusOK {
		return info, fmt.Errorf("GitHub API: %s", resp.Status)
	}
	var rel struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		Body        string `json:"body"`
		PublishedAt string `json:"published_at"`
		Draft       bool   `json:"draft"`
		Prerelease  bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return info, err
	}
	if rel.TagName == "" || rel.Draft || rel.Prerelease {
		return info, nil
	}
	if !strings.HasPrefix(rel.HTMLURL, "https://github.com/") {
		return info, errors.New("unexpected release URL")
	}
	info.Latest, info.URL, info.Notes, info.Published = rel.TagName, rel.HTMLURL, rel.Body, rel.PublishedAt
	info.Available = Newer(rel.TagName, Version)
	return info, nil
}

// Newer 判斷版本 a 是否比 b 新（v1.2.10 > v1.2.9；1.2.0 > 1.2.0-beta；無法解析時視為不新）。
func Newer(a, b string) bool {
	pa, preA, okA := parse(a)
	pb, preB, okB := parse(b)
	if !okA || !okB {
		return false
	}
	for i := range 3 {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	// 同版號：正式版比預先發行版新
	if preA == "" || preB == "" {
		return preA == "" && preB != ""
	}
	return preA > preB
}

func parse(v string) ([3]int, string, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v, pre, _ := strings.Cut(v, "-")
	v, _, _ = strings.Cut(v, "+")
	parts := strings.Split(v, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return out, "", false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, "", false
		}
		out[i] = n
	}
	return out, pre, true
}
