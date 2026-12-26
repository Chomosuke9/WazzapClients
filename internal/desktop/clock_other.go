//go:build !windows && !darwin

package desktop

import (
	"os"
	"os/exec"
	"strings"
)

// twelveHour reads GNOME's clock setting under GNOME, and elsewhere goes by
// the locale times are written in (KDE's setting is one: it sets LC_TIME).
// Other desktops may have GNOME's setting too, but only at its default.
func twelveHour() bool {
	if strings.Contains(strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP")), "GNOME") {
		if out, err := exec.Command("gsettings", "get", "org.gnome.desktop.interface", "clock-format").Output(); err == nil {
			return strings.Contains(string(out), "12h")
		}
	}
	for _, k := range []string{"LC_ALL", "LC_TIME", "LANG"} { // as POSIX reads them
		if v := os.Getenv(k); v != "" {
			return localeTwelveHour(v)
		}
	}
	return false
}
