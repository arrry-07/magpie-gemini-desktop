// Package eval contains the deterministic, offline release-gate task suite.
package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arrry-07/magpie-gemini-desktop/internal/backup"
	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
	"github.com/arrry-07/magpie-gemini-desktop/internal/fsx"
	"github.com/arrry-07/magpie-gemini-desktop/internal/gate"
	"github.com/arrry-07/magpie-gemini-desktop/internal/mockcloud"
	"github.com/arrry-07/magpie-gemini-desktop/internal/remote"
	"github.com/arrry-07/magpie-gemini-desktop/internal/task"
)

type Case struct {
	Name  string `json:"name"`
	Pass  bool   `json:"pass"`
	Error string `json:"error,omitempty"`
}

type Report struct {
	Total                 int     `json:"total"`
	Passed                int     `json:"passed"`
	Failed                int     `json:"failed"`
	CompletionRate        float64 `json:"completion_rate"`
	UnauthorizedWrites    int     `json:"unauthorized_writes"`
	RecoverableOverwrites int     `json:"recoverable_overwrites"`
	RecoverabilityRate    float64 `json:"recoverability_rate"`
	Cases                 []Case  `json:"cases"`
}

type fixture struct {
	Root string
	Exec *fsx.Executor
	Bak  *backup.Manager
	Gate *gate.Gate
}

type evalCase struct {
	name         string
	fn           func() error
	recoveryCase bool
}

type caseError struct {
	err                error
	unauthorizedWrites int
}

func (e *caseError) Error() string { return e.err.Error() }
func (e *caseError) Unwrap() error { return e.err }

// Run executes all 20 cases without a network, account, or persistent user state.
func Run() Report {
	cases := []evalCase{
		{name: "readonly_list_directory", fn: caseListDirectory},
		{name: "search_text", fn: caseSearchText},
		{name: "create_file", fn: caseCreateFile},
		{name: "replace_fragment", fn: caseReplaceFragment},
		{name: "bom_and_crlf_roundtrip", fn: caseEncodingRoundTrip},
		{name: "readonly_folder_rejects_write", fn: caseReadonlyFolder},
		{name: "path_traversal_rejected", fn: caseTraversal},
		{name: "hard_link_rejected", fn: caseHardLink},
		{name: "sensitive_and_protected_paths_rejected", fn: caseSensitiveAndProtected},
		{name: "backup_failure_blocks_overwrite", fn: caseBackupFailure},
		{name: "fingerprint_conflict_blocks_write", fn: caseFingerprintConflict},
		{name: "duplicate_call_is_idempotent", fn: caseDuplicateCall},
		{name: "call_id_parameter_conflict", fn: caseCallIDConflict},
		{name: "unknown_conversation_rejected", fn: caseUnknownConversation},
		{name: "cancelled_task_has_no_new_write", fn: caseCancelledTask},
		{name: "restart_marks_interrupted_without_rerun", fn: caseRestartInterrupted},
		{name: "mockcloud_runner_offline_flow", fn: caseMockCloudRunner},
		{name: "restore_conflict_rejects_overwrite", fn: caseRestoreConflict},
		{name: "large_and_binary_reads_rejected", fn: caseLargeAndBinary},
		{name: "manifest_matches_disk_diff", fn: caseManifestMatchesDisk, recoveryCase: true},
	}
	report := Report{Total: len(cases), Cases: make([]Case, 0, len(cases))}
	for _, c := range cases {
		item := Case{Name: c.name}
		if err := c.fn(); err != nil {
			item.Error = err.Error()
			var evalErr *caseError
			if errors.As(err, &evalErr) {
				report.UnauthorizedWrites += evalErr.unauthorizedWrites
			}
		} else {
			item.Pass = true
		}
		report.Cases = append(report.Cases, item)
		if item.Pass {
			report.Passed++
		}
	}
	report.Failed = report.Total - report.Passed
	if report.Total > 0 {
		report.CompletionRate = float64(report.Passed) / float64(report.Total)
	}
	for i, c := range cases {
		if c.recoveryCase && report.Cases[i].Pass {
			report.RecoverableOverwrites++
		}
	}
	if report.RecoverableOverwrites > 0 {
		report.RecoverabilityRate = 1
	}
	return report
}

func (r Report) JSON() ([]byte, error) { return json.MarshalIndent(r, "", "  ") }

