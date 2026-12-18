//go:build windows

package backup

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
	modKernel32Bak            = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathByHdlBak  = modKernel32Bak.NewProc("GetFinalPathNameByHandleW")
	procMoveFileExBak         = modKernel32Bak.NewProc("MoveFileExW")
)

const (
	bakMoveReplaceExisting = 0x1
	bakMoveWriteThrough    = 0x8
)

func verifyRestoreHandle(f *os.File, rootDir string) error {
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); err != nil {
		return errors.New("无法检查恢复目标句柄信息")
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("拒绝恢复到符号链接或重解析点")
	}
	if info.NumberOfLinks > 1 {
		return errors.New("拒绝恢复到多硬链接文件")
	}
	buf := make([]uint16, 1024)
	r, _, _ := procGetFinalPathByHdlBak.Call(
		f.Fd(),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0,
	)
	if r == 0 {
		return errors.New("无法解析恢复目标规范路径")
	}
	if int(r) >= len(buf) {
		buf = make([]uint16, r+1)
		r, _, _ = procGetFinalPathByHdlBak.Call(
			f.Fd(),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
		)
		if r == 0 {
			return errors.New("无法解析恢复目标规范路径")
		}
	}
	finalPath := strings.TrimPrefix(syscall.UTF16ToString(buf[:r]), `\\?\`)
	cleanRoot := strings.TrimRight(filepath.Clean(rootDir), `\`)
	cleanFinal := filepath.Clean(finalPath)
	lRoot, lFinal := strings.ToLower(cleanRoot), strings.ToLower(cleanFinal)
	if lFinal != lRoot && !strings.HasPrefix(lFinal, lRoot+`\`) {
		return errors.New("恢复目标规范路径越出授权目录")
	}
	return nil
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
	r, _, callErr := procMoveFileExBak.Call(
		uintptr(unsafe.Pointer(sp)),
		uintptr(unsafe.Pointer(dp)),
		uintptr(bakMoveReplaceExisting|bakMoveWriteThrough),
	)
	if r == 0 {
		return fmt.Errorf("原子替换失败: %w", callErr)
	}
	return nil
}
