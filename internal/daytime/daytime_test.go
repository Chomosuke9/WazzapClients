package daytime

import (
	"testing"
	"time"
)

func TestFormat(t *testing.T) {
	defer SetTwelve(false)
	for _, c := range []struct {
		h, m               int
		twelve, twentyFour string
	}{
		{0, 5, "12:05 AM", "00:05"},
		{9, 30, "9:30 AM", "09:30"},
		{12, 0, "12:00 PM", "12:00"},
		{23, 59, "11:59 PM", "23:59"},
	} {
		at := time.Date(2026, 12, 27, c.h, c.m, 0, 0, time.UTC)
		SetTwelve(true)
		if got := Format(at); got != c.twelve {
			t.Errorf("12-hour: %q, want %q", got, c.twelve)
		}
		SetTwelve(false)
		if got := Format(at); got != c.twentyFour {
			t.Errorf("24-hour: %q, want %q", got, c.twentyFour)
		}
	}
	if SetTwelve(false) || !SetTwelve(true) {
		t.Error("SetTwelve doesn't say whether it changed")
	}
}
