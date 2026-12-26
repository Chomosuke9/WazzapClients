package desktop

import (
	"os/exec"
	"strings"
)

// twelveHour reads System Settings > General > Date & Time > "24-hour
// time", which is kept only once it differs from the region's own clock.
func twelveHour() bool {
	read := func(key string) string {
		out, _ := exec.Command("defaults", "read", "-g", key).Output()
		return strings.TrimSpace(string(out))
	}
	switch {
	case read("AppleICUForce24HourTime") == "1":
		return false
	case read("AppleICUForce12HourTime") == "1":
		return true
	}
	return localeTwelveHour(read("AppleLocale"))
}
