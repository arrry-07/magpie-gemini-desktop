package autostart

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const entryName = "magpie-gemini-desktop.cmd"

// DefaultStartupDir 返回当前用户级 Windows Startup 目录，不需要管理员权限。
func DefaultStartupDir() (string, error) {
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"), nil
	}
	if runtime.GOOS == "windows" {
		return "", errors.New("未找到当前用户 APPDATA，无法定位 Startup 目录")
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"), nil
}

// EntryPath 返回注入目录下的唯一自启项路径。
func EntryPath(dir string) string {
	return filepath.Join(dir, entryName)
}

// Status 检查自启项是否存在。链接或非普通文件会被拒绝。
func Status(dir string) (bool, error) {
	safeDir, err := safeDirectory(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(EntryPath(safeDir))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false, errors.New("自启项不是安全的普通文件")
	}
	return true, nil
}

// Install 创建或幂等更新当前用户级自启项。
func Install(dir, executable string) error {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(executable) == "" {
		return errors.New("自启目录和程序路径不能为空")
	}
	if strings.ContainsAny(executable, "\r\n\"&<>|^%!()") {
		return errors.New("程序路径包含不安全字符")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	safeDir, err := safeDirectory(dir)
	if err != nil {
		return err
	}
	target := EntryPath(safeDir)
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("拒绝覆盖非普通自启项")
		}
		existing, readErr := os.ReadFile(target)
		if readErr != nil {
			return readErr
		}
		if bytes.HasPrefix(existing, []byte("@rem managed-by-mgd\r\n")) {
			return nil
		}
		return errors.New("已有同名自启项不是 mgd 创建，拒绝覆盖")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(safeDir, ".mgd-autostart-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if _, err := tmp.WriteString(script(executable)); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// Uninstall 删除本项目创建的当前用户级自启项。
func Uninstall(dir string) error {
	safeDir, err := safeDirectory(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(safeDir)
	if err != nil {
		return err
	}
	defer root.Close()
	const name = entryName
	info, err := os.Lstat(filepath.Join(safeDir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("拒绝删除非普通自启项")
	}
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	data, readErr := io.ReadAll(file)
	_ = file.Close()
	if readErr != nil {
		return readErr
	}
	if !bytes.HasPrefix(data, []byte("@rem managed-by-mgd\r\n")) {
		return errors.New("同名自启项不是 mgd 创建，拒绝删除")
	}
	if err := root.Remove(name); err != nil {
		return fmt.Errorf("删除自启项失败: %w", err)
	}
	return nil
}

func script(executable string) string {
	return "@rem managed-by-mgd\r\n@echo off\r\nstart \"\" \"" + executable + "\" serve\r\n"
}

func safeDirectory(dir string) (string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(absDir)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", errors.New("自启目录不是安全的普通目录")
	}
	canonical, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(filepath.Clean(canonical), filepath.Clean(absDir)) {
			return "", errors.New("自启目录包含符号链接，拒绝操作")
		}
	} else if filepath.Clean(canonical) != filepath.Clean(absDir) {
		return "", errors.New("自启目录包含符号链接，拒绝操作")
	}
	return canonical, nil
}
