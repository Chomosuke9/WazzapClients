package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// measuredRelease is a file as cmd/crowdbench/release.sh makes them: three
// rounds of each release, whose highest memory (without a window) and flow's
// answers are given.
func measuredRelease(tag, previous, date string, high, flow map[string][]float64) map[string]any {
	job := func(window bool) map[string]any {
		medians, rounds := map[string]any{}, []any{}
		for _, app := range []string{"v0.70.0", "v0.71.0"} {
			if high[app] == nil {
				continue
			}
			var last map[string]float64
			for i := range high[app] {
				v := map[string]float64{"idle": 76, "high": high[app][i], "catchup": 3100, "flow": flow[app][i], "live_cpu": 2.8, "open": 104, "scroll_time": 12.6, "scroll_frame": 34}
				memory := []map[string]any{{"of": "busy", "mb": []float64{50, 60, high[app][i]}}}
				if window {
					memory = append(memory, map[string]any{"of": "scroll", "mb": []float64{70, 75}}, map[string]any{"of": "quiet", "mb": []float64{70, 76}})
				} else {
					memory = append(memory, map[string]any{"of": "catchup", "mb": []float64{20, 80}}, map[string]any{"of": "quiet", "mb": []float64{80, 76}})
				}
				rounds = append(rounds, map[string]any{"app": app, "values": v, "memory": memory})
				if i == (len(high[app])-1)/2 {
					last = v
				}
			}
			medians[app] = last
		}
		return map[string]any{"people": 128, "talkers": 20, "missed": 2000, "every": 0.25, "medians": medians, "rounds": rounds}
	}
	return map[string]any{"tag": tag, "previous": previous, "date": date + "T10:00:00Z", "background": job(false), "window": job(true)}
}

func keep(t *testing.T, dir string, f map[string]any) {
	t.Helper()
	b, err := json.Marshal(f)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, f["tag"].(string)+".json"), b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// A difference is told only when it's 10% or more and the rounds are apart.
func TestChanges(t *testing.T) {
	same := []float64{80, 90, 110}
	for _, x := range []struct {
		name, previous   string
		was, now         []float64 // the highest memory, by round
		flowWas, flowNow []float64
		next             string // to what the page puts it
		changes          []string
	}{
		// flow is 17% more at the median, but the two's rounds overlap.
		{"three rounds", "v0.70.0", []float64{79, 80, 81}, []float64{99, 100, 101}, same, []float64{85, 105, 115}, "v0.70.0", []string{"25% more memory at most"}},
		{"one round", "v0.70.0", []float64{80}, []float64{100}, []float64{90}, []float64{105}, "v0.70.0", nil},
		// Under 10% before it's rounded.
		{"9.6% more", "v0.70.0", []float64{100, 100}, []float64{109.6, 109.6}, same, same, "v0.70.0", nil},
		{"9.6% less", "v0.70.0", []float64{100, 100}, []float64{90.4, 90.4}, same, same, "v0.70.0", nil},
		{"10% more", "v0.70.0", []float64{100, 100}, []float64{110, 110}, same, same, "v0.70.0", []string{"10% more memory at most"}},
		{"10% less", "v0.70.0", []float64{100, 100}, []float64{90, 90}, same, same, "v0.70.0", []string{"10% less memory at most"}},
		// The older one failed, or couldn't be measured.
		{"alone", "v0.70.0", nil, []float64{99, 100, 101}, nil, same, "", nil},
		{"first", "", nil, []float64{99, 100, 101}, nil, same, "", nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			dir := t.TempDir()
			keep(t, dir, measuredRelease("v0.71.0", x.previous, "2027-01-05", map[string][]float64{"v0.70.0": x.was, "v0.71.0": x.now}, map[string][]float64{"v0.70.0": x.flowWas, "v0.71.0": x.flowNow}))
			r, err := readReleases(dir)
			if err != nil {
				t.Fatal(err)
			}
			if r.Previous != x.next || !slices.Equal(r.Headless.Changes, x.changes) {
				t.Errorf("next to %q: %q, want %q: %q", r.Previous, r.Headless.Changes, x.next, x.changes)
			}
			want := 2
			if x.next == "" {
				want = 1
			}
			if n := len(r.Headless.Graph.Runs); n != want || len(r.Window.Graph.Runs) != want || len(r.Headless.Bars[0].Of) != want {
				t.Errorf("%d lines, not %d", n, want)
			}
			if r.History != nil {
				t.Error("one release has a history")
			}
		})
	}
}

