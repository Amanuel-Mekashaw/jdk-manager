package link

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ReadCurrentTarget returns the resolved target directory of linkPath, or "" if unset.
func ReadCurrentTarget(linkPath string) (string, error) {
	if _, err := os.Lstat(linkPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if target, err := os.Readlink(linkPath); err == nil && target != "" {
		target = strings.TrimPrefix(target, `\??\`)
		target = strings.TrimPrefix(target, `\\?\`)
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(linkPath), target)
		}
		return filepath.Clean(target), nil
	}
	resolved, err := filepath.EvalSymlinks(linkPath)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

// RemoveLink removes an existing symlink or Windows directory junction without deleting the target's contents.
func RemoveLink(linkPath string) error {
	if _, err := os.Lstat(linkPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return os.Remove(linkPath)
}
