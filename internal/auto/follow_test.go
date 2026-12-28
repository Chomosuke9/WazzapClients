package auto

import (
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Ghost mode turned on here (Follow) and off on the account's computer, which
// changes the pref under it.
func TestFollowGhost(t *testing.T) {
	b := mock.New()
	a := Follow(b, time.Now)
	a.SetPref(model.PrefGhost, "on")
	b.SetPref(model.PrefGhost, "")
	if a.Ghost() {
		t.Fatal("still on")
	}
	if a.Send("rina", model.Draft{Text: "hi"}) == nil {
		t.Errorf("Send is refused here though ghost mode is off everywhere")
	}
	if err := a.Schedule("rina", model.Draft{Text: "hi"}, "hi", time.Now().Add(time.Hour)); err != nil && err.Error() == GhostText {
		t.Errorf("Schedule: %v", err)
	}
}
