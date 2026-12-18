//go:build !windows

package config

import "os"

func replaceAtomic(src, dst string) error {
	return os.Rename(src, dst)
}