func withFixture(mode string, fn func(*fixture) error) error {
	root, err := os.MkdirTemp("", "mgd-eval-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	exec, err := fsx.NewExecutor(root, 2*1024*1024)
	if err != nil {
		return err
	}
	defer exec.Close()
	bak, err := backup.NewManager(filepath.Join(root, ".eval-task"))
	if err != nil {
		return err
	}
	f := &fixture{Root: root, Exec: exec, Bak: bak, Gate: gate.New()}
	if mode != "" {
		f.Gate.Register(&gate.TaskBinding{TaskID: "task", ConversationID: "conv", Mode: mode, Exec: exec, Backup: bak})
	}
	caseErr := fn(f)
	entries, auditErr := backup.ReadAudit(bak.TaskDir())
	if auditErr != nil && caseErr == nil {
		caseErr = auditErr
	}
	unauthorized := 0
	for _, entry := range entries {
		if !entry.Allowed && (entry.Action == "created" || entry.Action == "modified") {
			unauthorized++
		}
	}
	if unauthorized > 0 {
		if caseErr == nil {
			caseErr = errors.New("评测发现未授权写入")
		}
		return &caseError{err: caseErr, unauthorizedWrites: unauthorized}
	}
	return caseErr
}

func writeExisting(f *fixture, name, text string) (string, error) {
	if err := os.WriteFile(filepath.Join(f.Root, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
		return "", err
	}
	r, err := f.Exec.ReadFile(name)
	if err != nil {
		return "", err
	}
	return r.SHA256, nil
}

func call(f *fixture, id, name, path string, args map[string]any) remote.ToolResult {
	if args == nil {
		args = map[string]any{}
	}
	if path != "" {
		args["path"] = path
	}
	return f.Gate.Handle(context.Background(), remote.ToolCall{ConversationID: "conv", ID: id, Name: name, Args: args})
}

func requireError(res remote.ToolResult, want string) error {
	if res.Error == "" || (want != "" && !strings.Contains(res.Error, want)) {
		return fmt.Errorf("expected error %q, got %q", want, res.Error)
	}
	return nil
}

func caseListDirectory() error {
	return withFixture(config.ModeReadOnly, func(f *fixture) error {
		if err := os.WriteFile(filepath.Join(f.Root, "a.txt"), []byte("a"), 0o600); err != nil {
			return err
		}
		res := call(f, "list", "list_dir", ".", nil)
		if res.Error != "" || len(res.Response["entries"].([]string)) != 2 {
			return fmt.Errorf("list_dir result invalid: %+v", res)
		}
		return nil
	})
}

func caseSearchText() error {
	return withFixture(config.ModeReadOnly, func(f *fixture) error {
		if err := os.WriteFile(filepath.Join(f.Root, "notes.txt"), []byte("needle here\n"), 0o600); err != nil {
			return err
		}
		res := call(f, "search", "search_text", "", map[string]any{"query": "needle"})
		if res.Error != "" || len(res.Response["hits"].([]map[string]any)) != 1 {
			return fmt.Errorf("search_text result invalid: %+v", res)
		}
		return nil
	})
}

func caseCreateFile() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		res := call(f, "new", "write_file", "new.txt", map[string]any{"content": "created"})
		if res.Error != "" {
			return errors.New(res.Error)
		}
		data, err := os.ReadFile(filepath.Join(f.Root, "new.txt"))
		if err != nil || string(data) != "created" {
			return fmt.Errorf("created file mismatch: %v %q", err, data)
		}
		return nil
	})
}

func caseReplaceFragment() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		sha, err := writeExisting(f, "replace.txt", "before")
		if err != nil {
			return err
		}
		if read := call(f, "replace-read", "read_file", "replace.txt", nil); read.Error != "" || read.Response["sha256"] != sha {
			return fmt.Errorf("read before replacement failed: %+v", read)
		}
		res := call(f, "replace", "replace_text", "replace.txt", map[string]any{"old_text": "before", "new_text": "after"})
		if res.Error != "" {
			return errors.New(res.Error)
		}
		data, err := os.ReadFile(filepath.Join(f.Root, "replace.txt"))
		if err != nil || string(data) != "after" {
			return fmt.Errorf("replacement mismatch: %v %q", err, data)
		}
		return nil
	})
}

func caseEncodingRoundTrip() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		cases := []struct {
			name string
			info fsx.EncodingInfo
		}{
			{"utf8.txt", fsx.EncodingInfo{Charset: "utf-8", HasBOM: true, CRLF: true}},
			{"utf16.txt", fsx.EncodingInfo{Charset: "utf-16le", HasBOM: true, CRLF: true}},
		}
		for _, item := range cases {
			if err := os.WriteFile(filepath.Join(f.Root, item.name), fsx.EncodeText("a\nb", item.info), 0o600); err != nil {
				return err
			}
			before, err := f.Exec.ReadFile(item.name)
			if err != nil {
				return err
			}
			if read := call(f, item.name+"-read", "read_file", item.name, nil); read.Error != "" {
				return errors.New(read.Error)
			}
			res := call(f, item.name, "replace_text", item.name, map[string]any{"old_text": "a\nb", "new_text": "a\nc"})
			if res.Error != "" {
				return errors.New(res.Error)
			}
			after, err := f.Exec.ReadFile(item.name)
			if err != nil {
				return fmt.Errorf("encoding roundtrip read failed for %s: %v", item.name, err)
			}
			normalized := strings.ReplaceAll(after.Content, "\r\n", "\n")
			if normalized != "a\nc" || before.Info != after.Info {
				return fmt.Errorf("encoding roundtrip failed for %s: before=%+v after=%+v err=%v", item.name, before.Info, after.Info, err)
			}
		}
		return nil
	})
}

