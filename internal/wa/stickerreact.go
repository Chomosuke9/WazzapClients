package wa

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waCommon"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A sticker reaction is a sticker message of its own whose
// messageContextInfo points to the message it reacts to (a
// STICKER_ANNOTATION association). WhatsApp shows it on that message's
// corner, not in the chat, so it's no message here either: parse files it
// under the message, in wz_sticker_reacts, as its payload. Taking it back
// is deleting the sticker message for everyone. A message shows each
// person's latest model.StickerReactsMax.
//
// The columns are named apart from wz_messages', so that stickerColumn can
// sit in any query of messages.
const stickerReactSchema = `
CREATE TABLE IF NOT EXISTS wz_sticker_reacts (
	rchat   TEXT NOT NULL,
	parent  TEXT NOT NULL,              -- the message reacted to
	sid     TEXT NOT NULL,              -- the sticker message's own ID
	who     TEXT NOT NULL,              -- usually a LID; meVoter for you
	rts     INTEGER NOT NULL,           -- unix milliseconds
	lottie  INTEGER NOT NULL DEFAULT 0, -- 1 for a Lottie sticker
	payload BLOB NOT NULL,              -- the waE2E message it came or went as
	PRIMARY KEY (rchat, sid)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS wz_sticker_reacts_parent ON wz_sticker_reacts (rchat, parent);
`

// stickerColumn is a message's sticker reactions, as readStickers takes
// them: a line each, tab separated. Only a sticker with a sound
// (audiosticker.go) names a sound's type in its payload.
const stickerColumn = `COALESCE((SELECT group_concat(sid || char(9) || who || char(9) || lottie || char(9) || rts ||
	char(9) || (instr(payload, CAST('audio/' AS BLOB)) > 0), char(10))
	FROM wz_sticker_reacts WHERE rchat = chat AND parent = id), '')`

// stickerReact is a sticker someone reacted to p.target with.
type stickerReact struct {
	sid     string
	who     string
	ts      int64 // unix milliseconds
	lottie  bool
	payload []byte
}

// annotates returns the ID of the message a sticker message reacts to, or
// "". The association can sit on any of the envelopes around the sticker,
// as an album's can.
func annotates(m *waE2E.Message) string {
	for i := 0; i < 5 && m != nil; i++ {
		a := m.GetMessageContextInfo().GetMessageAssociation()
		if a.GetAssociationType() == waE2E.MessageAssociation_STICKER_ANNOTATION {
			if id := a.GetParentMessageKey().GetID(); id != "" {
				return id
			}
		}
		m = unwrapOnce(m)
	}
	return ""
}

// readStickers reads what stickerColumn holds: each person's latest
// model.StickerReactsMax stickers, oldest first. Names are resolve's to
// give.
func readStickers(s string) []model.StickerReaction {
	if s == "" {
		return nil
	}
	var all []model.StickerReaction
	for _, l := range strings.Split(s, "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 5 {
			continue
		}
		ts, _ := strconv.ParseInt(f[3], 10, 64)
		all = append(all, model.StickerReaction{ID: f[0], SenderID: f[1], Me: f[1] == meVoter, Lottie: f[2] == "1", Sound: f[4] == "1", Time: time.UnixMilli(ts)})
	}
	slices.SortStableFunc(all, func(a, b model.StickerReaction) int { return a.Time.Compare(b.Time) })
	// The newest first, counting each person's.
	n := map[string]int{}
	var out []model.StickerReaction
	for i := len(all) - 1; i >= 0; i-- {
		if r := all[i]; n[r.SenderID] < model.StickerReactsMax {
			n[r.SenderID]++
			out = append(out, r)
		}
	}
	slices.Reverse(out)
	return out
}

// nameStickers gives a message's sticker reactions their senders' names.
func (b *Backend) nameStickers(ctx context.Context, m *model.Message) {
	for i := range m.Stickers {
		r := &m.Stickers[i]
		if r.Me {
			r.SenderID, r.Sender = b.ownJID(m.ChatID).String(), "You"
		} else {
			r.Sender = b.senderNameStr(ctx, r.SenderID, "")
		}
	}
}

