package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// release is what a release cost in a busy account, measured by
// cmd/crowdbench on GitHub's machines once it was out
// (.github/workflows/benchmark.yml), as benchmarks.html tells it. Its files
// are on the branch "benchmarks", which pages.yml puts in releases/; without
// them the page says so.
type release struct {
	Tag, Date        string
	Talkers, People  int
	Previous         string // the release before, measured beside it, "" for none
	Headless, Window *busy
	History          []past // this one and those before it, from the newest; none when it's the first
	when             time.Time
}

// busy is one of a release's two measurements.
type busy struct {
	Missed  string
	Graph   *chart // its memory, and the release's before
	Bars    []bars
	Changes []string // what's clearly different from the release before: by 10% or more, in every round
}

// bars compares one thing, which takes the less the better.
type bars struct {
	Name string
	Of   []bar
}

type bar struct {
	ID, Tag, Value string
	Width          float64 // % of the longest
}

// past is a release's memory without its window.
type past struct {
	Tag, Quiet, High      string
	QuietWidth, HighWidth float64 // % of the highest's
	quiet, high           float64
}

var releaseFile = regexp.MustCompile(`^v\d+\.\d+\.\d+\.json$`)

// pastShown is how many releases the page lists.
const pastShown = 12

func readReleases(dir string) (*release, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var all []*release
	for _, f := range files {
		if !releaseFile.MatchString(filepath.Base(f)) {
			continue
		}
		r, err := readRelease(f)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		all = append(all, r)
	}
	if len(all) == 0 {
		return nil, nil
	}
	slices.SortFunc(all, func(a, b *release) int { return b.when.Compare(a.when) })
	last := all[0]
	if len(all) == 1 {
		last.History = nil
		return last, nil
	}
	for _, r := range all[1:min(len(all), pastShown)] {
		last.History = append(last.History, r.History...)
	}
	longest := 0.0
	for _, p := range last.History {
		longest = max(longest, p.high)
	}
	for i := range last.History {
		p := &last.History[i]
		p.QuietWidth, p.HighWidth = percent(p.quiet, longest), percent(p.high, longest)
	}
	return last, nil
}

func percent(v, of float64) float64 { return math.Round(v/of*1e3) / 10 }

// crowdbench is what cmd/crowdbench wrote, for two releases or one.
type crowdbench struct {
	People, Talkers, Missed int
	Every                   float64
	Medians                 map[string]map[string]float64
	Rounds                  []round
}

type round struct {
	App    string
	Values map[string]float64
	Memory []struct {
		Of string
		MB []float64
	}
}

// thing is something measured, by its key there: its name over a bar, and
// how the page says it got more or less, "" for not at all.
type thing struct{ key, name, more, less string }

func readRelease(path string) (*release, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Tag, Previous      string
		Date               time.Time
		Background, Window crowdbench
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	r := &release{Tag: f.Tag, Date: f.Date.Format("2 January 2006"), when: f.Date, Talkers: f.Background.Talkers, People: f.Background.People}
	if f.Background.Medians[f.Previous] != nil && f.Window.Medians[f.Previous] != nil {
		r.Previous = f.Previous
	}
	// To one scale, or the smaller would look like the bigger.
	high := 0.0
	for _, c := range []crowdbench{f.Background, f.Window} {
		for _, x := range c.Rounds {
			high = max(high, x.Values["high"])
		}
	}
	memory := []thing{{"idle", "", "%d%% more memory when quiet", "%d%% less memory when quiet"}, {"high", "", "%d%% more memory at most", "%d%% less memory at most"}}
	r.Headless, err = f.Background.show(r, high, [][]string{{"busy"}, {"catchup", "quiet"}}, []string{"People write", "Started again"}, append(slices.Clone(memory),
		thing{"catchup", "To start and take in " + thousands(float64(f.Background.Missed)) + " missed messages", "%d%% slower to catch up", "%d%% faster to catch up"},
		thing{"flow", "For a flow to answer", "%d%% slower answers from flows", "%d%% faster answers from flows"},
		thing{"live_cpu", "CPU time a message", "%d%% more CPU time a message", "%d%% less CPU time a message"}))
	if err != nil {
		return nil, fmt.Errorf("without its window: %w", err)
	}
	r.Window, err = f.Window.show(r, high, [][]string{{"busy"}, {"scroll"}, {"quiet"}}, []string{"People write", "Scrolling", "Quiet"}, append(memory,
		thing{"open", "To open the group", "%d%% slower to open the group", "%d%% faster to open the group"},
		thing{"scroll_time", "From one frame to the next, scrolling", "%d%% more time between frames", "%d%% less time between frames"},
		thing{"scroll_frame", "CPU time a frame, scrolling", "%d%% more CPU time a frame", "%d%% less CPU time a frame"}))
	if err != nil {
		return nil, fmt.Errorf("with its window: %w", err)
	}
	m := f.Background.Medians[f.Tag]
	r.History = []past{{Tag: f.Tag, Quiet: thousands(m["idle"]), High: thousands(m["high"]), quiet: m["idle"], high: m["high"]}}
	return r, nil
}

