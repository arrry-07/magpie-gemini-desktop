//go:build !windows

package config

import (
	"fmt"
	"os"
	"path/filepath"
)

type Lock struct {
	path string
	f    *os.File
}

func AcquireLock(stateDir, name string) (*Lock, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(stateDir, name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("实例锁 %s 已被其他进程占用: %w", name, err)
	}
	return &Lock{path: p, f: f}, nil
}

func (l *Lock) Release() error {
	if l == nil {
		return nil
	}
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
	if l.path != "" {
		_ = os.Remove(l.path)
		l.path = ""
	}
	return nil
}
