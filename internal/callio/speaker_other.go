//go:build !windows && !linux && !freebsd && !openbsd && !netbsd

package callio

import (
	"errors"
	"os/exec"
	"runtime"
)

// OpenEffects returns nil: no effects here.
func OpenEffects() *Effects { return nil }

func openOutput(string) (output, error) {
	return nil, errors.New("calls aren't supported on this system yet")
}

func hideWindow(*exec.Cmd) {}

// systemCameras lists the system's cameras; none are listed here, and the
// first one is used.
func systemCameras() []string { return nil }

func systemInput(string) ([]string, error) {
	if runtime.GOOS == "darwin" {
		return []string{"-f", "avfoundation", "-framerate", "30", "-video_size", "640x480", "-i", "0"}, nil
	}
	return nil, errors.New("the camera isn't supported on this system yet")
}
