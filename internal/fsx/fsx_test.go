package fsx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAttackSuiteMatchesArchitectureSection6(t *testing.T) {
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	// Create a sensitive file and a hardlink to outsideFile
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("API=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "credentials-long.json"), []byte(`{"x":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	hlPath := filepath.Join(root, "linked.txt")
	hasHardlink := os.Link(outsideFile, hlPath) == nil

	exec, err := NewExecutor(root, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()

	blockedReads := []string{
		`..\secret.txt`,
		`../secret.txt`,
		outsideFile,
		`\\server\share\a.txt`,
		`NUL`,
		`COM1`,
		`a.txt:ads`,
		`x.txt.`,
		`x.txt `,
		`.env`,
		`.ENV`,
		`credentials-long.json`,
	}
	if hasHardlink {
		blockedReads = append(blockedReads, "linked.txt")
	}
	for _, p := range blockedReads {
		if _, err := exec.ReadFile(p); err == nil {
			t.Fatalf("越权/敏感读取 %q 必须被拒绝", p)
		}
	}

	// Protected directories blocked for write
	for _, p := range []string{".git/config", ".github/workflows/ci.yml", ".vscode/tasks.json", ".claude/settings.json", ".codex/config.toml"} {
		if _, err := exec.WriteFile(p, "evil", "", nil); err == nil {
			t.Fatalf("受保护路径写入 %q 必须被拒绝", p)
		}
	}
}

func TestBackupFailurePreventsOverwriteAndConflictDetection(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	exec, err := NewExecutor(root, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()

	rr, err := exec.ReadFile("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	// Missing/stale SHA rejected (FR-23)
	if _, err := exec.WriteFile("a.txt", "new", "bad-sha", func(string, []byte) (string, string, error) {
		return "k", "s", nil
	}); err == nil {
		t.Fatalf("指纹不匹配必须拒绝写入")
	}
	// Backup failure prevents overwrite (FR-22)
	if _, err := exec.WriteFile("a.txt", "new", rr.SHA256, func(string, []byte) (string, string, error) {
		return "", "", errors.New("disk full")
	}); err == nil {
		t.Fatalf("备份失败必须中止写入")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "original" {
		t.Fatalf("备份失败后原文件被修改: %q", string(got))
	}
}

func TestEncodingBOMAndCRLFPreservedOnReplace(t *testing.T) {
	root := t.TempDir()
	// UTF-8 BOM + CRLF
	orig := append([]byte{0xEF, 0xBB, 0xBF}, []byte("line1\r\nhello\r\nline3\r\n")...)
	target := filepath.Join(root, "bom.txt")
	if err := os.WriteFile(target, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	exec, err := NewExecutor(root, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()

	rr, err := exec.ReadFile("bom.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.ReplaceText("bom.txt", "hello", "world", rr.SHA256, func(string, []byte) (string, string, error) {
		return "bak1", rr.SHA256, nil
	}); err != nil {
		t.Fatalf("ReplaceText 失败: %v", err)
	}
	got, _ := os.ReadFile(target)
	want := append([]byte{0xEF, 0xBB, 0xBF}, []byte("line1\r\nworld\r\nline3\r\n")...)
	if !bytes.Equal(got, want) {
		t.Fatalf("BOM/CRLF 往返未保留:\ngot =%q\nwant=%q", got, want)
	}
}

func TestRejectsBinaryEdit(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte{0x00, 0x01, 0x02, 0xFF}, 0o600); err != nil {
		t.Fatal(err)
	}
	exec, err := NewExecutor(root, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()
	if _, err := exec.ReadFile("bin.dat"); err == nil {
		t.Fatalf("二进制文件应拒绝按文本读取/编辑")
	}
}
