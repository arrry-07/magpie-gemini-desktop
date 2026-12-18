//go:build windows

package config

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	modKernel32Cfg = syscall.NewLazyDLL("kernel32.dll")
	procMoveFileEx = modKernel32Cfg.NewProc("MoveFileExW")
)

const (
	cfgMoveReplaceExisting = 0x1
	cfgMoveWriteThrough    = 0x8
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
	r, _, callErr := procMoveFileEx.Call(
		uintptr(unsafe.Pointer(sp)),
		uintptr(unsafe.Pointer(dp)),
		uintptr(cfgMoveReplaceExisting|cfgMoveWriteThrough),
	)
	if r == 0 {
		return fmt.Errorf("原子替换配置失败: %w", callErr)
	}
	return nil
}
