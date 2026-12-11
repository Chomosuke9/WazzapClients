package wa

import (
	"fmt"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestReactHolds checks that a sticker reaction taken out to make room
// for one being sent comes back, with the payload it was last sent with,
// only if nothing deleted it, its message or the account's data while it
// was held, in whichever order a delete for everyone comes.
func TestReactHolds(t *testing.T) {
	b := testBackend(t)
	h, s := &b.reactHolds, &b.store
	const chat = "g@g.us"
	n := 0
	setup := func() (parent string, r stickerReact) {
		t.Helper()
		n++
		parent = "m" + string(rune('a'+n))
		m := &model.Message{ID: parent, ChatID: chat, Kind: model.KindText, Text: "hi", Time: time.Unix(1_800_000_000, 0)}
		if err := s.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{Conversation: proto.String("hi")})}); err != nil {
			t.Fatal(err)
		}
		r = stickerReact{sid: "s" + parent, who: meVoter, ts: 1, payload: []byte("before")}
		if err := s.putStickerReact(b.ctx, b.db, chat, parent, r); err != nil {
			t.Fatal(err)
		}
		return parent, r
	}
	payload := func(sid string) string {
		raw, err := s.stickerReactPayload(b.ctx, chat, sid)
		if err != nil {
			return "<none>"
		}
		return string(raw)
	}
	take := func(parent, sid string, gen uint64) string {
		t.Helper()
		key, ok := h.displace(b.ctx, s, chat, parent, sid, gen, 0)
		if !ok {
			t.Fatal("not taken out")
		}
		if payload(sid) != "<none>" {
			t.Fatal("still in the store")
		}
		return key
	}
	revoke := func(sid string) {
		b.revoke(b.ctx, chat, parsed{target: sid, msg: storedMsg{Message: &model.Message{ChatID: chat, ID: "rv", Time: time.Unix(1_800_000_000, 0)}}})
	}

	// Sent meanwhile, then put back: with the payload it was sent with.
	p, r := setup()
	key := take(p, r.sid, h.generation())
	h.setPayload(b.ctx, s, chat, r.sid, []byte("sent"))
	h.release(b.ctx, s, key, true, 0)
	if got := payload(r.sid); got != "sent" {
		t.Errorf("put back with payload %q", got)
	}
	// Released without restoring (the send went): it stays out.
	p, r = setup()
	h.release(b.ctx, s, take(p, r.sid, h.generation()), false, 0)
	if payload(r.sid) != "<none>" {
		t.Error("put back after the send went")
	}

	// Deleted for everyone while held: it doesn't come back.
	p, r = setup()
	key = take(p, r.sid, h.generation())
	revoke(r.sid)
	h.release(b.ctx, s, key, true, 0)
	if payload(r.sid) != "<none>" {
		t.Error("a reaction deleted while it was held came back")
	}
	// Deleted right after it's back: it goes.
	p, r = setup()
	h.release(b.ctx, s, take(p, r.sid, h.generation()), true, 0)
	revoke(r.sid)
	if payload(r.sid) != "<none>" {
		t.Error("a reaction deleted after it came back stayed")
	}

	// Deleted before a send takes it out: there's nothing to take, nor
	// to put back.
	p, r = setup()
	revoke(r.sid)
	if _, ok := h.displace(b.ctx, s, chat, p, r.sid, h.generation(), 0); ok {
		t.Error("a reaction deleted before it was taken out was taken")
	}
	h.release(b.ctx, s, chat+"/"+r.sid, true, 0)
	if payload(r.sid) != "<none>" {
		t.Error("a reaction deleted before it was taken out came back")
	}

	// Its message deleted for you, or for everyone, while held.
	p, r = setup()
	key = take(p, r.sid, h.generation())
	if err := s.deleteMessage(b.ctx, chat, p); err != nil {
		t.Fatal(err)
	}
	h.release(b.ctx, s, key, true, 0)
	if payload(r.sid) != "<none>" {
		t.Error("a reaction to a message deleted for you came back")
	}
	p, r = setup()
	key = take(p, r.sid, h.generation())
	if err := s.markDeleted(b.ctx, chat, p, ""); err != nil {
		t.Fatal(err)
	}
	h.release(b.ctx, s, key, true, 0)
	if payload(r.sid) != "<none>" {
		t.Error("a reaction to a message deleted for everyone came back")
	}

	// A wipe while held, and one between a send's start and its taking
	// a reaction out: neither comes back.
	p, r = setup()
	key = take(p, r.sid, h.generation())
	h.wipe(func() {})
	h.release(b.ctx, s, key, true, 0)
	if payload(r.sid) != "<none>" {
		t.Error("a reaction held across a wipe came back")
	}
	p, r = setup()
	gen := h.generation()
	h.wipe(func() {})
	h.release(b.ctx, s, take(p, r.sid, gen), true, 0)
	if payload(r.sid) != "<none>" {
		t.Error("a reaction taken out by a send begun before a wipe came back")
	}
}

