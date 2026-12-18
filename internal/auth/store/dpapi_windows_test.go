//go:build windows

package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
)

func TestDPAPIStoreRoundTripAndCiphertextIsEncrypted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token.dat")
	st := NewDPAPIStore(path)

	secret := "UNIT_TEST_SECRET_ACCESS_TOKEN_XYZ"
	in := &material.Material{
		Source:       material.SourceGeminiCLI,
		AccountRef:   "test-acct",
		AccessToken:  secret,
		RefreshToken: "UNIT_TEST_REFRESH_TOKEN_ABC",
		TokenType:    "Bearer",
		Expiry:       time.Now().Add(time.Hour).Truncate(time.Second),
		Scope:        "openid",
		Provenance:   "unit-test",
	}
	if err := st.Save(in); err != nil {
		t.Fatalf("DPAPI Save 失败: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取密文失败: %v", err)
	}
	if bytes.Contains(raw, []byte(secret)) {
		t.Fatalf("DPAPI 文件包含明文令牌")
	}
	out, err := st.Load()
	if err != nil {
		t.Fatalf("DPAPI Load 失败: %v", err)
	}
	if out.AccessToken != in.AccessToken || out.RefreshToken != in.RefreshToken || out.Source != in.Source {
		t.Fatalf("DPAPI 往返结果不一致")
	}
	// 回归测试：覆盖已有 token.dat 必须成功（MoveFileExW REPLACE_EXISTING）。
	in2 := *in
	in2.AccessToken = "UPDATED_SECRET_ACCESS_TOKEN_999"
	if err := st.Save(&in2); err != nil {
		t.Fatalf("DPAPI 覆盖保存失败: %v", err)
	}
	out2, err := st.Load()
	if err != nil || out2.AccessToken != in2.AccessToken {
		t.Fatalf("DPAPI 覆盖后读取不一致: err=%v", err)
	}
	if err := st.Delete(); err != nil {
		t.Fatalf("DPAPI Delete 失败: %v", err)
	}
	if _, err := st.Load(); err != ErrNotFound {
		t.Fatalf("删除后应返回 ErrNotFound，实际=%v", err)
	}
}
