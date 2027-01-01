package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"
)

// measured is what bench -pid wrote about programs in real use, as the page
// draws it: nothing on the page about it is typed by hand, but for how each was
// used. One is a main account in WhatsApp Web and in the app, with its window
// open and closed; Three is the app alone, with that account and two more.
type measured struct {
	Date, CPU, Kernel string
	Length            string // of a run, such as "10 minutes"
	One, Three        *chart
}

// chart is runs in one box: Last samples across, the first being 0, by Top MB.
type chart struct {
	Length    string
	Last, Top int
	Ticks     []tick
	Runs      []*run
	Parts     []part // what went on, from left to right; nil for one thing
}

// Lines are the runs in the order they're drawn: a release over the one
// before it, which is named second and often takes the same.
func (c *chart) Lines() []*run {
	if c.Parts == nil {
		return c.Runs
	}
	lines := slices.Clone(c.Runs)
	slices.Reverse(lines)
	return lines
}

// part is a part of a chart, from Left % to Width % on.
type part struct {
	Name        string
	Left, Width float64
}

type tick struct {
	MB  string
	Top float64 // % from the top
}

// kind says what a run was of, and which of style.css's colors its line has.
type kind struct{ ID, Name, What string }

type run struct {
	kind
	End, High  string // MB
	Median     string
	CPU        string // seconds
	Core       string // % of one core that is
	GPU, Procs int
	Path       string
	EndTop     float64
	EndLeft    float64
	Label      float64 // where its name goes in the box, 0 for nowhere
}

// watched is one of bench's files.
type watched struct {
	Date, Computer, Kernel string
	Every, GPU, CPU        float64
	MB                     []float64
	Procs                  int
}

func readMeasured() (*measured, error) {
	one, err := readWatched("one-web", "one-open", "one-closed")
	if err != nil {
		return nil, err
	}
	three, err := readWatched("real", "idle")
	if err != nil {
		return nil, err
	}
	// To one scale, or the smaller would look like the bigger.
	high := 0.0
	for _, w := range append(slices.Clone(one), three...) {
		high = max(high, slices.Max(w.MB))
	}
	day, err := time.Parse(time.DateOnly, one[0].Date)
	if err != nil {
		return nil, err
	}
	open, closed := kind{"app", "WazzapClients", "window open"}, kind{"blank", "WazzapClients", "window closed"}
	m := &measured{Date: day.Format("2 January 2006"), Kernel: one[0].Kernel,
		CPU:   strings.NewReplacer("(R)", "", "(TM)", "").Replace(one[0].Computer),
		One:   draw(one, high, kind{"web", "WhatsApp Web", "window open"}, open, closed),
		Three: draw(three, high, open, closed)}
	m.Length = m.One.Length
	return m, nil
}

func readWatched(files ...string) (all []watched, err error) {
	for _, f := range files {
		b, err := os.ReadFile("bench/" + f + ".json")
		if err != nil {
			return nil, err
		}
		var w watched
		if err := json.Unmarshal(b, &w); err != nil {
			return nil, err
		}
		if len(w.MB) < 2 || len(all) > 0 && len(all[0].MB) != len(w.MB) {
			return nil, fmt.Errorf("bench/%s.json: no samples, or for another time than the other's", f)
		}
		all = append(all, w)
	}
	return all, nil
}

// draw draws the runs, one of each kind, in a box for up to high MB.
func draw(all []watched, high float64, kinds ...kind) *chart {
	c := &chart{Last: len(all[0].MB) - 1, Top: int(math.Ceil((high+60)/100)) * 100}
	seconds := float64(c.Last) * all[0].Every
	c.Length = lasting(seconds)
	top := func(mb float64) float64 { return math.Round((1-mb/float64(c.Top))*1e4) / 100 }
	for mb := 0; mb < c.Top; mb += 200 {
		c.Ticks = append(c.Ticks, tick{thousands(float64(mb)), top(float64(mb))})
	}
	for i, w := range all {
		end, sorted := w.MB[c.Last], slices.Sorted(slices.Values(w.MB))
		r := &run{kind: kinds[i], End: thousands(end), Median: thousands(sorted[len(sorted)/2]), High: thousands(sorted[len(sorted)-1]),
			CPU: seconds10(w.CPU), Core: fmt.Sprintf("%.1f", w.CPU/seconds*100),
			GPU: int(math.Round(w.GPU)), Procs: w.Procs, Path: drawn(w.MB, c.Top), EndTop: top(end), EndLeft: 100}
		// Each name once, if there are several, over the part of its line it covers on a
		// phone, where that's the most.
		if kinds[0].Name != kinds[len(kinds)-1].Name && (i == 0 || kinds[i-1].Name != r.Name) {
			r.Label = top(slices.Max(w.MB[c.Last*3/5:]))
		}
		c.Runs = append(c.Runs, r)
	}
	return c
}

// drawn is the line of samples, one a unit across, in a box top high.
func drawn(mb []float64, top int) string {
	var p strings.Builder
	for i, v := range mb {
		fmt.Fprintf(&p, "%c%d %.0f", "ML"[min(i, 1)], i, float64(top)-v)
	}
	return p.String()
}

func lasting(seconds float64) string {
	n := int(math.Round(seconds))
	if n >= 120 && n%60 == 0 {
		return fmt.Sprintf("%d minutes", n/60)
	}
	return fmt.Sprintf("%d seconds", n)
}

func thousands(v float64) string {
	n := int(math.Round(v))
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

// seconds10 leaves a tenth to what's under ten seconds, where it matters.
func seconds10(s float64) string {
	if s < 10 {
		return fmt.Sprintf("%.1f", s)
	}
	return fmt.Sprintf("%.0f", s)
}
