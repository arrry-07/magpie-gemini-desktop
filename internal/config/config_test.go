package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFolderAuthDefaultsReadOnlyAndRejectsDangerousPaths(t *testing.T) {
	stateDir := t.TempDir()
	workDir := t.TempDir()
	cfg := DefaultConfig()

	entry, err := cfg.AddFolder(workDir, "notes", "", stateDir)
	if err != nil {
		t.Fatalf("AddFolder 失败: %v", err)
	}
	if entry.Mode != ModeReadOnly {
		t.Fatalf("默认授权模式必须为 ro，实际=%s", entry.Mode)
	}
	if err := cfg.Save(stateDir); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	// Overwrite existing config.json cleanly
	if _, err := cfg.AddFolder(workDir, "notes", ModeReadWrite, stateDir); err != nil {
		t.Fatalf("更新授权失败: %v", err)
	}
	if err := cfg.Save(stateDir); err != nil {
		t.Fatalf("覆盖 Save 失败: %v", err)
	}
	loaded, err := Load(stateDir)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if got, ok := loaded.ResolveFolder("notes"); !ok || got.Mode != ModeReadWrite {
		t.Fatalf("读取授权异常: %+v ok=%v", got, ok)
	}

	// Reject state dir, home dir, and filesystem root
	home, _ := os.UserHomeDir()
	dangerous := []string{
		stateDir,
		filepath.Join(stateDir, "sub"),
		home,
		filepath.VolumeName(workDir) + string(os.PathSeparator),
	}
	for _, p := range dangerous {
		if _, err := ValidateFolderPath(p, stateDir); err == nil {
			t.Fatalf("应拒绝危险目录 %q", p)
		}
	}
}

func TestEnsureAPITokenIsStableAndRandom(t *testing.T) {
	cfg := DefaultConfig()
	tok1, created1 := cfg.EnsureAPIToken()
	tok2, created2 := cfg.EnsureAPIToken()
	if !created1 || created2 || len(tok1) != 64 || tok1 != tok2 {
		t.Fatalf("APIToken 行为异常: len=%d created1=%v created2=%v", len(tok1), created1, created2)
	}
}

func TestAcquireLockRejectsConcurrentOwner(t *testing.T) {
	dir := t.TempDir()
	l1, err := AcquireLock(dir, "serve.lock")
	if err != nil {
		t.Fatalf("首次加锁失败: %v", err)
	}
	if _, err := AcquireLock(dir, "serve.lock"); err == nil {
		t.Fatalf("同一排他锁被重复获取")
	}
	if err := l1.Release(); err != nil {
		t.Fatalf("释放锁失败: %v", err)
	}
	l2, err := AcquireLock(dir, "serve.lock")
	if err != nil {
		t.Fatalf("释放后重新加锁失败: %v", err)
	}
	_ = l2.Release()
}
