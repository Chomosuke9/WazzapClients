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
// (.github/workflows/benchmark.yml), as the page tells it. Its files are on
// the branch "benchmarks", which pages.yml puts in releases/; without them the
// page leaves this out.
type release struct {
	Tag, Date       string
	Talkers, People int
	Missed          string
	Idle, Peak      string   // MB
	CatchUp, Flow   string   // seconds and milliseconds, rounded: they vary by 7% or so
	Previous        string   // the release before, measured beside it, "" for none
	Changes         []string // what's clearly different from it: by 10% or more, in every round
	Older           []*release
	when            time.Time
}

var releaseFile = regexp.MustCompile(`^v\d+\.\d+\.\d+\.json$`)

// olderShown is how many releases the page lists under the latest.
const olderShown = 10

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
	all[0].Older = all[1:min(len(all), olderShown+1)]
	return all[0], nil
}

func readRelease(path string) (*release, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Tag, Previous string
		Date          time.Time
		Background    struct {
			People, Talkers, Missed int
			Medians                 map[string]map[string]float64
			Rounds                  []struct {
				App    string
				Values map[string]float64
			}
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	now, was := f.Background.Medians[f.Tag], f.Background.Medians[f.Previous]
	for _, key := range []string{"idle", "peak", "catchup", "flow"} {
		if now[key] <= 0 {
			return nil, fmt.Errorf("no %s", key)
		}
	}
	r := &release{Tag: f.Tag, Date: f.Date.Format("2 January 2006"), when: f.Date,
		Talkers: f.Background.Talkers, People: f.Background.People, Missed: thousands(float64(f.Background.Missed)),
		Idle: thousands(now["idle"]), Peak: thousands(now["peak"]),
		CatchUp: fmt.Sprintf("%g", math.Round(now["catchup"]/500)/2), Flow: thousands(math.Round(now["flow"]/10) * 10)}
	if was == nil {
		return r, nil
	}
	r.Previous = f.Previous
	// apart tells whether the two differ by more than chance: all of one's
	// rounds are over all of the other's (crowdbench warns by the same rule).
	apart := func(key string) bool {
		var a, b []float64
		for _, x := range f.Background.Rounds {
			switch v, ok := x.Values[key]; {
			case !ok:
			case x.App == f.Previous:
				a = append(a, v)
			case x.App == f.Tag:
				b = append(b, v)
			}
		}
		return len(a) > 1 && len(b) > 1 && (slices.Min(a) > slices.Max(b) || slices.Min(b) > slices.Max(a))
	}
	for _, x := range []struct{ key, more, less string }{
		{"idle", "%d%% more memory when quiet", "%d%% less memory when quiet"},
		{"peak", "%d%% more memory at most", "%d%% less memory at most"},
		{"catchup", "%d%% slower to catch up", "%d%% faster to catch up"},
		{"flow", "%d%% slower answers from flows", "%d%% faster answers from flows"},
	} {
		if was[x.key] <= 0 || !apart(x.key) {
			continue
		}
		by := 100 * (now[x.key] - was[x.key]) / was[x.key]
		switch shown := int(math.Round(math.Abs(by))); {
		case by >= 10:
			r.Changes = append(r.Changes, fmt.Sprintf(x.more, shown))
		case by <= -10:
			r.Changes = append(r.Changes, fmt.Sprintf(x.less, shown))
		}
	}
	return r, nil
}
