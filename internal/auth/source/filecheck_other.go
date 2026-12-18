//go:build !windows

package source

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func checkNotGoogleAccountsFile(cleaned string, f *os.File) error {
	rawBase := strings.ToLower(strings.TrimRight(filepath.Base(cleaned), ". "))
	if rawBase == "google_accounts.json" {
		return errors.New("拒绝导入 google_accounts.json：它不是令牌来源")
	}
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		if strings.ToLower(strings.TrimRight(filepath.Base(resolved), ". ")) == "google_accounts.json" {
			return errors.New("拒绝导入 google_accounts.json：规范路径指向账号索引文件")
		}
	}
	if fi, err := f.Stat(); err == nil {
		cand := filepath.Join(filepath.Dir(cleaned), "google_accounts.json")
		if cfi, serr := os.Stat(cand); serr == nil && os.SameFile(fi, cfi) {
			return errors.New("拒绝导入 google_accounts.json：目标文件与账号索引文件指向同一文件")
		}
	}
	return nil
}
