package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A difference is told only when it's 10% or more and the rounds are apart.
func TestChanges(t *testing.T) {
	round := func(app string, peak, flow int) string {
		return fmt.Sprintf(`{"app":%q,"values":{"idle":40,"peak":%d,"catchup":4900,"flow":%d}}`, app, peak, flow)
	}
	file := func(previous, rounds string) string {
		return `{"tag":"v0.71.0","previous":"` + previous + `","date":"2027-01-05T10:00:00Z","background":{"people":128,"talkers":20,"missed":2000,
			"medians":{"v0.70.0":{"idle":40,"peak":80,"catchup":4900,"flow":90},"v0.71.0":{"idle":40,"peak":100,"catchup":4900,"flow":105}},
			"rounds":[` + rounds + `]}}`
	}
	// flow is 17% more at the median, but the two's rounds overlap.
	both := round("v0.70.0", 79, 80) + "," + round("v0.70.0", 80, 90) + "," + round("v0.70.0", 81, 110) + "," +
		round("v0.71.0", 99, 85) + "," + round("v0.71.0", 100, 105) + "," + round("v0.71.0", 101, 115)
	for _, x := range []struct {
		name, data, previous string
		changes              []string
	}{
		{"three rounds", file("v0.70.0", both), "v0.70.0", []string{"25% more memory at most"}},
		{"one round", file("v0.70.0", round("v0.70.0", 80, 90)+","+round("v0.71.0", 100, 105)), "v0.70.0", nil},
		// The older one failed, or couldn't be measured.
		{"alone", file("v0.69.0", both), "", nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "v0.71.0.json")
			if err := os.WriteFile(path, []byte(x.data), 0o600); err != nil {
				t.Fatal(err)
			}
			r, err := readRelease(path)
			if err != nil {
				t.Fatal(err)
			}
			if r.Previous != x.previous || !slices.Equal(r.Changes, x.changes) {
				t.Errorf("next to %q: %q, want %q: %q", r.Previous, r.Changes, x.previous, x.changes)
			}
		})
	}
}
