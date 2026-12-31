//go:build windows

package reconcile

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func lockFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	handle, region := windows.Handle(f.Fd()), &windows.Overlapped{}
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, region); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return func() {
		_ = windows.UnlockFileEx(handle, 0, 1, 0, region)
		_ = f.Close()
	}, nil
}
