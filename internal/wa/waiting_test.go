package wa

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waCommon"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A message its sender's phone left this device out of while Restricted chat
// was on is marked so, and the copy your phone sends later replaces it whole.
func TestRestrictedWaiting(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := types.NewJID("120363301345388226", types.GroupServer)
	vivy := types.NewJID("52416300998887", types.HiddenUserServer)
	info := func(id string) types.MessageInfo {
		return types.MessageInfo{MessageSource: types.MessageSource{Chat: group, Sender: vivy, IsGroup: true}, ID: id,
			Timestamp: time.Unix(1_796_666_070, 0), Type: "text"}
	}
	stored := func(id string) *model.Message {
		t.Helper()
		r, ok := b.store.message(ctx, group.String(), id)
		if !ok {
			t.Fatalf("%s isn't stored", id)
		}
		return r.Message
	}
	b.handle(&events.UndecryptableMessage{Info: info("R1"), IsUnavailable: true, UnavailableType: unavailableSenderDrop})
	cs, _ := b.store.chats(ctx)
	if len(cs) != 1 || cs[0].Last == nil || !cs[0].Last.Restricted {
		t.Fatalf("the chat list's last message isn't marked restricted: %+v", cs)
	}
	b.handle(&events.UndecryptableMessage{Info: info("W1")})
	if m := stored("R1"); m.Kind != model.KindWaiting || !m.Restricted {
		t.Fatalf("sender_drop: kind %v restricted %v", m.Kind, m.Restricted)
	}
	if m := stored("W1"); m.Kind != model.KindWaiting || m.Restricted {
		t.Fatalf("a failed decryption: kind %v restricted %v", m.Kind, m.Restricted)
	}
	b.onMessage(&events.Message{Info: info("R1"), Message: &waE2E.Message{Conversation: proto.String("Hi lol")}})
	if m := stored("R1"); m.Kind != model.KindText || m.Text != "Hi lol" || m.Restricted {
		t.Fatalf("after the phone sent it: kind %v %q restricted %v", m.Kind, m.Text, m.Restricted)
	}
}

// Restricted chat turned on and off is noted in the chat, once each.
func TestRestrictedSystem(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := "120363301345388226@g.us"
	vivy := types.NewJID("52416300998887", types.HiddenUserServer)
	for _, c := range []struct {
		on bool
		ms int64
	}{{true, 1796666042153}, {true, 1796666042153}, {false, 1796666216128}} {
		if changed, at := b.setLimitSharing(ctx, group, c.on, c.ms, true); changed {
			b.limitSharingSystem(ctx, group, c.on, at, vivy)
		}
	}
	ms, _ := b.store.messages(ctx, group, 10)
	var texts []string
	for _, m := range ms {
		r := b.resolve(ctx, m, true)
		if r.Notice != model.NoticeRestricted {
			t.Errorf("%q has notice %v", r.Text, r.Notice)
		}
		texts = append(texts, r.Text)
	}
	if len(texts) != 2 || !strings.Contains(texts[0], "turned on restricted chat. ") ||
		!strings.Contains(texts[0], "should show here once restricted chat is turned off") || !strings.Contains(texts[1], "turned off restricted chat.") {
		t.Fatalf("system messages %q", texts)
	}
}

// A message older than WhatsApp Web's 14 days isn't asked for again.
func TestRequestAgainTooOld(t *testing.T) {
	b := testBackend(t)
	old := &model.Message{ID: "R1", ChatID: "120363301345388226@g.us", Kind: model.KindWaiting, Restricted: true,
		Time: b.now().Add(-15 * 24 * time.Hour)}
	b.RequestAgain(old)
	for _, ev := range b.Poll() {
		if n, ok := ev.(model.NoticeEvent); ok && strings.Contains(n.Text, "too old") {
			return
		}
	}
	t.Fatal("no notice that the message is too old")
}

