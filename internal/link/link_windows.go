//go:build windows

package link

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// SetCurrent creates or updates an NTFS directory junction at linkPath pointing to targetDir.
// Directory junctions work without Administrator privileges or Developer Mode on Windows.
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

	cmd := exec.Command("cmd", "/c", "mklink", "/J", linkPath, absTarget)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("mklink /J failed: %w (%s)", err, string(out))
	}
	return nil
}
