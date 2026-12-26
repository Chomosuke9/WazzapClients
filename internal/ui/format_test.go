package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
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

// TestTwelveHourClock switches the system to a 12-hour clock: times follow
// once the window gets focus, and those typed in the dialogs are read back.
func TestTwelveHourClock(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	defer func(f func() bool) { systemTwelveHour = f; u.readClock() }(systemTwelveHour)
	now := time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)
	at := time.Date(2026, 10, 2, 21, 5, 0, 0, time.UTC)
	if got := listTime(at, now); got != "21:05" {
		t.Fatalf("24-hour: %q", got)
	}
	rina := u.chatByID("rina")
	seen := testNow().Add(-time.Hour)
	rina.Presence, rina.LastSeen = "", seen
	if got := u.presence(rina); got != "last seen today at "+seen.Format("15:04") {
		t.Errorf("24-hour: %q", got)
	}
	gen := u.rowGen
	u.settings.stale = false
	systemTwelveHour = func() bool { return true }
	u.readClock()
	if u.rowGen == gen {
		t.Error("rows drawn with the other clock are reused")
	}
	if !u.settings.stale {
		t.Error("an open settings page keeps the other clock's times")
	}
	if got := u.presence(rina); got != "last seen today at "+seen.Format("3:04 PM") {
		t.Errorf("12-hour: %q", got)
	}
	for _, c := range []struct{ got, want string }{
		{listTime(at, now), "9:05 PM"},
		{statusTime(at, now), "Today at 9:05 PM"},
		{scheduledAt(at, now), "Today at 9:05 PM"},
		{schedulePicks(now)[1].label, "Tonight, 8:00 PM"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}

	u.openPoll()
	pl := &u.dialog.poll
	pl.startEnd(now)
	if got := pl.endTime.Text(); got != "9:01 AM" {
		t.Errorf("a poll's end reads %q", got)
	}
	if end, ok := pl.end(now); !ok || !end.Equal(now.Add(24*time.Hour+time.Minute)) {
		t.Errorf("a poll ends %v, %v", end, ok)
	}
	pl.endTime.SetText("21:30") // the other clock still works
	if end, ok := pl.end(now); !ok || end.Hour() != 21 || end.Minute() != 30 {
		t.Errorf("21:30 reads as %v, %v", end, ok)
	}
	u.setScheduleTime(at)
	if got, _ := parseLocal(&u.sched.date, &u.sched.clock, time.UTC); !got.Equal(at) {
		t.Errorf("%q reads back as %v", u.sched.clock.Text(), got)
	}
}

func TestLastSeen(t *testing.T) {
	now := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-time.Hour), "today at 08:00"},
		{now.Add(-12 * time.Hour), "yesterday at 21:00"}, // last month
		{now.Add(-48 * time.Hour), "30/10/2026 at 09:00"},
	} {
		if got := lastSeen(c.at, now); got != c.want {
			t.Errorf("%v: %q, want %q", c.at, got, c.want)
		}
	}
}

// Settings > Chats > Time format picks a clock whatever the system's is.
func TestClockSetting(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	defer func(f func() bool) { systemTwelveHour = f; daytime.SetTwelve(false) }(systemTwelveHour)
	at := time.Date(2026, 10, 2, 21, 5, 0, 0, time.UTC)
	u.ShowPage("chatsettings")
	for _, c := range []struct {
		choice, was int
		system      bool // the system's clock is a 12-hour one
		want, says  string
	}{
		{0, 2, false, "9:05 PM", "12-hour"},
		{1, 0, true, "21:05", "24-hour"},
		{2, 1, true, "9:05 PM", "System default"},
	} {
		systemTwelveHour = func() bool { return c.system }
		settingRowByKey(t, u, prefClock).run()
		if u.dialog.choice != c.was {
			t.Errorf("the dialog opens at choice %d, want %d", u.dialog.choice, c.was)
		}
		u.dialog.choice = c.choice
		u.dialog.buttons[0].run() // OK
		if got := daytime.Format(at); got != c.want {
			t.Errorf("%s writes %q, want %q", c.says, got, c.want)
		}
		u.readClock() // the window gets focus
		if got := daytime.Format(at); got != c.want {
			t.Errorf("%s writes %q after a focus, want %q", c.says, got, c.want)
		}
		if got := settingRowByKey(t, u, prefClock).sub; got != c.says {
			t.Errorf("the row says %q, want %q", got, c.says)
		}
	}
	if !slices.Contains(appPrefs, prefClock) {
		t.Error("the clock stays behind when another account opens")
	}
}
