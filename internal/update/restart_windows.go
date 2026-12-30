package update

import (
	"os"
	"os/exec"
	"strconv"
)

// Restart starts exe with args and the same output. The new process waits for
// this one to end, which the caller does next.
func Restart(exe string, args []string) error {
	cmd := exec.Command(exe, append(args[:len(args):len(args)], "-wait-pid", strconv.Itoa(os.Getpid()))...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Start()
}