// TestReactHoldsConcurrent races a delete for everyone against a send
// taking the reaction out and its failure putting it back. Whichever
// comes first, at whatever step, the deleted reaction must end up gone.
func TestReactHoldsConcurrent(t *testing.T) {
	b := testBackend(t)
	h, s := &b.reactHolds, &b.store
	const chat, parent = "g@g.us", "m1"
	m := &model.Message{ID: parent, ChatID: chat, Kind: model.KindText, Text: "hi", Time: time.Unix(1_800_000_000, 0)}
	if err := s.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{Conversation: proto.String("hi")})}); err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		sid := fmt.Sprintf("s%d", i)
		if err := s.putStickerReact(b.ctx, b.db, chat, parent, stickerReact{sid: sid, who: meVoter, ts: 1, payload: []byte("p")}); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { // a send that takes it out, then fails
			defer wg.Done()
			<-start
			if key, ok := h.displace(b.ctx, s, chat, parent, sid, h.generation(), 0); ok {
				runtime.Gosched()
				h.release(b.ctx, s, key, true, 0)
			}
		}()
		go func() { // the delete for everyone
			defer wg.Done()
			<-start
			if i%2 == 1 {
				runtime.Gosched()
			}
			b.revoke(b.ctx, chat, parsed{target: sid, msg: storedMsg{Message: &model.Message{ChatID: chat, ID: "rv" + sid, Time: time.Unix(1_800_000_000, 0)}}})
		}()
		close(start)
		wg.Wait()
		if _, err := s.stickerReactPayload(b.ctx, chat, sid); err == nil {
			t.Fatalf("round %d: the deleted reaction came back", i)
		}
	}
}

