//go:build !windows

package backup

import "os"

func verifyRestoreHandle(*os.File, string) error { return nil }

func replaceAtomic(src, dst string) error { return os.Rename(src, dst) }
