// Source: KyongSik-Yoon/gemini-desktop-linux @ 4a1375b6b44108307463aed912dcf273b011d1d1
// Original path: internal/auth/oauth.go (PKCE & loopback flow only; ExtractCredentialsFromApp intentionally NOT ported)
// License: MIT (see THIRD_PARTY_NOTICES.md)
// Changes: Removed all binary secret scanning and plaintext disk writes; added explicit
// source adapters, zero built-in Google client secrets, and Windows browser launch.

package source

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
)

const (
	GoogleAuthURL  = "https://accounts.google.com/o/oauth2/auth"
	GoogleTokenURL = "https://oauth2.googleapis.com/token"
)

// ErrSourceUnavailable 表示该认证来源没有合规公开接口。
var ErrSourceUnavailable = errors.New("source_unavailable")

// Status 表示 M0 来源能力状态。
type Status string

const (
	StatusSupported   Status = "supported"
	StatusUnsupported Status = "unsupported"
	StatusUnknown     Status = "unknown"
)

// Capability 描述单类认证来源的只读能力摘要（不含任何秘密）。
type Capability struct {
	Source material.SourceKind `json:"source"`
	Status Status              `json:"status"`
	Note   string              `json:"note"`
}

// Discover 返回本机合规来源能力摘要，不扫描或读取任何凭据内容。
func Discover() []Capability {
	return []Capability{
		{
			Source: material.SourceOfficialApp,
			Status: StatusUnsupported,
			Note:   "官方 Windows Gemini 应用未发现公开第三方交接接口；禁止接管连接器管道或读取私有存储",
		},
		{
			Source: material.SourceCockpit,
			Status: StatusUnsupported,
			Note:   "Cockpit Tools 1.6.2 CLI 不包含 gemini/Windows Gemini 桌面端平台且无令牌导出接口",
		},
		{
			Source: material.SourceGeminiCLI,
			Status: StatusUnknown,
			Note:   "仅支持用户显式指定 OAuth JSON 文件导入；禁止把 google_accounts.json 当作令牌来源",
		},
		{
			Source: material.SourceBrowserOAuth,
			Status: StatusUnknown,
			Note:   "后备路径：仓库不内置 Google 客户端秘密，需用户提供 public-client 配置",
		},
	}
}

// UnavailableSourceError 返回清晰的 source_unavailable 错误。
func UnavailableSourceError(kind material.SourceKind, reason string) error {
	return fmt.Errorf("%w: %s (%s)", ErrSourceUnavailable, kind, reason)
}

