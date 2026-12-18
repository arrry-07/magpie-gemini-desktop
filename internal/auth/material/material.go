package material

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

// SourceKind 标识认证材料的合规来源。
type SourceKind string

const (
	SourceOfficialApp  SourceKind = "official-app"
	SourceGeminiCLI    SourceKind = "gemini-cli"
	SourceCockpit      SourceKind = "cockpit"
	SourceBrowserOAuth SourceKind = "browser-oauth"
)

// Metadata 是可安全落入状态输出、诊断与日志的非秘密元数据。
// 绝不包含 access_token、refresh_token、邮箱或设备编号。
type Metadata struct {
	Source      SourceKind `json:"source"`
	AccountRef  string     `json:"account_ref,omitempty"`
	ExpiresAt   time.Time  `json:"expires_at,omitempty"`
	HasRefresh  bool       `json:"has_refresh"`
	ScopeDigest string     `json:"scope_digest,omitempty"`
	Provenance  string     `json:"provenance,omitempty"`
}

// Material 只在内存与 DPAPI 加密存储中流转。
type Material struct {
	Source       SourceKind `json:"source"`
	AccountRef   string     `json:"account_ref,omitempty"`
	AccessToken  string     `json:"access_token"`
	RefreshToken string     `json:"refresh_token,omitempty"`
	TokenType    string     `json:"token_type,omitempty"`
	Expiry       time.Time  `json:"expiry,omitempty"`
	Scope        string     `json:"scope,omitempty"`
	Provenance   string     `json:"provenance,omitempty"`
}

// String 强制脱敏，防止 %v/%s 日志意外泄露令牌。
func (m *Material) String() string {
	if m == nil {
		return "<nil>"
	}
	return fmt.Sprintf("Material{source=%s, account_ref=%q, has_access=%v, has_refresh=%v, expires=%s, scope_digest=%s}",
		m.Source, m.AccountRef, m.AccessToken != "", m.RefreshToken != "", m.Expiry.Format(time.RFC3339), ScopeDigest(m.Scope))
}

// Metadata 返回非秘密元数据视图。
func (m *Material) Metadata() Metadata {
	if m == nil {
		return Metadata{}
	}
	return Metadata{
		Source:      m.Source,
		AccountRef:  m.AccountRef,
		ExpiresAt:   m.Expiry,
		HasRefresh:  m.RefreshToken != "",
		ScopeDigest: ScopeDigest(m.Scope),
		Provenance:  m.Provenance,
	}
}

// ScopeDigest 返回规范化权限集合的不可逆 SHA-256 前 16 位指纹。
func ScopeDigest(scope string) string {
	parts := strings.Fields(scope)
	if len(parts) == 0 {
		return ""
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, " ")))
	return hex.EncodeToString(sum[:8])
}
