package main

import (
	"strings"
	"testing"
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
	if h := heavier(all); len(h) != 1 || h[0] != "Peak memory: 81 MB in v1.0.0, 96 MB in v1.1.0" {
		t.Errorf("heavier: %q", h)
	}
	s := summary(all)
	if s.Medians["v1.1.0"]["peak"] != 96 || s.Medians["v1.1.0"]["lost"] != 1 {
		t.Errorf("medians: %v", s.Medians)
	}
	if _, ok := s.Medians["v1.0.0"]["scroll"]; ok {
		t.Error("a median of what wasn't measured")
	}
	text := report(all)
	if !strings.Contains(text, "| Peak memory | 81 MB (80 MB – 82 MB) | 96 MB (95 MB – 97 MB) | +19 % |") || strings.Contains(text, "Scrolling") {
		t.Error(text)
	}
}
