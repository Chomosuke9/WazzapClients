//go:build !windows

package update

import (
	"os"
	"syscall"
)

// Restart runs exe in the place of this process, with args and the same
// process ID, terminal and output: what watches over the process, such as
// systemd, doesn't see it end. It returns only if it can't.
func Restart(exe string, args []string) error {
	return syscall.Exec(exe, append([]string{exe}, args...), os.Environ())
}
