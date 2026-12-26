package desktop

import "strings"

// TwelveHour reports whether the system shows times on a 12-hour clock.
func TwelveHour() bool { return twelveHour() }

// localeTwelveHour reports whether a locale such as "en_US.UTF-8", "ar-EG"
// or "hi" is written with a 12-hour clock. It follows CLDR, which browsers
// go by, so times look as they do in WhatsApp Web.
func localeTwelveHour(loc string) bool {
	loc = strings.ToLower(loc)
	if i := strings.IndexAny(loc, ".@"); i >= 0 {
		loc = loc[:i]
	}
	lang, region, _ := strings.Cut(strings.ReplaceAll(loc, "-", "_"), "_")
	if i := strings.LastIndex(region, "_"); i >= 0 {
		region = region[i+1:] // after a script: zh_Hant_TW
	}
	in := func(list string) bool { return region != "" && strings.Contains(" "+list+" ", " "+region+" ") }
	switch lang {
	case "en":
		return !in("150 ai at be bi bw bz cc ch ck cm cx cz de dg dk ee es fi fk fr gb ge gg gi hu id ie il im io it " +
			"je jp ke lt lv mg ms mt mu mv nf ng nl no nr nu pl pn pt ro rw sc se sh si sk sx tk tv tz ua ug za zw")
	case "es":
		return in("ar bo cl co cr cu do ec gt hn mx ni pa pe ph pr py sv us uy ve")
	case "fr":
		return in("dj dz mr sy td tn vu")
	case "zh":
		return in("hk mo my sg tw")
	case "tr":
		return in("cy")
	case "pt":
		return in("mo")
	case "ms":
		return !in("id")
	case "aa", "ak", "am", "ar", "as", "bn", "brx", "doi", "ee", "el", "fil", "gu", "hi", "kn", "ko", "kok", "ks", "km",
		"mai", "ml", "mni", "mr", "om", "or", "pa", "sa", "sat", "sd", "so", "sq", "ta", "te", "ti", "tl", "ur":
		return true
	}
	return false
}
