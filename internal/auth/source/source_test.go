package source

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
)

func TestImportGeminiCLIRejectsGoogleAccountsJSON(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "google_accounts.json")
	if err := os.WriteFile(p, []byte(`{"active":"placeholder"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cand := range []string{
		p,
		filepath.Join(dir, "GOOGLE_ACCOUNTS.JSON"),
		filepath.Join(dir, "google_accounts.json."),
	} {
		if _, err := ImportGeminiCLIFile(cand, "test"); err == nil || !strings.Contains(err.Error(), "google_accounts.json") {
			t.Fatalf("应拒绝 %q，实际 err=%v", cand, err)
		}
	}
	linkPath := filepath.Join(dir, "alias_creds.json")
	if err := os.Link(p, linkPath); err == nil {
		if _, err := ImportGeminiCLIFile(linkPath, "test"); err == nil || !strings.Contains(err.Error(), "google_accounts.json") {
			t.Fatalf("应拒绝硬链接指向 google_accounts.json，实际 err=%v", err)
		}
	}
}

func TestImportGeminiCLIFileValid(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "oauth_creds.json")
	body := `{"access_token":"tok-a","refresh_token":"tok-r","token_type":"Bearer","scope":"openid https://www.googleapis.com/auth/gemini","expiry_date":1893456000000}`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	mat, err := ImportGeminiCLIFile(p, "hjbc")
	if err != nil {
		t.Fatalf("ImportGeminiCLIFile 失败: %v", err)
	}
	if mat.Source != material.SourceGeminiCLI || mat.AccountRef != "hjbc" || mat.AccessToken != "tok-a" || mat.RefreshToken != "tok-r" {
		t.Fatalf("导入结果字段异常: %s", mat.String())
	}
	if mat.Metadata().ScopeDigest == "" {
		t.Fatalf("ScopeDigest 不应为空")
	}
}

func TestLoadOAuthConfigRequiresEnv(t *testing.T) {
	t.Setenv("MGD_OAUTH_CLIENT_ID", "")
	if _, err := LoadOAuthConfigFromEnv(); err == nil {
		t.Fatalf("缺少 MGD_OAUTH_CLIENT_ID 时应报错")
	}
}

func TestDiscoverMatchesM00(t *testing.T) {
	caps := Discover()
	got := make(map[material.SourceKind]Status)
	for _, c := range caps {
		got[c.Source] = c.Status
	}
	if got[material.SourceOfficialApp] != StatusUnsupported || got[material.SourceCockpit] != StatusUnsupported {
		t.Fatalf("official-app 和 cockpit 应为 unsupported: %+v", got)
	}
	if got[material.SourceGeminiCLI] != StatusUnknown || got[material.SourceBrowserOAuth] != StatusUnknown {
		t.Fatalf("gemini-cli 和 browser-oauth 应为 unknown: %+v", got)
	}
}

func TestExchangeTokenRetriesTransientEOF(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			hj, ok := w.(http.Hijacker)
			if !ok {
				http.Error(w, "hijack unsupported", http.StatusInternalServerError)
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				http.Error(w, "hijack failed", http.StatusInternalServerError)
				return
			}
			_ = conn.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"access","expires_in":60}`)
	}))
	defer srv.Close()

	cfg := OAuthConfig{ClientID: "test-client", TokenURL: srv.URL, HTTPClient: srv.Client()}
	got, err := exchangeToken(context.Background(), cfg, url.Values{"code": {"test-code"}}, "test", "scope", "test:")
	if err != nil {
		t.Fatalf("瞬断后应成功重试: %v", err)
	}
	if got.AccessToken != "access" || calls.Load() != 2 {
		t.Fatalf("重试结果异常: got=%+v calls=%d", got, calls.Load())
	}
}

func TestExchangeTokenDoesNotRetryClientError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "invalid", http.StatusBadRequest)
	}))
	defer srv.Close()

	cfg := OAuthConfig{ClientID: "test-client", TokenURL: srv.URL, HTTPClient: srv.Client()}
	_, err := exchangeToken(context.Background(), cfg, url.Values{"code": {"test-code"}}, "test", "scope", "test:")
	if err == nil || !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("4xx 应直接返回: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("4xx 不应重试: calls=%d", calls.Load())
	}
}

func TestExchangeTokenRetryRespectsCancellation(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "temporary", http.StatusBadGateway)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	cfg := OAuthConfig{ClientID: "test-client", TokenURL: srv.URL, HTTPClient: srv.Client()}
	_, err := exchangeToken(ctx, cfg, url.Values{"code": {"test-code"}}, "test", "scope", "test:")
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("重试退避应尊重取消: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("取消后不应发起第二次请求: calls=%d", calls.Load())
	}
}
