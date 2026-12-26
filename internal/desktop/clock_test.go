package desktop

import "testing"

func TestLocaleTwelveHour(t *testing.T) {
	for loc, want := range map[string]bool{
		"en_US.UTF-8": true, "en": true, "en-AU": true, "en_IN": true, "en_PH.UTF-8": true, "en_US@calendar=gregorian": true,
		"en_GB.UTF-8": false, "en_IE": false, "en_ID": false, "en_150": false,
		"hi_IN": true, "ar_EG": true, "ko_KR.UTF-8": true, "es_CO": true, "es_ES": false, "es": false,
		"zh_TW": true, "zh-Hant-HK": true, "zh_CN": false, "zh_Hans_CN": false, "ms_MY": true, "ms_ID": false,
		"ar": true, "ar_MA.UTF-8": false, "ko_CN": false, "ta_IN": true, "ta_LK": false, "ne_NP": false, "ne_IN": true, "es_419": true,
		"id_ID.UTF-8": false, "de_DE": false, "fr_FR": false, "pt_BR": false, "ja_JP": false,
		"C": false, "C.UTF-8": false, "POSIX": false, "": false,
	} {
		if got := localeTwelveHour(loc); got != want {
			t.Errorf("%q: %v, want %v", loc, got, want)
		}
	}
}
