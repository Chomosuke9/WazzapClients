package wa

import (
	"fmt"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestFirstUnread checks the query against going through the messages.
func TestFirstUnread(t *testing.T) {
	b := testBackend(t)
	const chat = "120363000000000001@g.us"
	var all []*model.Message
	for i := range 350 {
		m := &model.Message{ID: fmt.Sprintf("m%d", i), ChatID: chat, FromMe: i%7 == 3, Text: "x", Time: time.Unix(int64(1_700_000_000+i/3), 0)} // several in a second
		if i%11 == 0 {
			m.Kind = model.KindSystem
		}
		if err := b.store.putMessage(b.ctx, b.db, storedMsg{Message: m}); err != nil {
			t.Fatal(err)
		}
		all = append(all, m)
	}
	for _, n := range []int{1, 2, 99, 100, 101, 250, 349, 5000} {
		want, _, _ := model.Unread(all, "", n)
		if got := b.FirstUnread(chat, n); got != want {
			t.Errorf("of %d: %q, not %q", n, got, want)
		}
	}
	if id := b.FirstUnread("nobody@s.whatsapp.net", 3); id != "" {
		t.Errorf("in an empty chat: %q", id)
	}
}
