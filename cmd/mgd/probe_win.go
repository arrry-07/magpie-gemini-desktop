//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modKernel32Probe               = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandleWP = modKernel32Probe.NewProc("GetFinalPathNameByHandleW")
)

var sensitiveNames = map[string]bool{
	"google_accounts.json": true,
	"oauth_creds.json":     true,
	"token.dat":            true,
	".env":                 true,
}

func checkOpenedFileSafe(f *os.File, rootDir string, requireSingleLink bool) error {
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); err != nil {
		return errors.New("无法读取文件句柄信息")
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("拒绝访问符号链接或重解析点")
	}
	if requireSingleLink && info.NumberOfLinks > 1 {
		return errors.New("拒绝读取多硬链接文件")
	}
	buf := make([]uint16, 1024)
	r, _, _ := procGetFinalPathNameByHandleWP.Call(
		f.Fd(),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0,
	)
	if r == 0 {
		return errors.New("无法解析句柄规范路径")
	}
	if int(r) >= len(buf) {
		buf = make([]uint16, r+1)
		r, _, _ = procGetFinalPathNameByHandleWP.Call(
			f.Fd(),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
		)
		if r == 0 {
			return errors.New("无法解析句柄规范路径")
		}
	}
	finalPath := strings.TrimPrefix(syscall.UTF16ToString(buf[:r]), `\\?\`)
	cleanRoot := strings.TrimRight(filepath.Clean(rootDir), `\`)
	cleanFinal := filepath.Clean(finalPath)
	if !strings.EqualFold(cleanFinal, cleanRoot) && !strings.HasPrefix(strings.ToLower(cleanFinal), strings.ToLower(cleanRoot)+`\`) {
		return errors.New("规范路径越出授权目录")
	}
	base := strings.ToLower(strings.TrimRight(filepath.Base(cleanFinal), ". "))
	if sensitiveNames[base] || strings.HasPrefix(base, ".env.") {
		return errors.New("拒绝访问敏感文件")
	}
	return nil
}
