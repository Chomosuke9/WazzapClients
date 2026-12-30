package remote

import (
	"math/rand/v2"
	"net"
	"strconv"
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

// The port is free once a server is closed, also one that just started: the
// next server listens there at once.
func TestCloseFreesPort(t *testing.T) {
	for range 200 {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(20000+rand.IntN(10000)))
		if err != nil {
			continue
		}
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		s := Start(Options{Port: port, Hosts: []string{"127.0.0.1"}, Token: "t"})
		if len(s.Status().Addrs) == 0 {
			s.Close()
			continue // another program took it
		}
		s.Close()
		again, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			t.Fatalf("still in use: %v", err)
		}
		again.Close()
	}
}
