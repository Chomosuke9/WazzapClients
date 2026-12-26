package desktop

import "testing"

func TestTwelveHourFormat(t *testing.T) {
	for f, want := range map[string]bool{
		"h:mm tt": true, "hh:mm tt": true, "tt h:mm": true,
		"HH:mm": false, "H:mm": false, "HH'h'mm": false, "HH.mm": false, "'kl. 'H:mm": false, "": false,
	} {
		if got := twelveHourFormat(f); got != want {
			t.Errorf("%q: %v, want %v", f, got, want)
		}
	}
}
