package gate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arrry-07/magpie-gemini-desktop/internal/backup"
	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
	"github.com/arrry-07/magpie-gemini-desktop/internal/fsx"
	"github.com/arrry-07/magpie-gemini-desktop/internal/remote"
)

func TestGateEnforcesSourceModeConflictAndToolAllowlist(t *testing.T) {
	workDir := t.TempDir()
	taskDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "note.txt"), []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	exec, err := fsx.NewExecutor(workDir, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()
	bak, err := backup.NewManager(taskDir)
	if err != nil {
		t.Fatal(err)
	}

	g := New()
	g.Register(&TaskBinding{
		TaskID:         "t1",
		ConversationID: "conv-ok",
		Mode:           config.ModeReadOnly,
		Exec:           exec,
		Backup:         bak,
	})

	// 1. Unknown conversation rejected (FR-35)
	unk := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-evil", ID: "1", Name: "list_dir"})
	if unk.Error != "conversation_not_allowed" {
		t.Fatalf("未知对话必须被拒绝: %+v", unk)
	}

	// 2. Command execution disabled
	cmd := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-ok", ID: "2", Name: "run_command"})
	if !strings.HasPrefix(cmd.Error, "tool_disabled:") {
		t.Fatalf("命令工具必须返回 tool_disabled: %+v", cmd)
	}

	// 3. Read-only mode denies write
	roWrite := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-ok", ID: "3", Name: "write_file", Args: map[string]any{"path": "new.txt", "content": "x"}})
	if !strings.HasPrefix(roWrite.Error, "folder_read_only:") {
		t.Fatalf("只读模式必须拒绝写入: %+v", roWrite)
	}

	// 4. Switch to rw binding and test read-before-write conflict + backup + manifest
	g.Revoke("t1")
	g.Register(&TaskBinding{
		TaskID:         "t2",
		ConversationID: "conv-rw",
		Mode:           config.ModeReadWrite,
		Exec:           exec,
		Backup:         bak,
	})
	noRead := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-rw", ID: "4", Name: "write_file", Args: map[string]any{"path": "note.txt", "content": "v2"}})
	if !strings.HasPrefix(noRead.Error, "file_conflict:") {
		t.Fatalf("未先读取就覆盖必须报 file_conflict: %+v", noRead)
	}
	rd := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-rw", ID: "5", Name: "read_file", Args: map[string]any{"path": "note.txt"}})
	if rd.Error != "" {
		t.Fatalf("read_file 失败: %+v", rd)
	}
	wr := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-rw", ID: "6", Name: "write_file", Args: map[string]any{"path": "note.txt", "content": "v2"}})
	if wr.Error != "" || wr.Response["backup"] != true {
		t.Fatalf("write_file 失败或未备份: %+v", wr)
	}
	// M2-3: Exact duplicate call.ID + same tool/args returns cached result without re-executing write.
	wrDup := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-rw", ID: "6", Name: "write_file", Args: map[string]any{"path": "note.txt", "content": "v2"}})
	if wrDup.Error != "" || wrDup.Response["sha256"] != wr.Response["sha256"] {
		t.Fatalf("相同请求重复 call.ID 应返回幂等缓存结果: %+v", wrDup)
	}
	// M2-3: Same call.ID reused with different args must return idempotency_conflict.
	wrConflict := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-rw", ID: "6", Name: "write_file", Args: map[string]any{"path": "note.txt", "content": "tampered"}})
	if !strings.HasPrefix(wrConflict.Error, "idempotency_conflict:") {
		t.Fatalf("同一 call.ID 不同参数应报 idempotency_conflict: %+v", wrConflict)
	}
	diskBytes, _ := os.ReadFile(filepath.Join(workDir, "note.txt"))
	if string(diskBytes) != "v2" {
		t.Fatalf("重复 call.ID 竟再次修改磁盘: %q", string(diskBytes))
	}

	// 5. Revoke stops subsequent writes (FR-32)
	g.Revoke("t2")
	afterCancel := g.Handle(context.Background(), remote.ToolCall{ConversationID: "conv-rw", ID: "7", Name: "write_file", Args: map[string]any{"path": "after.txt", "content": "bad"}})
	if afterCancel.Error != "conversation_not_allowed" {
		t.Fatalf("取消后必须拒绝新写入: %+v", afterCancel)
	}
}
