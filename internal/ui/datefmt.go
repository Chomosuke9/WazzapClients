package ui

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/desktop"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Dates follow the system's locale, as WhatsApp's do (it formats them with
// the browser's or the system's short numeric date): 2/10/2026 for most of
// the world, 10/2/2026 in the US, 2026/10/2 in Japan, 2.10.2026 in Germany.
// Like Intl's numeric dates, days and months aren't padded unless the
// locale pads them.

// dateStyle is how a locale writes a short numeric date.
type dateStyle struct {
	order string // "dmy", "mdy" or "ymd"
	sep   string
	pad   bool   // 02/10 rather than 2/10
	end   string // after the year, as in Korean's "2026. 10. 2."
}

// localeDate is the style of the system's locale, read once.
var localeDate = dateStyleFor(systemLocale())

// localeLakh is set for India's locales (en_IN, hi_IN, …), whose
// compact counts go by lakhs and crores (compactCount).
var localeLakh = isIndianLocale(systemLocale())

func isIndianLocale(loc string) bool {
	loc = strings.ToLower(strings.ReplaceAll(loc, "-", "_"))
	if i := strings.IndexAny(loc, ".@"); i >= 0 {
		loc = loc[:i]
	}
	return strings.HasSuffix(loc, "_in")
}

// systemLocale is the locale dates go by: LC_ALL, LC_TIME, then LANG,
// as POSIX reads them ("id_ID.UTF-8"), or "" when none is set.
func systemLocale() string {
	for _, k := range []string{"LC_ALL", "LC_TIME", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// dateStyleFor returns the date style of a locale name like "en_US.UTF-8",
// "de-DE" or "ja".
func dateStyleFor(loc string) dateStyle {
	loc = strings.ToLower(loc)
	if i := strings.IndexAny(loc, ".@"); i >= 0 {
		loc = loc[:i]
	}
	loc = strings.ReplaceAll(loc, "-", "_")
	lang, region, _ := strings.Cut(loc, "_")
	switch loc {
	case "en_us", "en_ph", "en_pr", "en_um", "en_vi", "en_as", "en_gu", "en_mp", "fil_ph", "es_us":
		return dateStyle{order: "mdy", sep: "/"}
	case "en_ca", "fr_ca":
		return dateStyle{order: "ymd", sep: "-", pad: true}
	case "en_za":
		return dateStyle{order: "ymd", sep: "/", pad: true}
	}
	switch lang {
	case "", "c", "posix":
		return dateStyle{order: "dmy", sep: "/"} // WhatsApp's own default
	case "fil":
		return dateStyle{order: "mdy", sep: "/"}
	case "ja", "zh":
		if lang == "zh" && (region == "hk" || region == "mo") {
			return dateStyle{order: "dmy", sep: "/"}
		}
		return dateStyle{order: "ymd", sep: "/"}
	case "ko":
		return dateStyle{order: "ymd", sep: ". ", end: "."}
	case "hu":
		return dateStyle{order: "ymd", sep: ". ", pad: true, end: "."}
	case "sv", "lt":
		return dateStyle{order: "ymd", sep: "-", pad: true}
	case "de", "tr", "fi", "nb", "nn", "no", "da", "is", "et", "sk", "sl", "hr", "sr", "bs", "mk", "ro", "lv", "az", "kk", "ka", "hy":
		return dateStyle{order: "dmy", sep: ".", pad: lang == "tr" || lang == "lv" || lang == "ro" || lang == "kk" || lang == "hy"}
	case "ru", "uk", "be", "bg", "pl", "cs":
		if lang == "cs" {
			return dateStyle{order: "dmy", sep: ". "}
		}
		return dateStyle{order: "dmy", sep: ".", pad: true}
	case "nl":
		return dateStyle{order: "dmy", sep: "-"}
	case "fr", "it", "pt", "es", "el", "ca", "gl", "eu", "vi", "th", "ms", "id", "ar", "he", "fa", "hi", "bn", "ur", "en", "ta", "te", "mr", "gu", "kn", "ml", "pa", "sw", "af":
		if lang == "fr" || lang == "it" || lang == "pt" || lang == "ca" || lang == "vi" {
			return dateStyle{order: "dmy", sep: "/", pad: true}
		}
		return dateStyle{order: "dmy", sep: "/"}
	}
	return dateStyle{order: "dmy", sep: "/"}
}

// format writes t's date in the style.
func (s dateStyle) format(t time.Time) string {
	y, m, d := t.Date()
	num := func(n int) string {
		if s.pad && n < 10 {
			return "0" + strconv.Itoa(n)
		}
		return strconv.Itoa(n)
	}
	ys, ms, ds := strconv.Itoa(y), num(int(m)), num(d)
	var parts [3]string
	switch s.order {
	case "mdy":
		parts = [3]string{ms, ds, ys}
	case "ymd":
		parts = [3]string{ys, ms, ds}
	default:
		parts = [3]string{ds, ms, ys}
	}
	return parts[0] + s.sep + parts[1] + s.sep + parts[2] + s.end
}

// layout is the style as a time layout, to read a date typed in it. Go's
// layouts don't pad unless asked, and parse padded numbers either way.
func (s dateStyle) layout() string {
	var parts [3]string
	switch s.order {
	case "mdy":
		parts = [3]string{"1", "2", "2006"}
	case "ymd":
		parts = [3]string{"2006", "1", "2"}
	default:
		parts = [3]string{"2", "1", "2006"}
	}
	return parts[0] + s.sep + parts[1] + s.sep + parts[2] + s.end
}

// systemTwelveHour asks the system for its clock (tests pin it).
var systemTwelveHour = desktop.TwelveHour

// readClock follows the clock chosen in Settings, or the system's. Like the
// theme's, that is read again when the window gets focus, for a change made
// meanwhile.
func (u *UI) readClock() {
	c := u.backend.Pref(prefClock)
	if daytime.SetTwelve(c == "12" || c != "24" && systemTwelveHour()) {
		u.rowGen++              // rows drawn with the other one (rowcache.go)
		u.settings.stale = true // and settings that say when
	}
}

// shortDate is t's date as the system's locale writes it, numeric.
func shortDate(t time.Time) string { return localeDate.format(t) }

// presence is a chat's header subtitle, or "" when nothing is known.
func (u *UI) presence(c *model.Chat) string {
	if c.Presence != "" || c.LastSeen.IsZero() {
		return c.Presence
	}
	return "last seen " + lastSeen(c.LastSeen, u.now())
}

func lastSeen(t, now time.Time) string {
	t = t.In(now.Location())
	day := command.Day(t, now)
	if day != "today" && day != "yesterday" {
		day = t.Format("02/01/2006")
	}
	return day + " at " + daytime.Format(t)
}
