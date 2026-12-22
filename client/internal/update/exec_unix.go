//go:build unix

package update

import (
	"fmt"
	"os"
	"syscall"
)

// Restart replaces the current process with the binary at exe, keeping the PID, arguments and environment,
// so it works the same under launchd, systemd or a terminal.
func Restart(exe string) error {
	return syscall.Exec(exe, os.Args, os.Environ())
}

func ownedByMe(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%w: %s is owned by uid %d", ErrNotWritable, path, st.Uid)
	}
	return nil
}
