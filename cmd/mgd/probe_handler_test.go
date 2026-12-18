package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arrry-07/magpie-gemini-desktop/internal/remote"
)

func TestProbeHandlerRejectsTraversalAndReservedNames(t *testing.T) {
	dir := t.TempDir()
	h, err := newProbeHandler(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	badPaths := []string{
		"../escape.txt",
		`..\escape.txt`,
		`C:\Windows\win.ini`,
		`\\server\share\a.txt`,
		`foo:stream`,
		`CON`,
		`nul.txt`,
		`test.txt.`,
		`test.txt `,
		"a\x00b",
	}
	for _, p := range badPaths {
		res := h.Handle(context.Background(), remote.ToolCall{
			ID:   "c1",
			Name: "write_file",
			Args: map[string]any{"path": p, "content": "nope"},
		})
		if !strings.HasPrefix(res.Error, "path_rejected:") {
			t.Fatalf("路径 %q 应被拒绝，实际=%+v", p, res)
		}
	}

	// Refuse unlisted tools (e.g., command execution)
	cmdRes := h.Handle(context.Background(), remote.ToolCall{
		ID:   "c2",
		Name: "run_command",
		Args: map[string]any{"command": "whoami"},
	})
	if cmdRes.Error != "tool_not_allowed_in_m0" {
		t.Fatalf("未授权工具应被拒绝，实际=%+v", cmdRes)
	}
}

func TestProbeHandlerWriteReadList(t *testing.T) {
	dir := t.TempDir()
	h, err := newProbeHandler(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	wRes := h.Handle(context.Background(), remote.ToolCall{
		ID:   "w1",
		Name: "write_file",
		Args: map[string]any{"path": "test.txt", "content": "hello-m0"},
	})
	if wRes.Error != "" {
		t.Fatalf("write_file 失败: %+v", wRes)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "test.txt")); err != nil || string(b) != "hello-m0" {
		t.Fatalf("磁盘内容异常: %q err=%v", string(b), err)
	}
	rRes := h.Handle(context.Background(), remote.ToolCall{
		ID:   "r1",
		Name: "read_file",
		Args: map[string]any{"path": "test.txt"},
	})
	if rRes.Error != "" || rRes.Response["content"] != "hello-m0" {
		t.Fatalf("read_file 异常: %+v", rRes)
	}
	lRes := h.Handle(context.Background(), remote.ToolCall{
		ID:   "l1",
		Name: "list_dir",
		Args: map[string]any{"path": "."},
	})
	if lRes.Error != "" {
		t.Fatalf("list_dir 异常: %+v", lRes)
	}
	// 硬性规则 #5：M0 探针无备份机制，禁止覆盖已有文件。
	owRes := h.Handle(context.Background(), remote.ToolCall{
		ID:   "w2",
		Name: "write_file",
		Args: map[string]any{"path": "test.txt", "content": "overwrite"},
	})
	if owRes.Error != "overwrite_refused_in_m0_no_backup" {
		t.Fatalf("覆盖已有文件应被拒绝，实际=%+v", owRes)
	}
	// 回归测试：拒绝写入敏感文件名。
	for _, sens := range []string{".env", ".env.local", "token.dat", "google_accounts.json", "oauth_creds.json"} {
		sRes := h.Handle(context.Background(), remote.ToolCall{
			ID:   "ws",
			Name: "write_file",
			Args: map[string]any{"path": sens, "content": "nope"},
		})
		if !strings.HasPrefix(sRes.Error, "path_rejected:") {
			t.Fatalf("敏感文件 %q 应被拒绝，实际=%+v", sens, sRes)
		}
	}
	// 回归测试：Windows 上拒绝读取多硬链接文件。
	hlPath := filepath.Join(dir, "hardlink.txt")
	if err := os.Link(filepath.Join(dir, "test.txt"), hlPath); err == nil {
		hlRes := h.Handle(context.Background(), remote.ToolCall{
			ID:   "rhl",
			Name: "read_file",
			Args: map[string]any{"path": "hardlink.txt"},
		})
		if !strings.HasPrefix(hlRes.Error, "path_rejected:") {
			t.Fatalf("多硬链接文件应被拒绝读取，实际=%+v", hlRes)
		}
	}
}
