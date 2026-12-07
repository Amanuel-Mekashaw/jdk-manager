//go:build !windows

package link

import (
	"fmt"
	"os"
	"path/filepath"
)

// SetCurrent creates or updates a symlink at linkPath pointing to targetDir.
func SetCurrent(linkPath, targetDir string) error {
	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		return err
	}
	if err := RemoveLink(linkPath); err != nil {
		return fmt.Errorf("failed to remove existing link %s: %w", linkPath, err)
	}
	return os.Symlink(absTarget, linkPath)
}
