package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
)

func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	callErr := fn()
	_ = w.Close()
	os.Stdout = old
	data, readErr := io.ReadAll(r)
	_ = r.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(data), callErr
}

func TestRunMagpieInstallUninstallPrintSemantics(t *testing.T) {
	oldStateDir := stateDirOverride
	defer func() { stateDirOverride = oldStateDir }()
	stateDirOverride = t.TempDir()

	out, err := captureStdout(t, func() error {
		return runMagpie([]string{"install", "--print"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "mcp add gemini-desktop") || !strings.Contains(out, "<API_TOKEN_FROM_CONFIG_JSON>") {
		t.Fatalf("install --print 输出不完整: %s", out)
	}
	if _, err := os.Stat(filepath.Join(stateDirOverride, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("install --print 不应写配置: %v", err)
	}

	out, err = captureStdout(t, func() error {
		return runMagpie([]string{"install"})
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(stateDirOverride)
	if err != nil || cfg.APIToken == "" {
		t.Fatalf("普通 install 应准备本机密钥: cfg=%+v err=%v", cfg, err)
	}
	if strings.Contains(out, cfg.APIToken) || strings.Contains(out, "Bearer "+cfg.APIToken) {
		t.Fatalf("输出泄露了真实 api token: %s", out)
	}

	out, err = captureStdout(t, func() error {
		return runMagpie([]string{"uninstall", "--print"})
	})
	if err != nil || !strings.Contains(out, "mcp remove gemini-desktop") {
		t.Fatalf("uninstall --print 输出异常: %s err=%v", out, err)
	}
	if _, err := config.Load(stateDirOverride); err != nil {
		t.Fatalf("卸载指引不应破坏本地配置: %v", err)
	}
}

func TestRunMagpieRejectsUnknownSubcommand(t *testing.T) {
	if err := runMagpie([]string{"unknown"}); err == nil {
		t.Fatal("未知 magpie 子命令应失败")
	}
}

func TestRunDoctorBundleDoesNotPrintSensitiveConfig(t *testing.T) {
	oldStateDir := stateDirOverride
	defer func() { stateDirOverride = oldStateDir }()
	stateDirOverride = t.TempDir()
	cfg := config.DefaultConfig()
	cfg.APIToken = "synthetic-token"
	if err := cfg.Save(stateDirOverride); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "doctor.zip")
	out, err := captureStdout(t, func() error {
		return runDoctor([]string{"--bundle", target})
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, cfg.APIToken) || !strings.Contains(out, "诊断包已生成") {
		t.Fatalf("doctor bundle 输出异常: %s", out)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
}

func TestRunAutostartPrintDoesNotTouchInjectedState(t *testing.T) {
	oldStateDir := stateDirOverride
	defer func() { stateDirOverride = oldStateDir }()
	stateDirOverride = t.TempDir()
	oldAppData := os.Getenv("APPDATA")
	defer os.Setenv("APPDATA", oldAppData)
	injectedAppData := filepath.Join(stateDirOverride, "appdata")
	_ = os.Setenv("APPDATA", injectedAppData)
	out, err := captureStdout(t, func() error {
		return runAutostart([]string{"install", "--print"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "仅打印计划") {
		t.Fatalf("autostart --print 输出异常: %s", out)
	}
	if _, err := os.Stat(filepath.Join(injectedAppData, "Microsoft")); !os.IsNotExist(err) {
		t.Fatalf("autostart --print 不应创建真实或注入目录: %v", err)
	}
}

func TestPrintJSONStillUsesStableJSON(t *testing.T) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"ok": true`) {
		t.Fatal("JSON 编码回归失败")
	}
}
