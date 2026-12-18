//go:build windows

package task

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	modKernel32Task = syscall.NewLazyDLL("kernel32.dll")
	procMoveFileExT = modKernel32Task.NewProc("MoveFileExW")
)

const (
	taskMoveReplaceExisting = 0x1
	taskMoveWriteThrough    = 0x8
)

func replaceAtomic(src, dst string) error {
	sp, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	dp, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	r, _, callErr := procMoveFileExT.Call(
		uintptr(unsafe.Pointer(sp)),
		uintptr(unsafe.Pointer(dp)),
		uintptr(taskMoveReplaceExisting|taskMoveWriteThrough),
	)
	if r == 0 {
		return fmt.Errorf("原子替换 task.json 失败: %w", callErr)
	}
	return nil
}
