package ui

import (
	"testing"
	"time"
)

// Date chips name the last week's days and give older ones as numbers,
// like WhatsApp.
func TestDateChip(t *testing.T) {
	defer func(s dateStyle) { localeDate = s }(localeDate)
	localeDate = dateStyleFor("en_GB.UTF-8")
	now := time.Date(2025, 10, 13, 15, 0, 0, 0, time.UTC) // a Monday
	for _, c := range []struct {
		days int
		want string
	}{
		{0, "Today"},
		{1, "Yesterday"},
		{3, "Friday"},
		{6, "Tuesday"},
		{7, "6/10/2025"},
		{300, "17/12/2024"},
	} {
		if got := dateChip(now.AddDate(0, 0, -c.days), now); got != c.want {
			t.Errorf("%d days ago: %q, want %q", c.days, got, c.want)
		}
	}
}

// TestLocaleDates checks short dates follow the system's locale, like
// WhatsApp's numeric dates.
func TestLocaleDates(t *testing.T) {
	d := time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)
	for loc, want := range map[string]string{
		"":            "2/10/2026",
		"C":           "2/10/2026",
		"id_ID.UTF-8": "2/10/2026",
		"en_GB":       "2/10/2026",
		"en_US.UTF-8": "10/2/2026",
		"de_DE.UTF-8": "2.10.2026",
		"ru_RU":       "02.10.2026",
		"ja_JP.UTF-8": "2026/10/2",
		"ko_KR":       "2026. 10. 2.",
		"sv_SE":       "2026-10-02",
		"nl_NL":       "2-10-2026",
		"fr_FR":       "02/10/2026",
		"en-CA":       "2026-10-02",
	} {
		if got := dateStyleFor(loc).format(d); got != want {
			t.Errorf("%q: %q, want %q", loc, got, want)
		}
	}
}

func TestLakhCounts(t *testing.T) {
	defer func(v bool) { localeLakh = v }(localeLakh)
	localeLakh = true
	for n, want := range map[int]string{5_240_000: "52.4L", 600_000: "6L", 12_300_000: "1.2Cr", 4_500: "4.5K", 87: "87"} {
		if got := compactCount(n); got != want {
			t.Errorf("compactCount(%d) = %q, want %q", n, got, want)
		}
	}
	if !isIndianLocale("en_IN.UTF-8") || isIndianLocale("id_ID.UTF-8") {
		t.Error("India's locales aren't told apart")
	}
}
