package wa

import (
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

func TestTranslations(t *testing.T) {
	b := testBackend(t)
	const chat = "628123@s.whatsapp.net"
	for _, id := range []string{"A", "B", "C"} {
		if _, err := b.db.Exec(`INSERT INTO wz_messages (chat, id, sender_jid, ts, text) VALUES (?, ?, ?, 1, 'Halo')`, chat, id, chat); err != nil {
			t.Fatal(err)
		}
		want := model.Translation{From: "id", To: "en", Of: "1f", Text: "Hello"}
		b.SetTranslation(chat, id, want)
		if got := b.Translation(chat, id); got == nil || *got != want {
			t.Fatalf("%s: %+v", id, got)
		}
	}
	// Again replaces it; one found in another language is kept too.
	b.SetTranslation(chat, "A", model.Translation{From: "id", To: "en", Of: "2a"})
	if got := b.Translation(chat, "A"); got == nil || got.Text != "" || got.Of != "2a" {
		t.Errorf("replaced: %+v", got)
	}
	// It goes with its message, and never comes without one.
	if err := b.store.deleteMessage(b.ctx, chat, "A"); err != nil {
		t.Fatal(err)
	}
	if err := b.store.markDeleted(b.ctx, chat, "B", ""); err != nil {
		t.Fatal(err)
	}
	if err := b.store.clearChat(b.ctx, chat, 0, false); err != nil {
		t.Fatal(err)
	}
	b.SetTranslation(chat, "A", model.Translation{Text: "Hello"})
	for _, id := range []string{"A", "B", "C"} {
		if got := b.Translation(chat, id); got != nil {
			t.Errorf("%s outlived its message: %+v", id, got)
		}
	}
}
