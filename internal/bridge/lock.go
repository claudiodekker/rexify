package bridge

import (
	"os"
	"path/filepath"
	"syscall"
)

// lockSession waits for the lock that rexify holds while it changes the session's tabs, and returns how to release it.
//
// Programs that start at once would otherwise each open a tab or a session of their own, and a program that is ending
// could close the session just as another one joins it. The system releases the lock when its process ends.
func lockSession() (func(), error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}

	file, err := os.OpenFile(filepath.Join(dir, "rexify.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}

	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()

		return nil, err
	}

	return func() { file.Close() }, nil
}