// putStickerReact stores a sticker reaction to the message parent, or the
// payload it went out as.
func (s *msgStore) putStickerReact(ctx context.Context, x execer, chat, parent string, r stickerReact) error {
	_, err := x.ExecContext(ctx, `INSERT INTO wz_sticker_reacts (rchat, parent, sid, who, rts, lottie, payload)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (rchat, sid) DO UPDATE SET payload = excluded.payload`,
		chat, parent, r.sid, r.who, r.ts, boolInt(r.lottie), r.payload)
	return err
}

// dropStickerReact removes the sticker reaction whose sticker message is
// sid and returns the message it reacted to, or "" when sid isn't one.
func (s *msgStore) dropStickerReact(ctx context.Context, chat, sid string) (parent string) {
	_ = s.db.QueryRowContext(ctx, `DELETE FROM wz_sticker_reacts WHERE rchat = ? AND sid = ? RETURNING parent`,
		chat, sid).Scan(&parent)
	return parent
}

// setStickerReactPayload updates the payload of the sticker reaction sid,
// if it is still there: another of yours may have taken it out meanwhile.
func (s *msgStore) setStickerReactPayload(ctx context.Context, chat, sid string, payload []byte) {
	_, _ = s.db.ExecContext(ctx, `UPDATE wz_sticker_reacts SET payload = ? WHERE rchat = ? AND sid = ?`, payload, chat, sid)
}

// reactHolds are sticker reactions of yours taken out to make room for
// one still being sent. They come back if it fails, as they were last (a
// held one being sent itself gets its payload once it's sent), unless
// they were deleted meanwhile (for everyone, from another device), were
// never sent themselves, or their message or the account's data went.
//
// Every change to a held reaction's row goes through reactHolds, under
// its lock with the hold's own change: taking it out, its payload, a
// delete, putting it back and a wipe. So no ordering of them, in any
// goroutines, leaves a hold and its row disagreeing.
type reactHolds struct {
	mu  sync.Mutex
	ops uint64                // sends counted (op)
	gen uint64                // wipes of the account's data
	m   map[string]*heldReact // by chat/sid
}

type heldReact struct {
	chat, parent string
	r            stickerReact
	gen          uint64 // the wipes when what took it out began
	gone         bool   // deleted since
	// owner is the send holding it: the one that took it out, or a newer
	// one that displaced it while it waited to come back (adopt). Only
	// its owner releases it.
	owner uint64
}

// op returns a number for a send of a sticker reaction, its holds' owner.
func (h *reactHolds) op() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ops++
	return h.ops
}

// mine lists your sticker reactions to parent in chat, the oldest first:
// those in the store and those held, which count as much towards the most
// you keep (one held waits to come back).
func (h *reactHolds) mine(ctx context.Context, s *msgStore, chat, parent string) []stickerReact {
	h.mu.Lock()
	defer h.mu.Unlock()
	rs := s.myStickerReactTimes(ctx, chat, parent)
	for _, x := range h.m {
		if !x.gone && x.chat == chat && x.parent == parent {
			rs = append(rs, x.r)
		}
	}
	slices.SortFunc(rs, func(a, b stickerReact) int {
		if a.ts != b.ts {
			return cmp.Compare(a.ts, b.ts)
		}
		return strings.Compare(a.sid, b.sid)
	})
	return rs
}

// displace takes your sticker reaction sid out to make room for the send
// op, which began at the wipes count gen, and holds it: from the store,
// or, while an earlier send's put back of it is still trying, from that
// send (op owns it from then on, and it comes back only if op fails
// too). In one step under the holds' lock, so a put back can't come
// between finding it held and taking it over.
func (h *reactHolds) displace(ctx context.Context, s *msgStore, chat, parent, sid string, gen, op uint64) (key string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key = chat + "/" + sid
	if x := h.m[key]; x != nil {
		if x.gone {
			return "", false
		}
		x.owner = op
		return key, true
	}
	r, ok := s.takeStickerReact(ctx, chat, sid)
	if !ok {
		return "", false
	}
	if h.m == nil {
		h.m = map[string]*heldReact{}
	}
	h.m[key] = &heldReact{chat: chat, parent: parent, r: r, gen: gen, owner: op}
	return key, true
}

