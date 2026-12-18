//go:build windows

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	procLockFileEx   = modKernel32Cfg.NewProc("LockFileEx")
	procUnlockFileEx = modKernel32Cfg.NewProc("UnlockFileEx")
)

const (
	lockfileExclusiveLock   = 0x2
	lockfileFailImmediately = 0x1
)

// Lock 表示一个跨进程排他文件锁句柄（用于 serve 单例和 config 并发更新串行化）。
type Lock struct {
	f *os.File
}

// AcquireLock 尝试非阻塞获取 stateDir 下指定名称的跨进程排他锁。
func AcquireLock(stateDir, name string) (*Lock, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(stateDir, name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	var ol syscall.Overlapped
	r, _, callErr := procLockFileEx.Call(
		f.Fd(),
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	if r == 0 {
		_ = f.Close()
		return nil, fmt.Errorf("实例锁 %s 已被其他进程占用: %w", name, callErr)
	}
	return &Lock{f: f}, nil
}

// Release 释放跨进程排他锁。
func (l *Lock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	var ol syscall.Overlapped
	_, _, _ = procUnlockFileEx.Call(l.f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
	err := l.f.Close()
	l.f = nil
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}