// A message deleted while Restricted chat was on: the delete couldn't be
// read, and once it's off the phone answers the request for the message with
// nothing. The message shows as deleted; one nobody deleted keeps waiting.
func TestDeletedWhileRestricted(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := types.NewJID("120363301345388226", types.GroupServer)
	vivy := types.NewJID("52416300998887", types.HiddenUserServer)
	agus := types.NewJID("112997049577684", types.HiddenUserServer)
	at := time.Unix(1_796_667_940, 0)
	b.clock = func() time.Time { return at.Add(time.Hour) } // deletes older than 14 days go
	info := func(id string, from types.JID, sec int, edit types.EditAttribute) types.MessageInfo {
		return types.MessageInfo{MessageSource: types.MessageSource{Chat: group, Sender: from, IsGroup: true}, ID: id,
			Timestamp: at.Add(time.Duration(sec) * time.Second), Type: "text", Edit: edit}
	}
	b.setLimitSharing(ctx, group.String(), true, at.Unix()-60, true)
	// M0 just failed to decrypt: no delete kept is its.
	b.handle(&events.UndecryptableMessage{Info: info("M0", vivy, -30, "")})
	b.handle(&events.UndecryptableMessage{Info: info("M1", vivy, 0, ""), IsUnavailable: true, UnavailableType: unavailableSenderDrop})
	b.handle(&events.UndecryptableMessage{Info: info("M2", agus, 1, ""), IsUnavailable: true, UnavailableType: unavailableSenderDrop})
	b.handle(&events.UndecryptableMessage{Info: info("D1", vivy, 5, types.EditAttributeSenderRevoke)})
	b.setLimitSharing(ctx, group.String(), false, at.Unix()+60, true)

	answer := func(req string, found bool) {
		r := &waE2E.PeerDataOperationRequestResponseMessage_PeerDataOperationResult{}
		if found {
			r.PlaceholderMessageResendResponse = &waE2E.PeerDataOperationRequestResponseMessage_PeerDataOperationResult_PlaceholderMessageResendResponse{}
		}
		me := types.NewJID("219713397325904", types.HiddenUserServer)
		b.onMessage(&events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: me, Sender: me, IsFromMe: true},
			ID: "P" + req, Timestamp: at.Add(2 * time.Minute), Category: "peer"},
			Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_PEER_DATA_OPERATION_REQUEST_RESPONSE_MESSAGE.Enum(),
				PeerDataOperationRequestResponseMessage: &waE2E.PeerDataOperationRequestResponseMessage{
					PeerDataOperationRequestType: waE2E.PeerDataOperationRequestType_PLACEHOLDER_MESSAGE_RESEND.Enum(),
					StanzaID:                     proto.String(req),
					PeerDataOperationResult:      []*waE2E.PeerDataOperationRequestResponseMessage_PeerDataOperationResult{r},
				}}}})
	}
	kind := func(id string) model.Kind {
		r, _ := b.store.message(ctx, group.String(), id)
		return r.Kind
	}
	epoch := b.asked.epoch(group.String())
	b.asked.put("R1", askedMsg{chat: group.String(), id: "M1", epoch: epoch})
	b.asked.put("R2", askedMsg{chat: group.String(), id: "M2", epoch: epoch})
	// Asked while it was on: an empty answer says nothing.
	b.asked.put("R0", askedMsg{chat: group.String(), id: "M1", restricted: true, epoch: epoch})
	answer("R0", false)
	if k := kind("M1"); k != model.KindWaiting {
		t.Fatalf("an answer to a request made while restricted marked M1 kind %v", k)
	}
	// Asked while it was off, then on and off again within the same second
	// as the last change: an empty answer says nothing either.
	b.asked.put("R3", askedMsg{chat: group.String(), id: "M1", epoch: epoch})
	b.setLimitSharing(ctx, group.String(), true, at.Unix()+60, true)
	b.setLimitSharing(ctx, group.String(), false, at.Unix()+60, true)
	if on := b.limitSharing(ctx, group.String()); on {
		t.Fatal("Restricted chat is still on")
	}
	answer("R3", false)
	if k := kind("M1"); k != model.KindWaiting {
		t.Fatalf("an answer to a request made before Restricted chat changed marked M1 kind %v", k)
	}
	epoch = b.asked.epoch(group.String())
	b.asked.put("R1", askedMsg{chat: group.String(), id: "M1", epoch: epoch})
	b.asked.put("R2", askedMsg{chat: group.String(), id: "M2", epoch: epoch})
	b.asked.put("R4", askedMsg{chat: group.String(), id: "M0", epoch: epoch})
	answer("R4", false)
	if k := kind("M0"); k != model.KindWaiting {
		t.Fatalf("a message that only failed to decrypt took Vivy's delete: kind %v", k)
	}
	answer("R2", false) // Agus deleted nothing
	answer("R1", false)
	if k := kind("M1"); k != model.KindDeleted {
		t.Errorf("Vivy's deleted message is kind %v", k)
	}
	if k := kind("M2"); k != model.KindWaiting {
		t.Errorf("Agus's message is kind %v, with no delete for it", k)
	}
	var left int
	_ = b.db.QueryRow(`SELECT COUNT(*) FROM wz_lost_revokes`).Scan(&left)
	if left != 0 {
		t.Errorf("%d deletes left after being used", left)
	}
}

