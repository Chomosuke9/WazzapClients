//go:build linux || freebsd || openbsd || netbsd

package callio

import (
	"os/exec"
	"strings"
)

// The names of the call's microphone and speaker while its effects are
// loaded. They show in the system's sound settings during a call.
const (
	fxSource = "wazzap_call_mic"
	fxSink   = "wazzap_call_out"
)

// OpenEffects loads the sound server's echo canceller for a call, or
// returns nil where there is none (no pactl, plain ALSA, or a server
// without the module), and the call then uses the devices as they are.
func OpenEffects() *Effects {
	if _, err := exec.LookPath("pactl"); err != nil {
		return nil
	}
	unloadEffects() // one left by a call that didn't end well
	// No gain control: the digital one doubled the noise it then had to
	// suppress, and the analog one would turn the system's volume.
	out, err := exec.Command("pactl", "load-module", "module-echo-cancel", "aec_method=webrtc",
		"source_name="+fxSource, "sink_name="+fxSink,
		`aec_args="analog_gain_control=0 digital_gain_control=0 noise_suppression=1 high_pass_filter=1"`,
		"rate=16000", "channels=1").Output()
	id := strings.TrimSpace(string(out))
	if err != nil || id == "" {
		return nil
	}
	return &Effects{mic: fxSource, out: fxSink, close: func() {
		exec.Command("pactl", "unload-module", id).Run()
	}}
}

// unloadEffects unloads every echo canceller that is a call's.
func unloadEffects() {
	out, err := exec.Command("pactl", "list", "modules", "short").Output()
	if err != nil {
		return
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[1] == "module-echo-cancel" && strings.Contains(line, fxSource) {
			exec.Command("pactl", "unload-module", f[0]).Run()
		}
	}
}
