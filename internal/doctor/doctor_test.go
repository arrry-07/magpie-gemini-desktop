package doctor

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteBundleProducesRedactedZipAndPreservesInput(t *testing.T) {
	stateDir := t.TempDir()
	taskDir := filepath.Join(stateDir, "tasks", "task-1")
	if err := os.MkdirAll(taskDir, 0o700); err != nil {
		t.Fatal(err)
	}
	taskJSON := `{"task_id":"task-1","status":"succeeded","mode":"rw","prompt":"secret prompt","folder_path":"C:\\` + `Users\\placeholder\\private","updated_at":2}`
	if err := os.WriteFile(filepath.Join(taskDir, "task.json"), []byte(taskJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := BuildReport(Options{
		StateDir:  stateDir,
		Platform:  "windows",
		GoVersion: "go1.test",
		Config:    ConfigSummary{OK: true, FolderCount: 1, FolderModes: []string{"rw"}, Port: 18789, HasAPIToken: true},
		Auth:      AuthSummary{OK: false, Hint: "auth_required"},
		Sources:   []map[string]any{{"source": "browser-oauth", "status": "unknown"}},
		Quota:     "unknown",
		Channel:   "offline",
	})
	if err != nil {
		t.Fatal(err)
	}
	reportBefore, _ := json.Marshal(report)
	target := filepath.Join(t.TempDir(), "doctor.zip")
	if err := WriteBundle(target, report); err != nil {
		t.Fatal(err)
	}
	reportAfter, _ := json.Marshal(report)
	if string(reportBefore) != string(reportAfter) {
		t.Fatal("写诊断包不应修改原始报告")
	}
	zr, err := zip.OpenReader(target)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != 2 {
		t.Fatalf("诊断包条目数量异常: %d", len(zr.File))
	}
	for _, entry := range zr.File {
		rc, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, entry.UncompressedSize64)
		_, _ = rc.Read(buf)
		_ = rc.Close()
		if strings.Contains(string(buf), "secret prompt") || strings.Contains(string(buf), "folder_path") {
			t.Fatalf("诊断包泄露了任务正文或完整路径: %s", entry.Name)
		}
	}
}

func TestWriteBundleFailsClosedOnSyntheticSecretsAndExistingTarget(t *testing.T) {
	target := filepath.Join(t.TempDir(), "doctor.zip")
	if err := WriteBundle(target, map[string]any{"token": "Bearer " + "abcdefghijkl"}); err == nil {
		t.Fatal("Bearer 合成秘密应拒绝导出")
	} else if !strings.Contains(err.Error(), "脱敏扫描失败") {
		t.Fatalf("错误应说明脱敏扫描失败: %v", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("失败扫描不应写出目标: %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteBundle(filepath.Join(filepath.Dir(target), "doctor.zip"), map[string]any{"ok": true}); err == nil {
		t.Fatal("已有目标应拒绝覆盖")
	}
	for _, secret := range []string{
		`{"client` + "_id" + `":"synthetic-client"}`,
		`{"client` + "_secret" + `":"synthetic-secret"}`,
		`{"email":"person` + "@example.test" + `"}`,
		`{"value":"` + string([]byte{92}) + `u0042earer abcdefghijkl"}`,
	} {
		candidate := filepath.Join(t.TempDir(), "secret.zip")
		if err := WriteBundle(candidate, json.RawMessage(secret)); err == nil {
			t.Fatalf("合成敏感字段应拒绝导出: %s", secret)
		}
	}
}

func TestWriteBundleRejectsSymlinkParent(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	linkDir := filepath.Join(root, "link")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("当前系统不允许建立符号链接: %v", err)
	}
	if err := WriteBundle(filepath.Join(linkDir, "doctor.zip"), map[string]any{"ok": true}); err == nil {
		t.Fatal("符号链接父目录应拒绝写盘")
	}
}