// TestReactHoldsRestoreFails checks that a sticker reaction whose put back
// fails stays held, and is put back by a later try.
func TestReactHoldsRestoreFails(t *testing.T) {
	b := testBackend(t)
	h, s := &b.reactHolds, &b.store
	const chat, parent = "g@g.us", "m1"
	m := &model.Message{ID: parent, ChatID: chat, Kind: model.KindText, Text: "hi", Time: time.Unix(1_800_000_000, 0)}
	if err := s.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{Conversation: proto.String("hi")})}); err != nil {
		t.Fatal(err)
	}
	if err := s.putStickerReact(b.ctx, b.db, chat, parent, stickerReact{sid: "s1", who: meVoter, ts: 1, payload: []byte("p")}); err != nil {
		t.Fatal(err)
	}
	key, ok := h.displace(b.ctx, s, chat, parent, "s1", h.generation(), 0)
	if !ok {
		t.Fatal("not taken out")
	}
	if _, err := b.db.Exec(`CREATE TRIGGER no_reacts BEFORE INSERT ON wz_sticker_reacts BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if err := h.release(b.ctx, s, key, true, 0); err == nil {
		t.Fatal("a put back that failed reported nothing")
	}
	if _, err := b.db.Exec(`DROP TRIGGER no_reacts`); err != nil {
		t.Fatal(err)
	}
	if err := h.release(b.ctx, s, key, true, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.stickerReactPayload(b.ctx, chat, "s1"); err != nil {
		t.Error("the reaction wasn't put back by the later try")
	}
}

// TestReactHoldsAdopt checks that a held reaction (its put back still
// trying) counts as yours, and that a newer send that displaces it owns
// it: the earlier send's put back no longer brings it back, and it comes
// back only if the newer send fails too.
func TestReactHoldsAdopt(t *testing.T) {
	b := testBackend(t)
	h, s := &b.reactHolds, &b.store
	const chat, parent = "g@g.us", "m1"
	m := &model.Message{ID: parent, ChatID: chat, Kind: model.KindText, Text: "hi", Time: time.Unix(1_800_000_000, 0)}
	if err := s.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{Conversation: proto.String("hi")})}); err != nil {
		t.Fatal(err)
	}
	present := func(sid string) bool {
		_, err := s.stickerReactPayload(b.ctx, chat, sid)
		return err == nil
	}
	for _, newer := range []bool{true, false} { // the newer send fails, or goes
		sid := fmt.Sprintf("o-%v", newer)
		if err := s.putStickerReact(b.ctx, b.db, chat, parent, stickerReact{sid: sid, who: meVoter, ts: 1, payload: []byte("p")}); err != nil {
			t.Fatal(err)
		}
		n, mm := h.op(), h.op()
		key, ok := h.displace(b.ctx, s, chat, parent, sid, h.generation(), n)
		if !ok {
			t.Fatal("not taken out")
		}
		found := false
		for _, r := range h.mine(b.ctx, s, chat, parent) {
			found = found || r.sid == sid
		}
		if !found {
			t.Fatal("a held reaction doesn't count as yours")
		}
		if k, ok := h.displace(b.ctx, s, chat, parent, sid, h.generation(), mm); !ok || k != key {
			t.Fatal("the newer send couldn't displace it")
		}
		if err := h.release(b.ctx, s, key, true, n); err != nil || present(sid) {
			t.Fatalf("the earlier send's put back brought it back (err %v)", err)
		}
		_ = h.release(b.ctx, s, key, newer, mm)
		if present(sid) != newer {
			t.Errorf("newer send failed %v: reaction back %v", newer, present(sid))
		}
	}
}

// TestReactHoldsDisplaceRace races a newer send displacing a held
// reaction against the earlier send's put back of it. Whichever comes
// first, once the newer send went (and so took it back), the reaction
// must be gone.
func TestReactHoldsDisplaceRace(t *testing.T) {
	b := testBackend(t)
	h, s := &b.reactHolds, &b.store
	const chat, parent = "g@g.us", "m1"
	m := &model.Message{ID: parent, ChatID: chat, Kind: model.KindText, Text: "hi", Time: time.Unix(1_800_000_000, 0)}
	if err := s.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{Conversation: proto.String("hi")})}); err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		sid := fmt.Sprintf("o%d", i)
		if err := s.putStickerReact(b.ctx, b.db, chat, parent, stickerReact{sid: sid, who: meVoter, ts: 1, payload: []byte("p")}); err != nil {
			t.Fatal(err)
		}
		n, mm := h.op(), h.op()
		key, ok := h.displace(b.ctx, s, chat, parent, sid, h.generation(), n) // N's send failed: its put back retries
		if !ok {
			t.Fatal("not taken out")
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var mKey string
		var mOK bool
		wg.Add(2)
		go func() { // N's put back
			defer wg.Done()
			<-start
			if i%2 == 1 {
				runtime.Gosched()
			}
			_ = h.release(b.ctx, s, key, true, n)
		}()
		go func() { // M displaces it
			defer wg.Done()
			<-start
			mKey, mOK = h.displace(b.ctx, s, chat, parent, sid, h.generation(), mm)
		}()
		close(start)
		wg.Wait()
		if !mOK {
			t.Fatalf("round %d: M found nothing to displace", i)
		}
		_ = h.release(b.ctx, s, mKey, false, mm) // M went
		if _, err := s.stickerReactPayload(b.ctx, chat, sid); err == nil {
			t.Fatalf("round %d: a reaction M displaced stayed", i)
		}
	}
}

// TestTakeBackHeld checks that taking back a sticker reaction a send has
// displaced meanwhile (held) works, and keeps it from coming back when
// that send fails.
func TestTakeBackHeld(t *testing.T) {
	b := testBackend(t)
	h, s := &b.reactHolds, &b.store
	const chat, parent = "g@g.us", "m1"
	m := &model.Message{ID: parent, ChatID: chat, Kind: model.KindText, Text: "hi", Time: time.Unix(1_800_000_000, 0)}
	if err := s.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{Conversation: proto.String("hi")})}); err != nil {
		t.Fatal(err)
	}
	if err := s.putStickerReact(b.ctx, b.db, chat, parent, stickerReact{sid: "s1", who: meVoter, ts: 1, payload: []byte("p")}); err != nil {
		t.Fatal(err)
	}
	op := h.op()
	key, ok := h.displace(b.ctx, s, chat, parent, "s1", h.generation(), op)
	if !ok {
		t.Fatal("not taken out")
	}
	found := slices.ContainsFunc(h.mine(b.ctx, s, chat, parent), func(r stickerReact) bool { return r.sid == "s1" })
	if !found {
		t.Fatal("a held reaction isn't yours to take back")
	}
	h.drop(b.ctx, s, chat, "s1") // what TakeBackSticker does
	_ = h.release(b.ctx, s, key, true, op)
	if _, err := s.stickerReactPayload(b.ctx, chat, "s1"); err == nil {
		t.Error("a reaction taken back while held came back")
	}
}
