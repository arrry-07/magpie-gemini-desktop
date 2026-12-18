//go:build windows

package source

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modKernel32Source             = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandleW = modKernel32Source.NewProc("GetFinalPathNameByHandleW")
)

func finalPathForFile(f *os.File) (string, error) {
	buf := make([]uint16, 1024)
	r, _, err := procGetFinalPathNameByHandleW.Call(
		f.Fd(),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0,
	)
	if r == 0 {
		return "", err
	}
	if int(r) >= len(buf) {
		buf = make([]uint16, r+1)
		r, _, err = procGetFinalPathNameByHandleW.Call(
			f.Fd(),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
		)
		if r == 0 {
			return "", err
		}
	}
	p := syscall.UTF16ToString(buf[:r])
	return strings.TrimPrefix(p, `\\?\`), nil
}

func checkNotGoogleAccountsFile(cleaned string, f *os.File) error {
	// 1. 拒绝去除末尾点/空格后的 google_accounts.json 别名。
	rawBase := strings.ToLower(strings.TrimRight(filepath.Base(cleaned), ". "))
	if rawBase == "google_accounts.json" {
		return errors.New("拒绝导入 google_accounts.json：它不是令牌来源")
	}
	// 2. 通过句柄取得 Windows 规范长路径（拦截 8.3 短名与符号链接）。
	finalPath, err := finalPathForFile(f)
	if err != nil {
		return errors.New("无法解析凭据文件真实路径")
	}
	finalBase := strings.ToLower(strings.TrimRight(filepath.Base(finalPath), ". "))
	if finalBase == "google_accounts.json" {
		return errors.New("拒绝导入 google_accounts.json：规范路径指向账号索引文件")
	}
	// 3. 用 FileInfo 同源比对拦截同目录及默认 .gemini 目录的硬链接（仅 Stat 元数据，绝不读内容）。
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	candidates := []string{
		filepath.Join(filepath.Dir(finalPath), "google_accounts.json"),
		filepath.Join(filepath.Dir(cleaned), "google_accounts.json"),
	}
	if home, herr := os.UserHomeDir(); herr == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".gemini", "google_accounts.json"))
	}
	for _, cand := range candidates {
		if cfi, serr := os.Stat(cand); serr == nil && os.SameFile(fi, cfi) {
			return errors.New("拒绝导入 google_accounts.json：目标文件与账号索引文件指向同一文件")
		}
	}
	return nil
}
