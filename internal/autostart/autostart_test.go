package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallStatusUninstallAreIdempotentInInjectedDirectory(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "mgd.exe")

	installed, err := Status(dir)
	if err != nil || installed {
		t.Fatalf("初始状态异常: installed=%v err=%v", installed, err)
	}
	if err := Install(dir, executable); err != nil {
		t.Fatal(err)
	}
	if err := Install(dir, executable); err != nil {
		t.Fatalf("重复安装应幂等: %v", err)
	}
	installed, err = Status(dir)
	if err != nil || !installed {
		t.Fatalf("安装后状态异常: installed=%v err=%v", installed, err)
	}
	data, err := os.ReadFile(EntryPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `start "" "`+executable+`" serve`) {
		t.Fatalf("自启脚本内容异常: %q", string(data))
	}
	if err := Uninstall(dir); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(dir); err != nil {
		t.Fatalf("重复卸载应幂等: %v", err)
	}
	installed, err = Status(dir)
	if err != nil || installed {
		t.Fatalf("卸载后仍有残留: installed=%v err=%v", installed, err)
	}
}

func TestInstallRejectsUnsafeExecutablePath(t *testing.T) {
	if err := Install(t.TempDir(), "mgd\"\r\n.exe"); err == nil {
		t.Fatal("不安全程序路径应被拒绝")
	}
}

func TestInstallAndUninstallDoNotReplaceForeignEntry(t *testing.T) {
	dir := t.TempDir()
	target := EntryPath(dir)
	if err := os.WriteFile(target, []byte("foreign\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Install(dir, filepath.Join(dir, "mgd.exe")); err == nil {
		t.Fatal("不应覆盖外部自启项")
	}
	if err := Uninstall(dir); err == nil {
		t.Fatal("不应删除外部自启项")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "foreign\r\n" {
		t.Fatalf("外部自启项被修改: err=%v data=%q", err, data)
	}
}

func TestOperationsRejectSymlinkedDirectory(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	linkDir := filepath.Join(root, "link")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("当前系统不允许建立符号链接: %v", err)
	}
	if err := Install(linkDir, filepath.Join(root, "mgd.exe")); err == nil {
		t.Fatal("安装不应跟随符号链接目录")
	}
	if _, err := Status(linkDir); err == nil {
		t.Fatal("状态检查不应跟随符号链接目录")
	}
	if err := Uninstall(linkDir); err == nil {
		t.Fatal("卸载不应跟随符号链接目录")
	}
}