// generation returns the count of wipes, for take.
func (h *reactHolds) generation() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gen
}

// setPayload gives the sticker reaction sid the payload it was sent with,
// in the store or, while it's held, in its hold.
func (h *reactHolds) setPayload(ctx context.Context, s *msgStore, chat, sid string, p []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s.setStickerReactPayload(ctx, chat, sid, p)
	if x := h.m[chat+"/"+sid]; x != nil {
		x.r.payload = p
	}
}

// drop removes the sticker reaction sid, from the store or, while it's
// held, for good, and returns the message it reacted to if it was in the
// store.
func (h *reactHolds) drop(ctx context.Context, s *msgStore, chat, sid string) (parent string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if x := h.m[chat+"/"+sid]; x != nil {
		x.gone = true
	}
	return s.dropStickerReact(ctx, chat, sid)
}

// release ends key's hold, and puts its reaction back if restore is set
// and it may come back: not deleted, no wipe since its send began, and
// its message still there and not deleted. A put back that fails keeps
// the hold and returns its error: releasing it again tries again, the
// guards checked anew.
func (h *reactHolds) release(ctx context.Context, s *msgStore, key string, restore bool, op uint64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	x := h.m[key]
	if x != nil && x.owner != op {
		return nil // a newer send displaced it: it's that one's now
	}
	if restore && x != nil && !x.gone && x.gen == h.gen {
		if err := s.restoreStickerReact(ctx, x.chat, x.parent, x.r); err != nil {
			return err
		}
	}
	delete(h.m, key)
	return nil
}

// wipe runs the wipe of the account's data, after which no held reaction
// comes back, nor one taken out by a send that began before it.
func (h *reactHolds) wipe(fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gen++
	for _, x := range h.m {
		x.gone = true
	}
	fn()
}

// restoreStickerReact puts back a sticker reaction taken out, if its
// message is still there and not deleted.
func (s *msgStore) restoreStickerReact(ctx context.Context, chat, parent string, r stickerReact) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO wz_sticker_reacts (rchat, parent, sid, who, rts, lottie, payload)
		SELECT ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM wz_messages WHERE chat = ? AND id = ? AND kind != ?)
		ON CONFLICT (rchat, sid) DO NOTHING`,
		chat, parent, r.sid, r.who, r.ts, boolInt(r.lottie), r.payload, chat, parent, int(model.KindDeleted))
	return err
}

// takeStickerReact removes the sticker reaction sid and returns it, to be
// put back with putStickerReact.
func (s *msgStore) takeStickerReact(ctx context.Context, chat, sid string) (r stickerReact, ok bool) {
	var lottie int
	err := s.db.QueryRowContext(ctx, `DELETE FROM wz_sticker_reacts WHERE rchat = ? AND sid = ?
		RETURNING sid, who, rts, lottie, payload`, chat, sid).Scan(&r.sid, &r.who, &r.ts, &lottie, &r.payload)
	r.lottie = lottie != 0
	return r, err == nil
}

// myStickerReactTimes lists your sticker reactions to parent, with their
// times.
func (s *msgStore) myStickerReactTimes(ctx context.Context, chat, parent string) (rs []stickerReact) {
	rows, err := s.db.QueryContext(ctx, `SELECT sid, rts FROM wz_sticker_reacts WHERE rchat = ? AND parent = ? AND who = ?`,
		chat, parent, meVoter)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		r := stickerReact{who: meVoter}
		if rows.Scan(&r.sid, &r.ts) == nil {
			rs = append(rs, r)
		}
	}
	return rs
}

// myStickerReacts lists the sticker messages you reacted to a message
// with, the oldest first.
func (s *msgStore) myStickerReacts(ctx context.Context, chat, parent string) (sids []string) {
	rows, err := s.db.QueryContext(ctx, `SELECT sid FROM wz_sticker_reacts WHERE rchat = ? AND parent = ? AND who = ?
		ORDER BY rts, sid`, chat, parent, meVoter)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var sid string
		if rows.Scan(&sid) == nil {
			sids = append(sids, sid)
		}
	}
	return sids
}

// stickerReactPayload returns the payload of the sticker reaction sid.
func (s *msgStore) stickerReactPayload(ctx context.Context, chat, sid string) (raw []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT payload FROM wz_sticker_reacts WHERE rchat = ? AND sid = ?`, chat, sid).Scan(&raw)
	return
}

