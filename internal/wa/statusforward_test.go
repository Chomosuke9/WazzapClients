package wa

import (
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestForwardedFrom: a forward of a channel's post names the channel, its
// name and the post's server ID, as phones send it; a forward of such a
// forward names the same; a forward to a channel names none. The stored
// copy reads back as FromChannel, and a status keeps it.
func TestForwardedFrom(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	const ch = "120363000000000001@newsletter"
	if err := b.store.putChannel(ctx, channelMeta{jid: ch, name: "Daily", created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	post := &model.Message{ID: "P1", ChatID: ch, Time: time.Now(), Text: "news"}
	if err := b.store.putMessage(ctx, b.db, storedMsg{Message: post, rawPayload: marshal(&waE2E.Message{Conversation: proto.String("news")})}); err != nil {
		t.Fatal(err)
	}
	if err := b.store.putPost(ctx, ch, "P1", 115, nil); err != nil {
		t.Fatal(err)
	}
	raw, ok := b.store.message(ctx, ch, "P1")
	if !ok {
		t.Fatal("post not stored")
	}
	chat := types.NewJID("123", types.GroupServer)
	f := b.forwardedFrom(ctx, &raw, chat)
	if f.GetNewsletterJID() != ch || f.GetNewsletterName() != "Daily" || f.GetServerMessageID() != 115 {
		t.Fatalf("forwardedFrom = %v", f)
	}
	if b.forwardedFrom(ctx, &raw, types.NewJID("2", types.NewsletterServer)) != nil {
		t.Error("a forward to a channel names the channel")
	}

	fwd := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("news"),
		ContextInfo: &waE2E.ContextInfo{IsForwarded: proto.Bool(true), ForwardingScore: proto.Uint32(1), ForwardedNewsletterMessageInfo: f}}}
	m := &model.Message{ID: "F1", ChatID: chat.String(), Time: time.Now(), Text: "news"}
	if err := b.store.putMessage(ctx, b.db, storedMsg{Message: m, rawPayload: marshal(fwd)}); err != nil {
		t.Fatal(err)
	}
	got, _ := b.store.message(ctx, chat.String(), "F1")
	if o := got.FromChannel; o == nil || o.ID != ch || o.Name != "Daily" || o.ServerID != 115 {
		t.Fatalf("FromChannel = %+v", got.FromChannel)
	}
	if again := b.forwardedFrom(ctx, &got, types.NewJID("456", types.GroupServer)); again.GetNewsletterJID() != ch || again.GetServerMessageID() != 115 {
		t.Errorf("forwarding the forward: %v", again)
	}

	// A phone's share: a picture whose annotation says where the card is.
	area := cardArea(&waE2E.Message{ImageMessage: &waE2E.ImageMessage{Annotations: []*waE2E.InteractiveAnnotation{{
		Action:          &waE2E.InteractiveAnnotation_Newsletter{Newsletter: b.forwardedFrom(ctx, &got, types.StatusBroadcastJID)},
		PolygonVertices: corners([4]float64{0.0556, 0.3, 0.9444, 0.7}),
	}}}})
	if area != [4]float64{0.0556, 0.3, 0.9444, 0.7} {
		t.Fatalf("card area %v", area)
	}
	st := storedStatus{id: "S1", sender: "9@lid", ts: time.Now(), c: content{media: model.MediaImage},
		channel: channelColumn(got.FromChannel, area)}
	if err := b.store.putStatus(ctx, b.db, st); err != nil {
		t.Fatal(err)
	}
	rows, err := b.store.recentStatuses(ctx, time.Now().Add(-time.Hour))
	if err != nil || len(rows) != 1 {
		t.Fatalf("statuses %v, %v", rows, err)
	}
	if o := rows[0].u.Channel; o == nil || *o != *got.FromChannel || rows[0].u.CardArea != area {
		t.Errorf("status channel = %+v at %v", o, rows[0].u.CardArea)
	}
}
