//go:build unix

package files

import (
	"errors"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// renameAt moves fromDir/fromName to toDir/toName with renameat(2). The
// directories are open file descriptors (the data-root side is obtained
// through os.Root), so no path outside the root is ever resolved by name.
func renameAt(fromDir *os.File, fromName string, toDir *os.File, toName string) error {
	err := unix.Renameat(int(fromDir.Fd()), fromName, int(toDir.Fd()), toName)
	runtime.KeepAlive(fromDir)
	runtime.KeepAlive(toDir)
	if err != nil {
		return &os.LinkError{Op: "renameat", Old: fromName, New: toName, Err: err}
	}
	return nil
}

func isCrossDevice(err error) bool { return errors.Is(err, unix.EXDEV) }

// freeSpace returns the bytes available to unprivileged users at path.
func freeSpace(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// sameDevice reports whether two paths are on the same filesystem.
func sameDevice(a, b string) bool {
	var sa, sb unix.Stat_t
	if unix.Stat(a, &sa) != nil || unix.Stat(b, &sb) != nil {
		return false
	}
	return sa.Dev == sb.Dev
}