// The parts of a chart begin at the same place for both lines.
func TestGraph(t *testing.T) {
	dir := t.TempDir()
	flow := []float64{70}
	f := measuredRelease("v0.71.0", "v0.70.0", "2027-01-05", map[string][]float64{"v0.70.0": {80}, "v0.71.0": {90}}, map[string][]float64{"v0.70.0": flow, "v0.71.0": flow})
	long := f["background"].(map[string]any)["rounds"].([]any)[0].(map[string]any)["memory"].([]map[string]any)[0]
	long["mb"] = []float64{50, 60, 70, 80, 80}
	keep(t, dir, f)
	r, err := readReleases(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := r.Headless.Graph
	if g.Top != 100 || g.Last != 8 || g.Runs[0].Name != "v0.71.0" || g.Runs[0].Path != "M0 50.0L1 40.0L2 10.0M5 80.0L6 20.0L7 20.0L8 24.0" {
		t.Errorf("%d to %d, %s", g.Last, g.Top, g.Runs[0].Path)
	}
	if !strings.Contains(g.Runs[1].Path, "M5 ") || g.Parts[1].Left != 62.5 || g.Runs[0].EndLeft != 100 {
		t.Errorf("%s, %+v", g.Runs[1].Path, g.Parts)
	}
}

func TestHistory(t *testing.T) {
	dir := t.TempDir()
	flow := []float64{70}
	keep(t, dir, measuredRelease("v0.70.0", "", "2027-01-03", map[string][]float64{"v0.70.0": {95}}, map[string][]float64{"v0.70.0": flow}))
	keep(t, dir, measuredRelease("v0.71.0", "v0.70.0", "2027-01-05", map[string][]float64{"v0.70.0": {100}, "v0.71.0": {80}}, map[string][]float64{"v0.70.0": flow, "v0.71.0": flow}))
	if err := os.WriteFile(filepath.Join(dir, "README.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := readReleases(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Tag != "v0.71.0" || len(r.History) != 2 || r.History[0].Tag != "v0.71.0" || r.History[0].HighWidth != 84.2 || r.History[1].HighWidth != 100 || r.History[1].QuietWidth != 80 {
		t.Errorf("%s: %+v", r.Tag, r.History)
	}
}

func TestCheckLinks(t *testing.T) {
	a := []byte(`<p id="x"><a href="#x"></a> <a href="b.html#y"></a> <a href="b.html"></a> <a href="https://example.com/c.html#z"></a>`)
	if err := checkLinks(map[string][]byte{"a.html": a, "b.html": []byte(`<p id="y">`)}); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{`<a href="#no">`, `<a href="b.html#x">`, `<a href="c.html">`} {
		if checkLinks(map[string][]byte{"a.html": append(slices.Clone(a), bad...), "b.html": []byte(`<p id="y">`)}) == nil {
			t.Errorf("%s leads somewhere", bad)
		}
	}
}

func TestShort(t *testing.T) {
	for ms, want := range map[float64]string{2.84: "2.8 ms", 34.4: "34 ms", 103.9: "100 ms", 68: "68 ms", 3114: "3.1 s", 12345: "12 s", 9.96: "10 ms"} {
		if got := short(ms); got != want {
			t.Errorf("%v: %s, not %s", ms, got, want)
		}
	}
}
