//go:build windows

package config

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	modKernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modKernel32.NewProc("LockFileEx")
	procUnlockFileEx = modKernel32.NewProc("UnlockFileEx")
)

const lockfileExclusiveLock = 0x00000002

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

	var ol syscall.Overlapped
	r1, _, err := procLockFileEx.Call(
		f.Fd(),
		uintptr(lockfileExclusiveLock),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	if r1 == 0 {
		f.Close()
		return nil, err
	}

	return func() {
		var unlockOl syscall.Overlapped
		_, _, _ = procUnlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&unlockOl)))
		_ = f.Close()
	}, nil
}
