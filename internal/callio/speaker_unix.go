//go:build linux || freebsd || openbsd || netbsd

package callio

// Elsewhere than Windows the sound goes to PulseAudio's (or PipeWire's)
// pacat, or ALSA's aplay, through a pipe.

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type pipeOut struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	ch  chan []byte
}

func openOutput(device string) (output, error) {
	r := strconv.Itoa(Rate)
	var cmd *exec.Cmd
	if _, err := exec.LookPath("pacat"); err == nil {
		cmd = exec.Command("pacat", "--playback", "--raw", "--format=s16le", "--rate="+r, "--channels=1",
			"--latency-msec=60", "--client-name=WazzapClients", "--stream-name=Call")
		if device != "" {
			cmd.Args = append(cmd.Args, "--device="+device)
		}
	} else if _, err := exec.LookPath("aplay"); err == nil {
		cmd = exec.Command("aplay", "-q", "-t", "raw", "-f", "S16_LE", "-r", r, "-c", "1")
	} else {
		return nil, errors.New("calls need pacat (PulseAudio or PipeWire) or aplay (ALSA) to play sound")
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &pipeOut{cmd: cmd, in: in, ch: make(chan []byte, 16)}
	go func() {
		for pcm := range p.ch {
			if _, err := in.Write(pcm); err != nil {
				break
			}
		}
		in.Close()
		cmd.Process.Kill()
		cmd.Wait()
		for range p.ch {
		}
	}()
	return p, nil
}

func (p *pipeOut) write(pcm []byte) {
	select {
	case p.ch <- pcm:
	default: // the player is behind: drop
	}
}

func (p *pipeOut) close() { close(p.ch) }

func hideWindow(*exec.Cmd) {}

// v4lCamera is a camera Video4Linux has.
type v4lCamera struct{ name, dev string }

// v4lCameras lists the capture devices, in the order of their numbers.
// A camera has several nodes (its pictures, then their metadata); the
// first, index 0, is the one to open. Two cameras of one name get their
// device after it.
func v4lCameras() []v4lCamera {
	nodes, _ := filepath.Glob("/sys/class/video4linux/video*")
	slices.SortFunc(nodes, func(a, b string) int {
		x, _ := strconv.Atoi(strings.TrimPrefix(filepath.Base(a), "video"))
		y, _ := strconv.Atoi(strings.TrimPrefix(filepath.Base(b), "video"))
		return x - y
	})
	var cams []v4lCamera
	for _, n := range nodes {
		if idx, err := os.ReadFile(filepath.Join(n, "index")); err == nil && strings.TrimSpace(string(idx)) != "0" {
			continue
		}
		dev := "/dev/" + filepath.Base(n)
		name := dev
		if b, err := os.ReadFile(filepath.Join(n, "name")); err == nil && strings.TrimSpace(string(b)) != "" {
			name = strings.TrimSpace(string(b))
		}
		if slices.ContainsFunc(cams, func(c v4lCamera) bool { return c.name == name }) {
			name += " (" + dev + ")"
		}
		cams = append(cams, v4lCamera{name, dev})
	}
	return cams
}

// systemCameras lists the names of the system's cameras, virtual ones (OBS's,
// v4l2loopback's) among them.
func systemCameras() []string {
	var names []string
	for _, c := range v4lCameras() {
		names = append(names, c.name)
	}
	return names
}

// systemInput is ffmpeg's arguments that open the camera called name.
func systemInput(name string) ([]string, error) {
	cams := v4lCameras()
	if len(cams) == 0 {
		return nil, ErrNoCamera
	}
	dev := cams[0].dev
	for _, c := range cams {
		if c.name == name {
			dev = c.dev
		}
	}
	return []string{"-f", "v4l2", "-framerate", "30", "-video_size", "640x480", "-i", dev}, nil
}
