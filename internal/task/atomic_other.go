//go:build !windows

package task

import "os"

func replaceAtomic(src, dst string) error { return os.Rename(src, dst) }