// Turning Restricted chat on, off and on again within two minutes is noted
// three times.
func TestRestrictedOnOffOn(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := "120363301345388226@g.us"
	vivy := types.NewJID("52416300998887", types.HiddenUserServer)
	for i, on := range []bool{true, false, true} {
		if changed, at := b.setLimitSharing(ctx, group, on, 1796666042+int64(i*20), true); changed {
			b.limitSharingSystem(ctx, group, on, at, vivy)
		}
	}
	ms, _ := b.store.messages(ctx, group, 10)
	if len(ms) != 3 {
		t.Fatalf("%d notes, want 3", len(ms))
	}
	if r := b.resolve(ctx, ms[2], true); !strings.Contains(r.Text, "turned on") {
		t.Fatalf("the last note is %q", r.Text)
	}
}

// Every waiting message is read, a page at a time, newest first: none
// after the first page were asked for.
func TestWaitingPages(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := types.NewJID("120363301345388226", types.GroupServer)
	vivy := types.NewJID("52416300998887", types.HiddenUserServer)
	at := time.Unix(1_796_667_940, 0)
	b.clock = func() time.Time { return at.Add(time.Hour) }
	const n = 2*waitingAsked + 50
	for i := range n {
		// Pairs share a second, so pages break inside one.
		b.handle(&events.UndecryptableMessage{Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: group, Sender: vivy, IsGroup: true},
			ID:            fmt.Sprintf("M%04d", i), Timestamp: at.Add(time.Duration(i/2) * time.Second), Type: "text"},
			IsUnavailable: true, UnavailableType: unavailableSenderDrop})
	}
	cut := b.now().Add(-waitingMaxAge).Unix()
	seen := map[string]bool{}
	var prev waitingCursor
	for ws, _ := b.waitingPage(ctx, group, true, cut, waitingCursor{}); len(ws) > 0; ws, _ = b.waitingPage(ctx, group, true, cut, prev) {
		for _, w := range ws {
			if seen[w.id] {
				t.Fatalf("%s read twice", w.id)
			}
			if prev.id != "" && (w.ts > prev.ts || w.ts == prev.ts && w.id > prev.id) {
				t.Fatalf("%s came after %s, not older", w.id, prev.id)
			}
			seen[w.id] = true
			prev = w.waitingCursor
		}
	}
	if len(seen) != n {
		t.Fatalf("read %d of %d waiting messages", len(seen), n)
	}
}

// A chat asked for while it's being gone through is gone through again once
// that's done: every waiting message if either asked for them all.
func TestAskedRerun(t *testing.T) {
	var a askedMsgs
	if !a.start("c", true) {
		t.Fatal("a free chat wasn't claimed")
	}
	if again, _ := a.done("c"); again {
		t.Fatal("rerun with nobody asking")
	}
	a.start("c", true)
	if a.start("c", true) || a.start("c", false) || a.start("c", true) {
		t.Fatal("a busy chat was claimed twice")
	}
	if again, only := a.done("c"); !again || only {
		t.Fatalf("rerun %v, restricted only %v; want a full one", again, only)
	}
	a.start("c", false)
	a.start("c", true)
	if again, only := a.done("c"); !again || !only {
		t.Fatalf("rerun %v, restricted only %v; want the restricted ones", again, only)
	}
	if !a.start("c", false) {
		t.Fatal("a chat let go wasn't claimed again")
	}
}

