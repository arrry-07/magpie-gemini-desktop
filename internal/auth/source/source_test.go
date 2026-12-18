package source

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
