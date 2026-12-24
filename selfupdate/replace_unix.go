//go:build !windows

package selfupdate

import (
	"fmt"
	"os"
	"syscall"
)

func replaceBinary(tmpPath, targetPath string) error {
	if err := os.Chmod(tmpPath, 0755); err != nil {
		return fmt.Errorf("failed to set executable permissions: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("failed to atomically replace binary: %w", err)
	}
	return nil
}

func restartBinary(targetPath string) error {
	return syscall.Exec(targetPath, os.Args, os.Environ())
}
