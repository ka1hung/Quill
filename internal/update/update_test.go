package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v1.2.10", "v1.2.9", true},
		{"v1.2.9", "v1.2.10", false},
		{"v2.0.0", "v1.9.9", true},
		{"v1.0.0", "v1.0.0", false},
		{"v1.0.0", "v1.0.0-beta.1", true},
		{"v1.0.0-beta.2", "v1.0.0-beta.1", true},
		{"1.1", "v1.0.5", true},
		{"garbage", "v1.0.0", false},
		{"v1.0.1", "dev", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestCheck(t *testing.T) {
	var ua, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua, path = r.Header.Get("User-Agent"), r.URL.Path
		switch r.URL.Path {
		case "/repos/acme/quill/releases/latest":
			w.Write([]byte(`{"tag_name":"v1.3.0","html_url":"https://github.com/acme/quill/releases/tag/v1.3.0","body":"- 修正","published_at":"2026-12-01T00:00:00Z"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldBase, oldVer, oldRepo := apiBase, Version, Repo
	defer func() { apiBase, Version, Repo = oldBase, oldVer, oldRepo }()
	apiBase = srv.URL
	ctx := context.Background()

	// 開發版本不查詢
	Version, Repo = "dev", "acme/quill"
	if info, err := Check(ctx); err != nil || info.Enabled || path != "" {
		t.Fatalf("dev build = %+v %v (requested %q)", info, err, path)
	}

	Version = "v1.2.0"
	info, err := Check(ctx)
	if err != nil || !info.Enabled || !info.Available || info.Latest != "v1.3.0" || info.Notes != "- 修正" {
		t.Fatalf("check = %+v %v", info, err)
	}
	if ua != "Quill-update-check" {
		t.Errorf("user agent = %q", ua)
	}

	Version = "v1.3.0"
	if info, _ := Check(ctx); info.Available {
		t.Errorf("same version reported as update: %+v", info)
	}

	// 還沒有發行版本
	Repo = "acme/none"
	if info, err := Check(ctx); err != nil || info.Available {
		t.Errorf("no releases = %+v %v", info, err)
	}
}
