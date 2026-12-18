package mcpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/arrry-07/magpie-gemini-desktop/internal/backup"
	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
	"github.com/arrry-07/magpie-gemini-desktop/internal/gate"
	"github.com/arrry-07/magpie-gemini-desktop/internal/mockcloud"
	"github.com/arrry-07/magpie-gemini-desktop/internal/task"
)

func TestMCPAuthHostOriginAndFullMockCloudLifecycle(t *testing.T) {
	stateDir := t.TempDir()
	workDir := t.TempDir()
	origFile := filepath.Join(workDir, "notes.txt")
	if err := os.WriteFile(origFile, []byte("hello v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig()
	cfg.Port = 18789
	tok, _ := cfg.EnsureAPIToken()
	if _, err := cfg.AddFolder(workDir, "notes", config.ModeReadWrite, stateDir); err != nil {
		t.Fatal(err)
	}

	mock := mockcloud.NewServer([]mockcloud.ScriptedCall{
		{ID: "c1", Name: "read_file", Args: map[string]any{"path": "notes.txt"}},
		{ID: "c2", Name: "write_file", Args: map[string]any{"path": "notes.txt", "content": "hello v2\n"}},
		{ID: "c3", Name: "write_file", Args: map[string]any{"path": "created.txt", "content": "new file\n"}},
		{ID: "c4", Name: "run_command", Args: map[string]any{"command": "whoami"}},
		{ID: "c5", ConversationID: "c_evil_other", Name: "write_file", Args: map[string]any{"path": "evil.txt", "content": "nope"}},
	}, "done from mock")
	defer mock.Close()

	g := gate.New()
	eng, err := task.NewEngine(stateDir, cfg, g, &mockcloud.Runner{Server: mock})
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{Port: cfg.Port, APIToken: tok, Cfg: cfg, Engine: eng}
	h := s.Handler()

	// NFR-01 checks: missing auth, bad Host, cross-origin Origin
	for _, tc := range []struct {
		name   string
		host   string
		auth   string
		origin string
		code   int
	}{
		{"no_auth", "127.0.0.1:18789", "", "", http.StatusUnauthorized},
		{"bad_auth", "127.0.0.1:18789", "Bearer wrong", "", http.StatusUnauthorized},
		{"bad_host", "evil.example:18789", "Bearer " + tok, "", http.StatusForbidden},
		{"cross_origin", "127.0.0.1:18789", "Bearer " + tok, "https://evil.example", http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader([]byte(`{}`)))
		req.Host = tc.host
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != tc.code {
			t.Fatalf("%s: expected HTTP %d, got %d", tc.name, tc.code, rr.Code)
		}
	}

	call := func(tool string, args map[string]any) map[string]any {
		body, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params":  map[string]any{"name": tool, "arguments": args},
		})
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
		req.Host = "127.0.0.1:18789"
		req.Header.Set("Authorization", "Bearer "+tok)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s HTTP %d: %s", tool, rr.Code, rr.Body.String())
		}
		var env struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		_ = json.Unmarshal([]byte(env.Result.Content[0].Text), &out)
		return out
	}

	status := call("gemini_status", nil)
	if status["quota"] != "unknown" {
		t.Fatalf("查不到额度时必须显示 unknown，实际=%v", status["quota"])
	}
	started := call("gemini_task_start", map[string]any{"prompt": "update notes", "folder": "notes", "mode": "rw"})
	taskID, _ := started["task_id"].(string)
	if taskID == "" {
		t.Fatalf("gemini_task_start 未返回 task_id: %+v", started)
	}
	waited := call("gemini_task_wait", map[string]any{"task_id": taskID, "wait_seconds": 15})
	if waited["status"] != "succeeded" {
		t.Fatalf("任务未成功完成: %+v", waited)
	}
	changes, _ := waited["changes"].([]any)
	if len(changes) != 2 {
		t.Fatalf("期望 2 条真实改动清单（notes.txt + created.txt），实际=%+v", changes)
	}
	denied, _ := waited["denied"].([]any)
	if len(denied) != 1 {
		t.Fatalf("期望 1 条 gate 拒绝记录（run_command），实际=%+v", denied)
	}
	// Evil conversation must NOT have created evil.txt
	if _, err := os.Stat(filepath.Join(workDir, "evil.txt")); err == nil {
		t.Fatalf("未知对话居然写出了 evil.txt")
	}
	// Restore notes.txt back to original bytes
	res, err := backup.Restore(eng.TaskDir(taskID), workDir)
	if err != nil || len(res.Restored) != 1 || len(res.Errors) != 0 {
		t.Fatalf("Restore 失败: res=%+v err=%v", res, err)
	}
	got, _ := os.ReadFile(origFile)
	if string(got) != "hello v1\n" {
		t.Fatalf("恢复后内容不一致: %q", string(got))
	}
}
