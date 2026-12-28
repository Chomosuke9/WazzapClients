package remote

import (
	"strings"
	"testing"
)

func TestNames(t *testing.T) {
	for in, want := range map[string][2]string{ // on Linux, on Windows
		"notes.pdf":                    {"notes.pdf", "notes.pdf"},
		`C:\x\notes.pdf`:               {"notes.pdf", "notes.pdf"},
		"Shot 2026-12-29 09:30:01.png": {"Shot 2026-12-29 09:30:01.png", "Shot 2026-12-29 09_30_01.png"},
		"Why?.txt":                     {"Why?.txt", "Why_.txt"},
		"end. ":                        {"end. ", "end"},
		"":                             {"file", "file"},
		"..":                           {"file", "file"},
	} {
		if a, b := fileName(in, false), fileName(in, true); a != want[0] || b != want[1] {
			t.Errorf("%q: %q and %q, not %q", in, a, b, want)
		}
	}
	if n := fileName(strings.Repeat("漢", 200)+".pdf", false); len(n) > 255 || !strings.HasSuffix(n, "漢.pdf") {
		t.Errorf("%d bytes: %s", len(n), n)
	}
}
