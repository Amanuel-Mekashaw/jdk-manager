//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"syscall"
)

// AcquireLock takes an exclusive advisory lock on <HomeDir>/jdkm.lock.
func (s *Store) AcquireLock() (func(), error) {
	if err := s.EnsureDirs(); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(s.HomeDir, "jdkm.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
