package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// Staged is where Download puts the new executable for exe.
func Staged(exe string) string { return exe + ".new" }

// old is where Apply moves the running executable on Windows.
func old(exe string) string { return exe + ".old" }

// Apply puts the executable staged next to exe (see Staged) in its place.
// The running process goes on with the old code; start exe again to run
// the new one.
//
// Windows won't overwrite or delete a running executable, but it renames
// one: the old file moves aside to exe+".old", which Cleanup removes once
// it's no longer running. Elsewhere a rename replaces the file in one step.
func Apply(exe string) error {
	staged := Staged(exe)
	if _, err := os.Stat(staged); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := tryRun(staged); err != nil {
			return err
		}
		return os.Rename(staged, exe)
	}
	os.Remove(old(exe)) // left by the update before, if it's not in use
	if err := os.Rename(exe, old(exe)); err != nil {
		return err
	}
	if err := os.Rename(staged, exe); err != nil {
		// Put the running one back, so the app still starts.
		return errors.Join(err, os.Rename(old(exe), exe))
	}
	return nil
}

// ErrDoesntRun is of a release that can't start on this system: a library it
// needs isn't installed, most likely.
var ErrDoesntRun = errors.New("the new version doesn't run on this system")

// tryRun is runs; tests whose releases are made up replace it.
var tryRun = runs

// runs starts exe to have it write its flags out, which it does only once
// the system found all it needs. An app that couldn't start again would leave
// a server without anyone at it for good.
func runs(exe string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "-h").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %w: %.300s", ErrDoesntRun, err, out)
	}
	return nil
}

// Cleanup removes what an update left next to exe: the old executable,
// and a download that never got applied.
func Cleanup(exe string) {
	os.Remove(old(exe))
	os.Remove(Staged(exe))
}
