package wa

import "testing"

func TestLinkedName(t *testing.T) {
	for host, want := range map[string]string{
		"DESKTOP-1A2B":          "WazzapClients (DESKTOP-1A2B)",
		"Anas-Mac.local":        "WazzapClients (Anas-Mac)",
		"":                      "WazzapClients",
		"localhost":             "WazzapClients",
		"localhost.localdomain": "WazzapClients",
		"laptop.sales.example":  "WazzapClients (laptop.sales.example)",
		".local":                "WazzapClients",
	} {
		if got := linkedName(host); got != want {
			t.Errorf("linkedName(%q) = %q, want %q", host, got, want)
		}
	}
}
