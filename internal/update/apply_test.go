package update

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A release that can't run here doesn't take the place of the one that does.
func TestApplyDoesntRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("it isn't tried there")
	}
	exe := filepath.Join(t.TempDir(), "app")
	put := func(path, s string) {
		if err := os.WriteFile(path, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put(exe, "old")
	put(Staged(exe), "#!/bin/sh\necho 'error while loading shared libraries: libEGL.so.1' >&2\nexit 127\n")
	if err := Apply(exe); !errors.Is(err, ErrDoesntRun) {
		t.Errorf("it says %v", err)
	}
	if s, _ := os.ReadFile(exe); string(s) != "old" {
		t.Error("the one that runs is gone")
	}
	works := "#!/bin/sh\n[ \"$1\" = -h ]\n"
	put(Staged(exe), works)
	if err := Apply(exe); err != nil {
		t.Fatal(err)
	}
	if s, _ := os.ReadFile(exe); string(s) != works {
		t.Error("the new one isn't in place")
	}
}
