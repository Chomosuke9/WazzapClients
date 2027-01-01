package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestReport(t *testing.T) {
	defer func() { executable = nil }()
	executable = apps{{"v1.0.0", ""}, {"v1.1.0", ""}}
	var all []result
	for i := range 3 {
		n := float64(i)
		all = append(all, result{App: "v1.0.0", Round: i + 1, Values: map[string]float64{"peak": 80 + n, "flow": 80 + 10*n, "idle_cpu": 0}},
			result{App: "v1.1.0", Round: i + 1, Lost: i, Values: map[string]float64{"peak": 95 + n, "flow": 95 + 10*n, "idle_cpu": 0.1}})
	}
	// flow is 17% more at the median, but the two's rounds overlap.
	if h := heavier(all); len(h) != 1 || h[0] != "Peak memory (resident): 81 MB in v1.0.0, 96 MB in v1.1.0" {
		t.Errorf("heavier: %q", h)
	}
	s := summary(all)
	if s.Medians["v1.1.0"]["peak"] != 96 || s.Medians["v1.1.0"]["lost"] != 1 {
		t.Errorf("medians: %v", s.Medians)
	}
	if _, ok := s.Medians["v1.0.0"]["scroll_frame"]; ok {
		t.Error("a median of what wasn't measured")
	}
	text := report(all)
	if !strings.Contains(text, "| Peak memory (resident) | 81 MB (80 MB – 82 MB) | 96 MB (95 MB – 97 MB) | +19 % |") || strings.Contains(text, "Scrolling") {
		t.Error(text)
	}
}

func TestLost(t *testing.T) {
	all := []result{{App: "old", Lost: 2, Silent: 1}, {App: "new"}, {App: "old", Lost: 1}}
	if lost(all, "old") != 4 || lost(all, "new") != 0 {
		t.Errorf("old %d, new %d", lost(all, "old"), lost(all, "new"))
	}
}

// An executable that doesn't mind a broken server.json would go to WhatsApp.
func TestCheck(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("crowdbench needs Linux")
	}
	if testing.Short() {
		t.Skip("waits 10 s")
	}
	dir := t.TempDir()
	for name, want := range map[string]struct{ script, err string }{
		"reads it": {"echo \"$2/server.json: unexpected EOF\"; exit 1", ""},
		"crashes":  {"echo no libraries; exit 1", "not over its server.json"},
		"ignores":  {"exec sleep 30", "link on WhatsApp"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(name, " ", "-"))
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"+want.script+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Parallel() // once all are written: one that's started meanwhile would keep the file busy
			err := exe{name, path}.check(context.Background(), path+"-data", 1)
			if want.err == "" && err != nil || want.err != "" && (err == nil || !strings.Contains(err.Error(), want.err)) {
				t.Errorf("%v, want %q", err, want.err)
			}
		})
	}
}

// Everyone writes the same in a round, whatever was measured before.
func TestSameMessages(t *testing.T) {
	m := &media{}
	for i := range photoCount {
		m.photos = append(m.photos, &waE2E.ImageMessage{FileLength: proto.Uint64(uint64(i))})
	}
	for i := range stickerCount {
		m.stickers = append(m.stickers, &waE2E.StickerMessage{FileLength: proto.Uint64(uint64(i))})
	}
	c := &crowd{people: []*person{{n: 0, rnd: rand.New(rand.NewPCG(9, 9))}, {n: 1}}}
	write := func(round int) string {
		c.begin(round)
		var b strings.Builder
		for i := range 400 {
			msg, _ := m.write(c.people[i%2].rnd, i%4 < 2)
			data, err := proto.MarshalOptions{Deterministic: true}.Marshal(msg)
			if err != nil {
				t.Fatal(err)
			}
			b.Write(data)
		}
		return b.String()
	}
	one := write(1)
	if write(1) != one {
		t.Error("a round's messages differ from one executable to the next")
	}
	if write(2) == one {
		t.Error("two rounds have the same messages")
	}
}

// A part's memory is watched until it's done, and the highest kept.
func TestDuring(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("crowdbench needs Linux")
	}
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cmd: &exec.Cmd{Process: self}}
	synctest.Test(t, func(t *testing.T) { // on a clock that waits for the sampler
		r := &result{Values: map[string]float64{}}
		bad := errors.New("bad")
		if err := r.during(a, "busy", func() error { time.Sleep(3*sampled - sampled/2); return nil }); err != nil {
			t.Fatal(err)
		}
		if err := r.during(a, "quiet", func() error { return bad }); err != bad {
			t.Errorf("%v, not what went wrong", err)
		}
		if len(r.Memory) != 2 || r.Memory[0].Of != "busy" || len(r.Memory[0].MB) != 3 || r.Values["high"] <= 0 {
			t.Errorf("%+v, %v", r.Memory, r.Values)
		}
	})
}