// show is how the page shows c: a chart for up to high MB, in parts each
// made of stretches of a round, and bars for the things that have a name.
func (c *crowdbench) show(r *release, high float64, parts [][]string, names []string, things []thing) (*busy, error) {
	now, was := c.Medians[r.Tag], c.Medians[r.Previous]
	b := &busy{Missed: thousands(float64(c.Missed))}
	for _, x := range things {
		if now[x.key] <= 0 {
			return nil, fmt.Errorf("no %s", x.key)
		}
		if x.name != "" {
			one := bars{Name: x.name}
			longest := max(now[x.key], was[x.key])
			one.Of = append(one.Of, bar{"app", r.Tag, short(now[x.key]), percent(now[x.key], longest)})
			if was[x.key] > 0 {
				one.Of = append(one.Of, bar{"blank", r.Previous, short(was[x.key]), percent(was[x.key], longest)})
			}
			b.Bars = append(b.Bars, one)
		}
		if was[x.key] <= 0 || !c.apart(r.Tag, r.Previous, x.key) {
			continue
		}
		by := 100 * (now[x.key] - was[x.key]) / was[x.key]
		switch shown := int(math.Round(math.Abs(by))); {
		case by >= 10:
			b.Changes = append(b.Changes, fmt.Sprintf(x.more, shown))
		case by <= -10:
			b.Changes = append(b.Changes, fmt.Sprintf(x.less, shown))
		}
	}

	runs := []*run{{kind: kind{ID: "app", Name: r.Tag}, End: thousands(now["idle"]), High: thousands(now["high"])}}
	if was != nil {
		runs = append(runs, &run{kind: kind{ID: "blank", Name: r.Previous}, End: thousands(was["idle"]), High: thousands(was["high"])})
	}
	return b, c.graph(b, runs, high, parts, names)
}

// apart tells whether two releases differ in key by more than chance: all
// rounds of one are over all of the other's (crowdbench warns by the same
// rule).
func (c *crowdbench) apart(tag, previous, key string) bool {
	var a, b []float64
	for _, x := range c.Rounds {
		switch v, ok := x.Values[key]; {
		case !ok:
		case x.App == previous:
			a = append(a, v)
		case x.App == tag:
			b = append(b, v)
		}
	}
	return len(a) > 1 && len(b) > 1 && (slices.Min(a) > slices.Max(b) || slices.Min(b) > slices.Max(a))
}

// middle is the round of app whose highest memory is the median.
func (c *crowdbench) middle(app string) (round, error) {
	var of []round
	for _, x := range c.Rounds {
		if x.App == app {
			of = append(of, x)
		}
	}
	if len(of) == 0 {
		return round{}, fmt.Errorf("no round of %s", app)
	}
	slices.SortFunc(of, func(a, b round) int {
		switch a, b := a.Values["high"], b.Values["high"]; {
		case a < b:
			return -1
		case a > b:
			return 1
		}
		return 0
	})
	return of[(len(of)-1)/2], nil
}

// graph draws the middle round of each run. The parts begin at the same
// place for all, however long each took.
func (c *crowdbench) graph(b *busy, runs []*run, high float64, parts [][]string, names []string) error {
	g := &chart{Top: int(math.Ceil((high+10)/50)) * 50, Runs: runs}
	top := func(mb float64) float64 { return math.Round((1-mb/float64(g.Top))*1e4) / 100 }
	for mb := 0; mb < g.Top; mb += 50 {
		g.Ticks = append(g.Ticks, tick{thousands(float64(mb)), top(float64(mb))})
	}
	lines := make([][][]float64, len(runs)) // by run and part
	long := make([]int, len(parts))
	for i, r := range runs {
		x, err := c.middle(r.Name)
		if err != nil {
			return err
		}
		for p, of := range parts {
			var mb []float64
			for _, s := range x.Memory {
				if slices.Contains(of, s.Of) {
					mb = append(mb, s.MB...)
				}
			}
			if len(mb) < 2 {
				return fmt.Errorf("%s has no memory of %v", r.Name, of)
			}
			lines[i] = append(lines[i], mb)
			long[p] = max(long[p], len(mb))
		}
	}
	for _, n := range long {
		g.Last += n
	}
	g.Last--
	at := 0
	for p, n := range long {
		g.Parts = append(g.Parts, part{names[p], percent(float64(at), float64(g.Last)), percent(float64(min(n, g.Last-at)), float64(g.Last))})
		for i, r := range runs {
			for j, mb := range lines[i][p] {
				r.Path += fmt.Sprintf("%c%d %.1f", "ML"[min(j, 1)], at+j, float64(g.Top)-mb)
				r.EndTop, r.EndLeft = top(mb), percent(float64(at+j), float64(g.Last))
			}
		}
		at += n
	}
	g.Length = lasting(math.Round(float64(g.Last) * c.Every))
	b.Graph = g
	return nil
}

// short is ms as the page says it: two digits, since more would be chance.
func short(ms float64) string {
	unit := "ms"
	if ms >= 1000 {
		ms, unit = ms/1000, "s"
	}
	if ms < 9.95 {
		return fmt.Sprintf("%.1f %s", ms, unit)
	}
	tens := math.Pow(10, math.Floor(math.Log10(ms))-1)
	return fmt.Sprintf("%.0f %s", math.Round(ms/tens)*tens, unit)
}
