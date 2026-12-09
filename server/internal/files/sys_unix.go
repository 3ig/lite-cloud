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

// DiskUsage reports the filesystem holding path: its size, the bytes in use,
// and the bytes still free for us to write. free leaves out space reserved for
// root, so used + free can be less than total.
func DiskUsage(path string) (total, used, free uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, 0, err
	}
	bs := uint64(st.Bsize)
	total = uint64(st.Blocks) * bs
	used = total - uint64(st.Bfree)*bs
	free = uint64(st.Bavail) * bs
	return total, used, free, nil
}

// freeSpace returns the bytes free for us to write on path's filesystem.
func freeSpace(path string) (uint64, error) {
	_, _, free, err := DiskUsage(path)
	return free, err
}

// sameDevice reports whether two paths are on the same filesystem.
func sameDevice(a, b string) bool {
	var sa, sb unix.Stat_t
	if unix.Stat(a, &sa) != nil || unix.Stat(b, &sb) != nil {
		return false
	}
	return sa.Dev == sb.Dev
}