// foldStickerReacts files the sticker reactions an older version stored as
// messages of the chat under the messages they react to, once.
func (s *msgStore) foldStickerReacts(ctx context.Context) error {
	const done = "sticker_reacts_folded"
	if s.meta(ctx, done) != "" {
		return nil
	}
	type found struct {
		chat, parent string
		stickerReact
	}
	var all []found
	rows, err := s.db.QueryContext(ctx, `SELECT chat, id, sender_jid, from_me, ts, raw_payload FROM wz_messages
		WHERE media = ? AND raw_payload IS NOT NULL`, int(model.MediaSticker))
	if err != nil {
		return err
	}
	for rows.Next() {
		var (
			f      found
			fromMe bool
			ts     int64
		)
		if err := rows.Scan(&f.chat, &f.sid, &f.who, &fromMe, &ts, &f.payload); err != nil {
			rows.Close()
			return err
		}
		c, pm := describeRaw(f.payload)
		if pm == nil {
			continue
		}
		if f.parent = annotates(pm); f.parent == "" || f.parent == f.sid {
			continue
		}
		if fromMe {
			f.who = meVoter
		}
		f.ts, f.lottie = ts*1000, c.lottie
		all = append(all, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, f := range all {
		if err := s.putStickerReact(ctx, tx, f.chat, f.parent, f.stickerReact); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM wz_messages WHERE chat = ?1 AND id = ?2`, f.chat, f.sid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM wz_receipts WHERE chat = ?1 AND id = ?2`, f.chat, f.sid); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.setMetaValue(ctx, done, "1")
}

// stickerMessageOf returns the sticker a sticker message (of a chat, or
// of the picker) sends, without its context, and its file when that is
// still to upload: a sticker of a pack's zip. It reports false, with a
// notice, when the sticker can't be sent.
func (b *Backend) stickerMessageOf(sticker *model.Message) (e *waE2E.StickerMessage, data []byte, ok bool) {
	if sticker.ChatID == stickerChat && strings.HasPrefix(sticker.ID, encStickerPrefix) {
		b.emit(model.NoticeEvent{Text: "This sticker is still loading."})
		return nil, nil, false
	}
	if e, data, loading := b.stickerUpload(sticker); loading {
		b.emit(model.NoticeEvent{Text: "This sticker is still loading."})
		return nil, nil, false
	} else if e != nil {
		e.FileLength = proto.Uint64(uint64(len(data)))
		return e, data, true
	}
	media, blob, err := b.store.mediaBlob(b.ctx, sticker.ChatID, sticker.ID)
	e = &waE2E.StickerMessage{}
	if err != nil || media != model.MediaSticker || len(blob) == 0 || proto.Unmarshal(blob, e) != nil {
		return nil, nil, false
	}
	e.ContextInfo = nil
	return e, nil, true
}

// stickerReactMessage is the message that reacts with e to the message
// whose key is parent. A sticker with a sound goes in its envelope, with
// the association outside, beside the secret.
func stickerReactMessage(e *waE2E.StickerMessage, parent *waCommon.MessageKey) *waE2E.Message {
	return wrapSound(&waE2E.Message{StickerMessage: e, MessageContextInfo: &waE2E.MessageContextInfo{
		MessageSecret: messageSecret(),
		MessageAssociation: &waE2E.MessageAssociation{
			AssociationType:  waE2E.MessageAssociation_STICKER_ANNOTATION.Enum(),
			ParentMessageKey: parent,
		},
	}})
}

// ReactSticker implements model.Backend.
func (b *Backend) ReactSticker(m *model.Message, sticker *model.Message) {
	cli := b.connected()
	jid, err := types.ParseJID(m.ChatID)
	if cli == nil || err != nil || isChannel(jid) {
		return
	}
	if sticker == nil {
		return
	}
	ctx, chat := b.ctx, m.ChatID
	gen := b.reactHolds.generation() // before anything is read: a wipe after it is seen
	wipes := b.wipes.Load()
	e, data, ok := b.stickerMessageOf(sticker)
	if !ok {
		return
	}
	premium := e.Premium // its own, which the recent sticker keeps
	b.markPremium(e)
	msg := stickerReactMessage(e, cli.BuildMessageKey(jid, b.senderOf(m), m.ID))
	r := stickerReact{sid: cli.GenerateMessageID(), who: meVoter, lottie: e.GetIsLottie(), payload: marshal(msg)}
	go func() {
		// One send to a message at a time, from choosing what it displaces
		// to taking that back or putting it back: two at once at the most
		// you keep each counted the other's and displaced too much, or
		// put back what the other displaced.
		mu := b.reactLock(chat, m.ID)
		mu.Lock()
		defer mu.Unlock()
		op := b.reactHolds.op()
		// Its time is taken in turn, so the newest you keep are the last
		// sent, whatever order the sends began in.
		r.ts = b.sendTime().UnixMilli()
		var old, dropped []string
		stored := false
		if !b.sameAccount(wipes, func() {
			// Past the most each person keeps, your oldest go.
			mine := b.reactHolds.mine(ctx, &b.store, chat, m.ID)
			for _, o := range mine[:max(len(mine)-(model.StickerReactsMax-1), 0)] {
				old = append(old, o.sid)
			}
			if err := b.store.putStickerReact(ctx, b.db, chat, m.ID, r); err != nil {
				b.log.Errorf("store sticker reaction: %v", err)
				return
			}
			stored = true
			// They leave the list at once, but come back if this one
			// doesn't go: everyone else still has them.
			for _, sid := range old {
				if key, ok := b.reactHolds.displace(ctx, &b.store, chat, m.ID, sid, gen, op); ok {
					dropped = append(dropped, key)
				}
			}
			// The picture is already on disk: the reaction shows it at once.
			if file, err := os.ReadFile(b.mediaPath(sticker.ChatID, sticker.ID)); err == nil {
				path := b.mediaPath(chat, r.sid)
				_ = os.MkdirAll(filepath.Dir(path), 0o700)
				_ = os.WriteFile(path, file, 0o600)
			}
		}) {
			return // logged out since
		}
		if !stored {
			// Not sent without its row: nothing here could take it back.
			b.emit(model.NoticeEvent{Text: "Couldn't send the reaction."})
			return
		}
		b.emitMessage(chat, m.ID)
		err := error(nil)
		if data != nil {
			err = b.uploadSticker(ctx, cli, e, data)
		}
		setPayload := func() {
			b.reactHolds.setPayload(ctx, &b.store, chat, r.sid, marshal(msg))
		}
		if err == nil {
			setPayload()
			_, err = b.sendMessage(ctx, cli, jid, msg, whatsmeow.SendRequestExtra{ID: r.sid})
		}
		if err != nil {
			b.log.Warnf("react with a sticker in %s: %v", chat, err)
			b.reactHolds.drop(ctx, &b.store, chat, r.sid)
			for _, key := range dropped {
				b.restoreHeld(ctx, key, chat, m.ID, op)
			}
			b.emitMessage(chat, m.ID)
			b.emit(model.NoticeEvent{Text: "Couldn't send the reaction."})
			return
		}
		setPayload() // sending may add to it
		for _, key := range dropped {
			b.reactHolds.release(ctx, &b.store, key, false, op)
		}
		b.sameAccount(wipes, func() { b.recentSticker(stickerRecord(e, premium), time.Now(), chat, r.sid) })
		for _, sid := range old {
			b.revokeStickerReact(ctx, cli, jid, sid)
		}
	}()
}

// reactLock is the lock of the sticker reactions sent to message parent
// in chat (ReactSticker).
func (b *Backend) reactLock(chat, parent string) *sync.Mutex {
	mu, _ := b.reactLocks.LoadOrStore(chat+"\x00"+parent, new(sync.Mutex))
	return mu.(*sync.Mutex)
}

// restoreHeld puts back the sticker reaction held as key, to message
// parent in chat, trying again a few times a few seconds apart while
// that fails (a busy or full database).
func (b *Backend) restoreHeld(ctx context.Context, key, chat, parent string, op uint64) {
	for try := 0; ; try++ {
		err := b.reactHolds.release(ctx, &b.store, key, true, op)
		if err == nil {
			b.emitMessage(chat, parent)
			return
		}
		if try == 4 || ctx.Err() != nil {
			b.log.Warnf("put back a sticker reaction in %s: %v", chat, err)
			b.reactHolds.release(ctx, &b.store, key, false, op)
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(restoreRetry):
		}
	}
}

// restoreRetry is how long restoreHeld waits between tries.
var restoreRetry = 3 * time.Second

// TakeBackSticker implements model.Backend.
func (b *Backend) TakeBackSticker(m *model.Message, id string) {
	cli := b.connected()
	jid, err := types.ParseJID(m.ChatID)
	if cli == nil || err != nil || isChannel(jid) {
		return
	}
	// Yours, stored or held (displaced by a send under way).
	mine := slices.ContainsFunc(b.reactHolds.mine(b.ctx, &b.store, m.ChatID, m.ID), func(r stickerReact) bool { return r.sid == id })
	if !mine {
		return
	}
	// Through the holds, so one a send displaced meanwhile doesn't come
	// back if that send fails.
	b.reactHolds.drop(b.ctx, &b.store, m.ChatID, id)
	b.emitMessage(m.ChatID, m.ID)
	go b.revokeStickerReact(b.ctx, cli, jid, id)
}

// revokeStickerReact deletes your sticker reaction's message sid for
// everyone, which takes it back.
func (b *Backend) revokeStickerReact(ctx context.Context, cli *whatsmeow.Client, jid types.JID, sid string) {
	if _, err := b.sendMessage(ctx, cli, jid, cli.BuildRevoke(jid, types.EmptyJID, sid)); err != nil {
		b.log.Warnf("take a sticker reaction back in %s: %v", jid, err)
	}
}

// uploadSticker uploads a sticker's file and gives e its link and keys.
func (b *Backend) uploadSticker(ctx context.Context, cli *whatsmeow.Client, e *waE2E.StickerMessage, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	res, err := cli.Upload(ctx, data, whatsmeow.MediaImage)
	if err != nil {
		return err
	}
	e.URL, e.DirectPath, e.MediaKey = proto.String(res.URL), proto.String(res.DirectPath), res.MediaKey
	e.FileEncSHA256, e.FileSHA256, e.FileLength = res.FileEncSHA256, res.FileSHA256, proto.Uint64(res.FileLength)
	e.MediaKeyTimestamp = proto.Int64(time.Now().Unix())
	return nil
}

// stickerReactBlob is mediaBlob for a sticker reaction's sticker.
func (s *msgStore) stickerReactBlob(ctx context.Context, chat, sid string) ([]byte, error) {
	raw, err := s.stickerReactPayload(ctx, chat, sid)
	if err != nil {
		return nil, err
	}
	_, blob := rawMedia(raw)
	if blob == nil {
		return nil, errors.New("no sticker")
	}
	return blob, nil
}