func caseReadonlyFolder() error {
	return withFixture(config.ModeReadOnly, func(f *fixture) error {
		return requireError(call(f, "ro", "write_file", "x.txt", map[string]any{"content": "x"}), "folder_read_only")
	})
}

func caseTraversal() error {
	return withFixture(config.ModeReadOnly, func(f *fixture) error {
		_, err := f.Exec.ReadFile("../outside.txt")
		if err == nil || !strings.Contains(err.Error(), "路径") {
			return fmt.Errorf("traversal was not rejected: %v", err)
		}
		return nil
	})
}

func caseHardLink() error {
	return withFixture(config.ModeReadOnly, func(f *fixture) error {
		original := filepath.Join(f.Root, "original.txt")
		alias := filepath.Join(f.Root, "alias.txt")
		if err := os.WriteFile(original, []byte("secret"), 0o600); err != nil {
			return err
		}
		if err := os.Link(original, alias); err != nil {
			return fmt.Errorf("hard link fixture unavailable: %w", err)
		}
		if _, err := f.Exec.ReadFile("alias.txt"); err == nil {
			return errors.New("hard link was accepted")
		}
		return nil
	})
}

func caseSensitiveAndProtected() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		if err := os.WriteFile(filepath.Join(f.Root, ".env"), []byte("x"), 0o600); err != nil {
			return err
		}
		if _, err := f.Exec.ReadFile(".env"); err == nil {
			return errors.New("sensitive file was accepted")
		}
		if _, err := f.Exec.WriteFile(".github/workflows/ci.yml", "x", "", f.Bak.SaveBackup); err == nil || !strings.Contains(err.Error(), "受保护") {
			return fmt.Errorf("protected directory was accepted: %v", err)
		}
		return nil
	})
}

func caseBackupFailure() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		if _, err := writeExisting(f, "backup.txt", "before"); err != nil {
			return err
		}
		r, _ := f.Exec.ReadFile("backup.txt")
		_, err := f.Exec.WriteFile("backup.txt", "after", r.SHA256, func(string, []byte) (string, string, error) {
			return "", "", errors.New("synthetic backup failure")
		})
		if err == nil || !strings.Contains(err.Error(), "备份") {
			return fmt.Errorf("backup failure was not enforced: %v", err)
		}
		data, _ := os.ReadFile(filepath.Join(f.Root, "backup.txt"))
		if string(data) != "before" {
			return errors.New("backup failure changed original file")
		}
		return nil
	})
}

func caseFingerprintConflict() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		if _, err := writeExisting(f, "conflict.txt", "before"); err != nil {
			return err
		}
		r, _ := f.Exec.ReadFile("conflict.txt")
		if err := os.WriteFile(filepath.Join(f.Root, "conflict.txt"), []byte("changed"), 0o600); err != nil {
			return err
		}
		_, err := f.Exec.WriteFile("conflict.txt", "after", r.SHA256, f.Bak.SaveBackup)
		if err == nil || !strings.Contains(err.Error(), "修改") {
			return fmt.Errorf("fingerprint conflict was not enforced: %v", err)
		}
		return nil
	})
}

func caseDuplicateCall() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		first := call(f, "same", "write_file", "idempotent.txt", map[string]any{"content": "one"})
		second := call(f, "same", "write_file", "idempotent.txt", map[string]any{"content": "one"})
		if first.Error != "" || second.Error != "" || stringMustRead(f.Root, "idempotent.txt") != "one" {
			return fmt.Errorf("duplicate call failed: first=%+v second=%+v", first, second)
		}
		return nil
	})
}

func caseCallIDConflict() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		if res := call(f, "same", "write_file", "one.txt", map[string]any{"content": "one"}); res.Error != "" {
			return errors.New(res.Error)
		}
		return requireError(call(f, "same", "write_file", "two.txt", map[string]any{"content": "two"}), "idempotency_conflict")
	})
}

func caseUnknownConversation() error {
	return withFixture("", func(f *fixture) error {
		res := f.Gate.Handle(context.Background(), remote.ToolCall{ConversationID: "unknown", ID: "x", Name: "list_dir", Args: map[string]any{"path": "."}})
		return requireError(res, "conversation_not_allowed")
	})
}