// ImportGeminiCLIFile 仅从用户显式指定的 JSON 文件读取 Gemini CLI OAuth 凭据。
// 不自动扫描目录，拒绝 google_accounts.json，错误信息中绝不包含令牌内容。
func ImportGeminiCLIFile(path, accountRef string) (*material.Material, error) {
	cleaned := strings.TrimSpace(path)
	if cleaned == "" {
		return nil, errors.New("必须通过 --file 显式指定凭据文件路径")
	}
	rawBase := strings.ToLower(strings.TrimRight(filepath.Base(cleaned), ". "))
	if rawBase == "google_accounts.json" {
		return nil, errors.New("拒绝导入 google_accounts.json：它不是令牌来源")
	}
	f, err := os.Open(cleaned)
	if err != nil {
		return nil, fmt.Errorf("打开凭据文件失败: %w", err)
	}
	defer f.Close()
	if err := checkNotGoogleAccountsFile(cleaned, f); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, 1024*1024))
	if err != nil {
		return nil, fmt.Errorf("读取凭据文件失败: %w", err)
	}
	defer clear(data)

	var raw struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		Scope        string `json:"scope"`
		ExpiryDate   int64  `json:"expiry_date"`
		Expiry       string `json:"expiry"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, errors.New("凭据文件不是有效 JSON")
	}
	if strings.TrimSpace(raw.AccessToken) == "" && strings.TrimSpace(raw.RefreshToken) == "" {
		return nil, errors.New("凭据文件不包含 access_token 或 refresh_token")
	}
	var expiry time.Time
	if raw.ExpiryDate > 0 {
		expiry = time.UnixMilli(raw.ExpiryDate)
	} else if raw.Expiry != "" {
		if t, err := time.Parse(time.RFC3339, raw.Expiry); err == nil {
			expiry = t
		}
	}
	tokenType := strings.TrimSpace(raw.TokenType)
	if tokenType == "" {
		tokenType = "Bearer"
	}
	return &material.Material{
		Source:       material.SourceGeminiCLI,
		AccountRef:   strings.TrimSpace(accountRef),
		AccessToken:  strings.TrimSpace(raw.AccessToken),
		RefreshToken: strings.TrimSpace(raw.RefreshToken),
		TokenType:    tokenType,
		Expiry:       expiry,
		Scope:        strings.TrimSpace(raw.Scope),
		Provenance:   "explicit-file-import:" + time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// OAuthConfig 持有用户自备的 OAuth 客户端配置（仓库不内置任何客户端秘密）。
type OAuthConfig struct {
	ClientID     string
	ClientSecret string // public client + PKCE 可为空
	Scopes       []string
	AuthURL      string
	TokenURL     string
	HTTPClient   *http.Client
}

// DefaultMinimalScopes 是 M0 验证 H2 时使用的最小默认权限集合（不包含 Drive/Calendar/Photos）。
func DefaultMinimalScopes() []string {
	return []string{
		"openid",
		"https://www.googleapis.com/auth/gemini",
	}
}

// LoadOAuthConfigFromEnv 从环境变量读取用户自备的 OAuth 客户端配置。
func LoadOAuthConfigFromEnv() (OAuthConfig, error) {
	id := strings.TrimSpace(os.Getenv("MGD_OAUTH_CLIENT_ID"))
	secret := strings.TrimSpace(os.Getenv("MGD_OAUTH_CLIENT_SECRET"))
	if id == "" {
		return OAuthConfig{}, errors.New("未设置 MGD_OAUTH_CLIENT_ID；本仓库不内置 Google OAuth 客户端配置")
	}
	var scopes []string
	if raw := strings.TrimSpace(os.Getenv("MGD_OAUTH_SCOPES")); raw != "" {
		scopes = strings.Fields(raw)
	} else {
		scopes = DefaultMinimalScopes()
	}
	return OAuthConfig{
		ClientID:     id,
		ClientSecret: secret,
		Scopes:       scopes,
		AuthURL:      GoogleAuthURL,
		TokenURL:     GoogleTokenURL,
		HTTPClient:   &http.Client{Timeout: 20 * time.Second},
	}, nil
}

func (c OAuthConfig) authURL() string {
	if c.AuthURL != "" {
		return c.AuthURL
	}
	return GoogleAuthURL
}

func (c OAuthConfig) tokenURL() string {
	if c.TokenURL != "" {
		return c.TokenURL
	}
	return GoogleTokenURL
}

func (c OAuthConfig) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// LoginBrowserOAuth 执行本地回环 127.0.0.1:0 + PKCE 浏览器 OAuth 登录。
// 若 printURL 非空，则通过回调输出登录链接（不自动打印令牌或授权码）。
func LoginBrowserOAuth(ctx context.Context, cfg OAuthConfig, accountRef string, openBrowser bool, printURL func(string)) (*material.Material, error) {
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, errors.New("OAuth ClientID 不能为空")
	}
	scopes := cfg.Scopes
	if len(scopes) == 0 {
		scopes = DefaultMinimalScopes()
	}
	verifier, challenge, err := generatePKCE()
	if err != nil {
		return nil, err
	}
	state, err := randomURLSafe(24)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("创建本地回环监听失败: %w", err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d", port)
	params := url.Values{
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {redirectURI},
		"response_type":         {"code"},
		"scope":                 {strings.Join(scopes, " ")},
		"access_type":           {"offline"},
		"prompt":                {"consent"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
	}
	authURL := cfg.authURL() + "?" + params.Encode()
	if printURL != nil {
		printURL(authURL)
	}
	if openBrowser {
		_ = openSystemBrowser(authURL)
	}

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errStr := q.Get("error"); errStr != "" {
			http.Error(w, "OAuth 认证失败", http.StatusBadRequest)
			select {
			case errCh <- fmt.Errorf("OAuth 回调返回错误: %s", errStr):
			default:
			}
			return
		}
		if q.Get("state") != state {
			http.Error(w, "state 不匹配", http.StatusBadRequest)
			return
		}
		code := q.Get("code")
		if code == "" {
			http.Error(w, "缺少授权码", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><body><h2>授权完成，可关闭此窗口。</h2></body></html>")
		select {
		case codeCh <- code:
		default:
		}
	})

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	var code string
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-errCh:
		return nil, err
	case code = <-codeCh:
	}

	form := url.Values{
		"client_id":     {cfg.ClientID},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {redirectURI},
		"grant_type":    {"authorization_code"},
	}
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	return exchangeToken(ctx, cfg, form, accountRef, strings.Join(scopes, " "), "browser-oauth-pkce:")
}

// RefreshToken 使用 refresh_token 刷新短期 access_token（不打印响应体中的秘密）。
func RefreshToken(ctx context.Context, cfg OAuthConfig, prev *material.Material) (*material.Material, error) {
	if prev == nil || strings.TrimSpace(prev.RefreshToken) == "" {
		return nil, errors.New("缺少 refresh_token，无法刷新")
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, errors.New("未配置 OAuth ClientID，无法刷新令牌")
	}
	form := url.Values{
		"client_id":     {cfg.ClientID},
		"refresh_token": {prev.RefreshToken},
		"grant_type":    {"refresh_token"},
	}
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	next, err := exchangeToken(ctx, cfg, form, prev.AccountRef, prev.Scope, "refresh:")
	if err != nil {
		return nil, err
	}
	next.Source = prev.Source
	if next.RefreshToken == "" {
		next.RefreshToken = prev.RefreshToken
	}
	return next, nil
}

func exchangeToken(ctx context.Context, cfg OAuthConfig, form url.Values, accountRef, fallbackScope, provPrefix string) (*material.Material, error) {
	const maxAttempts = 2
	var body []byte
	var statusCode int
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.tokenURL(), strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := cfg.httpClient().Do(req)
		if err != nil {
			if ctx.Err() != nil || attempt == maxAttempts || !retryableOAuthError(err) {
				return nil, err
			}
			if err := waitOAuthRetry(ctx, attempt); err != nil {
				return nil, err
			}
			continue
		}
		statusCode = resp.StatusCode
		body, err = io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		if err != nil {
			if ctx.Err() != nil || attempt == maxAttempts || !retryableOAuthError(err) {
				return nil, err
			}
			if err := waitOAuthRetry(ctx, attempt); err != nil {
				return nil, err
			}
			continue
		}
		if statusCode != http.StatusOK && statusCode >= 500 && attempt < maxAttempts {
			if err := waitOAuthRetry(ctx, attempt); err != nil {
				return nil, err
			}
			continue
		}
		break
	}
	defer clear(body)
	if statusCode != http.StatusOK {
		return nil, fmt.Errorf("OAuth 令牌端点返回 HTTP %d", statusCode)
	}
	var raw struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		TokenType    string `json:"token_type"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, errors.New("OAuth 令牌响应 JSON 无效")
	}
	if strings.TrimSpace(raw.AccessToken) == "" {
		return nil, errors.New("OAuth 令牌响应缺少 access_token")
	}
	if raw.ExpiresIn <= 0 {
		raw.ExpiresIn = 3600
	}
	scope := strings.TrimSpace(raw.Scope)
	if scope == "" {
		scope = fallbackScope
	}
	tokenType := strings.TrimSpace(raw.TokenType)
	if tokenType == "" {
		tokenType = "Bearer"
	}
	return &material.Material{
		Source:       material.SourceBrowserOAuth,
		AccountRef:   strings.TrimSpace(accountRef),
		AccessToken:  strings.TrimSpace(raw.AccessToken),
		RefreshToken: strings.TrimSpace(raw.RefreshToken),
		TokenType:    tokenType,
		Expiry:       time.Now().Add(time.Duration(raw.ExpiresIn) * time.Second),
		Scope:        scope,
		Provenance:   provPrefix + time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func retryableOAuthError(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && (netErr.Timeout() || netErr.Temporary())
}

func waitOAuthRetry(ctx context.Context, attempt int) error {
	delay := time.Duration(attempt) * 100 * time.Millisecond
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func openSystemBrowser(target string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
	case "darwin":
		return exec.Command("open", target).Start()
	default:
		return exec.Command("xdg-open", target).Start()
	}
}

func generatePKCE() (verifier, challenge string, err error) {
	verifier, err = randomURLSafe(48)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

func randomURLSafe(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
