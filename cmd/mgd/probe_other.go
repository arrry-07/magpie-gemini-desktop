//go:build !windows

package main

import "os"

func checkOpenedFileSafe(*os.File, string, bool) error {
	return nil
}
