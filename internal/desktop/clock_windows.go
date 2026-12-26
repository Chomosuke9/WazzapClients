package desktop

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// twelveHour reads the short time format of Settings > Time & language >
// Language & region, which the taskbar's clock goes by. The registry has it
// at once when it changes, while a process keeps what GetLocaleInfo told it.
func twelveHour() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\International`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("sShortTime")
	return err == nil && twelveHourFormat(v)
}

// twelveHourFormat reports whether a Windows time format, such as "h:mm tt"
// or "HH:mm", has the 12-hour clock's h. Text in quotes isn't part of it.
func twelveHourFormat(f string) bool {
	for i, part := range strings.Split(f, "'") {
		if i%2 == 0 && strings.ContainsAny(part, "hH") {
			return strings.Contains(part, "h") && !strings.Contains(part, "H")
		}
	}
	return false
}
