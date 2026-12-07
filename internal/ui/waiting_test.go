package ui

import (
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestRequestAgain asks the phone again for a message still waiting, and
// the copy that comes replaces "Waiting for this message".
func TestRequestAgain(t *testing.T) {
	st := newSlashTest(t, "budi")
	u := st.u
	var waiting *model.Message
	for _, m := range u.msgs {
		if m.Kind == model.KindWaiting {
			waiting = m
		}
	}
	if waiting == nil {
		t.Fatal("Budi's chat has no waiting message")
	}
	ran := false
	for _, it := range u.messageMenuItems(u.selected, waiting) {
		if it.key == "requestagain" {
			it.run()
			ran = true
		}
	}
	if !ran {
		t.Fatal("a waiting message's menu has no Request again")
	}
	st.frame()
	st.frame()
	for _, m := range u.msgs {
		if m.ID == waiting.ID {
			if m.Kind != model.KindText || m.Text == "" {
				t.Fatalf("after Request again the message is kind %v %q", m.Kind, m.Text)
			}
			return
		}
	}
	t.Fatal("the message is gone")
}