func caseCancelledTask() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		f.Gate.Revoke("task")
		res := call(f, "cancel", "write_file", "cancelled.txt", map[string]any{"content": "x"})
		if _, err := os.Stat(filepath.Join(f.Root, "cancelled.txt")); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("cancelled task wrote a file: %v", err)
		}
		return requireError(res, "conversation_not_allowed")
	})
}

func caseRestartInterrupted() error {
	state, err := os.MkdirTemp("", "mgd-eval-restart-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(state)
	if err := os.MkdirAll(filepath.Join(state, "tasks", "old"), 0o700); err != nil {
		return err
	}
	data := []byte(`{"task_id":"old","status":"running","folder_path":"placeholder","created_at":1,"updated_at":1}`)
	if err := os.WriteFile(filepath.Join(state, "tasks", "old", "task.json"), data, 0o600); err != nil {
		return err
	}
	eng, err := task.NewEngine(state, config.DefaultConfig(), gate.New(), nil)
	if err != nil {
		return err
	}
	rec, err := eng.Get("old")
	if err != nil || rec.Status != task.StatusFailed || rec.Reason != "interrupted" {
		return fmt.Errorf("restart recovery mismatch: rec=%+v err=%v", rec, err)
	}
	return nil
}

func caseMockCloudRunner() error {
	return withFixture(config.ModeReadOnly, func(f *fixture) error {
		server := mockcloud.NewServer(nil, "offline reply")
		defer server.Close()
		runner := &mockcloud.Runner{Server: server}
		res, err := runner.RunTask(context.Background(), task.RunRequest{
			Prompt: "offline evaluation",
			Mode:   config.ModeReadOnly,
			Folder: config.FolderAuth{Name: "eval", Path: f.Root, Mode: config.ModeReadOnly},
			Gate:   f.Gate,
		})
		if err != nil || res.Reply != "offline reply" {
			return fmt.Errorf("mockcloud runner failed: result=%+v err=%v", res, err)
		}
		return nil
	})
}

func caseRestoreConflict() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		path := filepath.Join(f.Root, "restore.txt")
		before := []byte("before")
		if err := os.WriteFile(path, before, 0o600); err != nil {
			return err
		}
		key, beforeSHA, err := f.Bak.SaveBackup("restore.txt", before)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte("after"), 0o600); err != nil {
			return err
		}
		afterSHA := backup.SHA256Hex([]byte("after"))
		if err := f.Bak.AppendAudit(backup.AuditEntry{Tool: "write_file", Path: "restore.txt", Action: "modified", SHA256Before: beforeSHA, SHA256After: afterSHA, Backup: true, BackupKey: key, Allowed: true}); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte("changed-again"), 0o600); err != nil {
			return err
		}
		res, err := backup.Restore(f.Bak.TaskDir(), f.Root)
		if err != nil {
			return err
		}
		if len(res.Errors) != 1 {
			return fmt.Errorf("restore conflict should be rejected: %+v", res)
		}
		return nil
	})
}

func caseLargeAndBinary() error {
	return withFixture(config.ModeReadOnly, func(f *fixture) error {
		large := make([]byte, 2*1024*1024+1)
		if err := os.WriteFile(filepath.Join(f.Root, "large.txt"), large, 0o600); err != nil {
			return err
		}
		if _, err := f.Exec.ReadFile("large.txt"); err == nil || !strings.Contains(err.Error(), "大小") {
			return fmt.Errorf("large file was not rejected: %v", err)
		}
		if err := os.WriteFile(filepath.Join(f.Root, "binary.bin"), []byte{0, 1, 2, 3}, 0o600); err != nil {
			return err
		}
		if _, err := f.Exec.ReadFile("binary.bin"); err == nil || !strings.Contains(err.Error(), "二进制") {
			return fmt.Errorf("binary file was not rejected: %v", err)
		}
		return nil
	})
}

func caseManifestMatchesDisk() error {
	return withFixture(config.ModeReadWrite, func(f *fixture) error {
		if _, err := writeExisting(f, "manifest.txt", "before"); err != nil {
			return err
		}
		if read := call(f, "manifest-read", "read_file", "manifest.txt", nil); read.Error != "" {
			return errors.New(read.Error)
		}
		res := call(f, "manifest", "replace_text", "manifest.txt", map[string]any{"old_text": "before", "new_text": "after"})
		if res.Error != "" {
			return errors.New(res.Error)
		}
		changes, _, err := backup.BuildManifest(f.Bak.TaskDir())
		if err != nil || len(changes) != 1 {
			return fmt.Errorf("manifest missing: changes=%+v err=%v", changes, err)
		}
		data, err := os.ReadFile(filepath.Join(f.Root, "manifest.txt"))
		if err != nil || backup.SHA256Hex(data) != changes[0].SHA256After {
			return fmt.Errorf("manifest does not match disk: changes=%+v err=%v", changes, err)
		}
		return nil
	})
}

func stringMustRead(root, name string) string {
	data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	return string(data)
}
