//go:build !windows

package fsx

import (
	"os"
	"path/filepath"
)

func inspectHandle(f *os.File, rootDir string, _ bool) (string, error) {
	resolved, err := filepath.EvalSymlinks(f.Name())
	if err != nil {
		return filepath.ToSlash(f.Name()), nil
	}
	rel, err := filepath.Rel(rootDir, resolved)
	if err != nil {
		return filepath.ToSlash(f.Name()), nil
	}
	return filepath.ToSlash(rel), nil
}

func replaceAtomic(src, dst string) error {
	return os.Rename(src, dst)
}
