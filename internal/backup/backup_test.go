package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackupManifestAndRestoreGuard(t *testing.T) {
	taskDir := t.TempDir()
	workDir := t.TempDir()
	mgr, err := NewManager(taskDir)
	if err != nil {
		t.Fatal(err)
	}

	orig := []byte("original-content\n")
	updated := []byte("modified-content\n")
	target := filepath.Join(workDir, "doc.txt")
	if err := os.WriteFile(target, updated, 0o600); err != nil {
		t.Fatal(err)
	}

	key, beforeSHA, err := mgr.SaveBackup("doc.txt", orig)
	if err != nil {
		t.Fatalf("SaveBackup 失败: %v", err)
	}
	// Saving a second backup keeps the task-initial original bytes.
	if _, _, err := mgr.SaveBackup("doc.txt", []byte("intermediate")); err != nil {
		t.Fatal(err)
	}
	afterSHA := SHA256Hex(updated)
	if err := mgr.AppendAudit(AuditEntry{
		Tool:         "write_file",
		Path:         "doc.txt",
		Action:       "modified",
		SHA256Before: beforeSHA,
		SHA256After:  afterSHA,
		Backup:       true,
		BackupKey:    key,
		Allowed:      true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.AppendAudit(AuditEntry{
		Tool:      "run_command",
		Path:      "",
		Action:    "denied",
		Allowed:   false,
		ErrorCode: "tool_disabled",
		Error:     "disabled",
	}); err != nil {
		t.Fatal(err)
	}

	changes, denied, err := BuildManifest(taskDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Action != "modified" || !changes[0].Backup {
		t.Fatalf("改动清单异常: %+v", changes)
	}
	if len(denied) != 1 || denied[0].ErrorCode != "tool_disabled" {
		t.Fatalf("拒绝清单异常: %+v", denied)
	}

	// Restore succeeds when current file matches afterSHA.
	res, err := Restore(taskDir, workDir)
	if err != nil || len(res.Restored) != 1 || len(res.Errors) != 0 {
		t.Fatalf("Restore 失败: res=%+v err=%v", res, err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != string(orig) {
		t.Fatalf("恢复内容不一致: %q", string(got))
	}

	// Restore refuses overwrite if user modified the file after the task.
	if err := os.WriteFile(target, []byte("user-newer-edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res2, err := Restore(taskDir, workDir)
	if err != nil || len(res2.Restored) != 0 || len(res2.Errors) != 1 {
		t.Fatalf("应拒绝覆盖用户新改动: res=%+v err=%v", res2, err)
	}

	// Regression: Restore must refuse hardlinked target files.
	if err := os.WriteFile(target, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	hl := filepath.Join(outside, "link.txt")
	if err := os.Link(target, hl); err == nil {
		res3, err := Restore(taskDir, workDir)
		if err != nil || len(res3.Restored) != 0 || len(res3.Errors) != 1 {
			t.Fatalf("应拒绝恢复多硬链接目标: res=%+v err=%v", res3, err)
		}
	}
}
