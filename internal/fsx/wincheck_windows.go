//go:build windows

package fsx

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modKernel32FSX              = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHdl   = modKernel32FSX.NewProc("GetFinalPathNameByHandleW")
	procMoveFileExFSX           = modKernel32FSX.NewProc("MoveFileExW")
)

const (
	fsxMoveReplaceExisting = 0x1
	fsxMoveWriteThrough    = 0x8
)

// inspectHandle 返回打开句柄的规范长路径（不含 \\?\ 前缀），并拦截重解析点与硬链接（架构 §6.1）。
func inspectHandle(f *os.File, rootDir string, requireSingleLink bool) (string, error) {
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); err != nil {
		return "", errors.New("无法检查文件句柄信息")
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return "", errors.New("拒绝访问符号链接或重解析点")
	}
	if requireSingleLink && info.NumberOfLinks > 1 {
		return "", errors.New("拒绝访问多硬链接文件")
	}
	buf := make([]uint16, 1024)
	r, _, _ := procGetFinalPathNameByHdl.Call(
		f.Fd(),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0,
	)
	if r == 0 {
		return "", errors.New("无法解析句柄规范路径")
	}
	if int(r) >= len(buf) {
		buf = make([]uint16, r+1)
		r, _, _ = procGetFinalPathNameByHdl.Call(
			f.Fd(),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
		)
		if r == 0 {
			return "", errors.New("无法解析句柄规范路径")
		}
	}
	finalPath := strings.TrimPrefix(syscall.UTF16ToString(buf[:r]), `\\?\`)
	cleanRoot := strings.TrimRight(filepath.Clean(rootDir), `\`)
	cleanFinal := filepath.Clean(finalPath)
	lRoot, lFinal := strings.ToLower(cleanRoot), strings.ToLower(cleanFinal)
	if lFinal != lRoot && !strings.HasPrefix(lFinal, lRoot+`\`) {
		return "", errors.New("规范路径越出授权文件夹")
	}
	rel, err := filepath.Rel(cleanRoot, cleanFinal)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

func replaceAtomic(src, dst string) error {
	sp, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	dp, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	r, _, callErr := procMoveFileExFSX.Call(
		uintptr(unsafe.Pointer(sp)),
		uintptr(unsafe.Pointer(dp)),
		uintptr(fsxMoveReplaceExisting|fsxMoveWriteThrough),
	)
	if r == 0 {
		return fmt.Errorf("原子替换文件失败: %w", callErr)
	}
	return nil
}