// A delete that couldn't be read, kept for the phone's answers, is dropped
// once its retry comes readable and deletes the message.
func TestReadableRevokeForgotten(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := types.NewJID("120363301345388226", types.GroupServer)
	vivy := types.NewJID("52416300998887", types.HiddenUserServer)
	at := time.Unix(1_796_667_940, 0)
	b.clock = func() time.Time { return at.Add(time.Hour) }
	info := func(id string, sec int, edit types.EditAttribute) types.MessageInfo {
		return types.MessageInfo{MessageSource: types.MessageSource{Chat: group, Sender: vivy, IsGroup: true}, ID: id,
			Timestamp: at.Add(time.Duration(sec) * time.Second), Type: "text", Edit: edit}
	}
	b.onMessage(&events.Message{Info: info("M3", 0, ""), Message: &waE2E.Message{Conversation: proto.String("oops")}})
	b.handle(&events.UndecryptableMessage{Info: info("D2", 5, types.EditAttributeSenderRevoke)})
	count := func() (n int) {
		_ = b.db.QueryRow(`SELECT COUNT(*) FROM wz_lost_revokes`).Scan(&n)
		return n
	}
	if n := count(); n != 1 {
		t.Fatalf("%d deletes kept, want 1", n)
	}
	b.onMessage(&events.Message{Info: info("D2", 5, types.EditAttributeSenderRevoke), Message: &waE2E.Message{
		ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REVOKE.Enum(), Key: &waCommon.MessageKey{
			RemoteJID: proto.String(group.String()), ID: proto.String("M3"), Participant: proto.String(vivy.String())}}}})
	if r, _ := b.store.message(ctx, group.String(), "M3"); r.Message == nil || r.Kind != model.KindDeleted {
		t.Fatalf("M3 wasn't deleted: %+v", r.Message)
	}
	if n := count(); n != 0 {
		t.Errorf("%d deletes kept after the readable one came", n)
	}
}

// Waiting messages from before they were marked restricted are asked for,
// all of them, after every start until their chat's pass gets through, and
// those that came while restricted after every start.
func TestResumeLegacyWaiting(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := types.NewJID("120363301345388226", types.GroupServer)
	other := types.NewJID("120363301345388227", types.GroupServer)
	vivy := types.NewJID("52416300998887", types.HiddenUserServer)
	at := time.Unix(1_796_667_940, 0)
	b.clock = func() time.Time { return at.Add(time.Hour) }
	info := func(chat types.JID, id string) types.MessageInfo {
		return types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: vivy, IsGroup: true}, ID: id,
			Timestamp: at, Type: "text"}
	}
	b.handle(&events.UndecryptableMessage{Info: info(group, "OLD")}) // restricted reads 0
	b.handle(&events.UndecryptableMessage{Info: info(other, "NEW"), IsUnavailable: true, UnavailableType: unavailableSenderDrop})
	b.resumeWaiting(ctx) // offline: kept for the next connection
	got, _ := b.asked.takePending()
	if only, ok := got[group.String()]; !ok || only {
		t.Errorf("the older version's waiting message: asked %v, restricted only %v", ok, only)
	}
	if _, ok := got[other.String()]; !ok {
		t.Error("the restricted one wasn't asked for")
	}
	// Never asked for (offline), they're asked for again after a restart.
	b.asked = askedMsgs{}
	b.resumeWaiting(ctx)
	got, _ = b.asked.takePending()
	if only, ok := got[group.String()]; !ok || only {
		t.Errorf("after a restart: %v, want every waiting message of %s", got, group)
	}
	// Once each chat's pass got through, only the restricted ones are.
	b.finishWaiting(ctx, group.String(), false, true)
	b.finishWaiting(ctx, other.String(), true, true) // not every message: still listed
	b.asked = askedMsgs{}
	b.resumeWaiting(ctx)
	got, _ = b.asked.takePending()
	if only, ok := got[other.String()]; !ok || only || len(got) != 1 {
		t.Errorf("after the first chat's pass: %v, want only %s, every message", got, other)
	}
	b.finishWaiting(ctx, other.String(), false, true)
	b.asked = askedMsgs{}
	b.resumeWaiting(ctx)
	got, _ = b.asked.takePending()
	if only, ok := got[other.String()]; !ok || !only || len(got) != 1 {
		t.Errorf("after both passes: %v, want only the restricted one's chat", got)
	}
}

// History sync turning Restricted chat off asks for the chat's waiting
// messages as a live change does: offline, at the next connection.
func TestHistoryTurnsRestrictedOff(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := "120363301345388226@g.us"
	b.setLimitSharing(ctx, group, true, 1_796_666_000, true)
	b.asked.takePending()
	if changed, _ := b.setLimitSharing(ctx, group, false, 1_796_667_000, false); !changed {
		t.Fatal("history sync's newer setting wasn't taken")
	}
	got, _ := b.asked.takePending()
	if only, ok := got[group]; !ok || only {
		t.Errorf("after history sync turned it off: %v, want every waiting message of %s", got, group)
	}
}
