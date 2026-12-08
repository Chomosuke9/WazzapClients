package wa

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waWeb"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Messages "Waiting for this message" (model.KindWaiting) came without
// anything this device can read. hypermeow asks your phone for each once, as
// it comes (a placeholder resend, a PEER_DATA_OPERATION_REQUEST_MESSAGE), and
// the phone's copy replaces the placeholder (putMessage).
//
// While a chat's Restricted chat (Advanced chat privacy) is on, its members'
// phones leave linked devices out (an <unavailable type="sender_drop"/>
// stanza), and your phone answers the request with nothing ("Missing
// response in item #1"). Nothing asks again once it's off, so those messages
// waited for good: setLimitSharing asks again for a chat's when it goes off,
// and a waiting message's menu has Request again (RequestAgain).

// unavailableSenderDrop is the <unavailable type> of a message its sender's
// phone left this device out of, as phones do while Restricted chat is on.
const unavailableSenderDrop events.UnavailableType = "sender_drop"

// waitingText is a waiting message as a quote words it.
func waitingText(restricted bool) string {
	if restricted {
		return "Sent while restricted chat was on"
	}
	return "Waiting for this message"
}

// limitSharingSystem notes Restricted chat turned on or off in the chat, as
// phones do, by actor (empty when it isn't known) at at. It's called once a
// change (setLimitSharing), so it skips liveSystem's check for the same note
// nearby, which took on, off and on again within two minutes for one.
func (b *Backend) limitSharingSystem(ctx context.Context, chatID string, on bool, at time.Time, actor types.JID) {
	b.putSystem(ctx, b.liveSystemMsg(ctx, chatID, at, actor, waWeb.WebMessageInfo_CHANGE_LIMIT_SHARING, []string{onOffWord(on)}))
}

// Every client asks for one message a request, though the request takes a
// list: hypermeow, Baileys and whatsapp-rust (which cites WhatsApp Web's
// WAWebNonMessageDataRequestPlaceholderMessageResendUtils) all do.

// waitingAsked is how many of a chat's waiting messages are read at a time,
// the newest first; every page is asked for.
const waitingAsked = 200

// waitingMaxAge is the oldest message asked for: WhatsApp Web asks for none
// older than 14 days (Baileys' PLACEHOLDER_MAX_AGE_SECONDS).
const waitingMaxAge = 14 * 24 * time.Hour

// waitingGap spaces the requests for a chat's waiting messages.
const waitingGap = time.Second

// RequestAgain asks your phone again for a message still waiting.
func (b *Backend) RequestAgain(m *model.Message) {
	if m == nil || m.Kind != model.KindWaiting {
		return
	}
	if b.now().Sub(m.Time) > waitingMaxAge {
		b.emit(model.NoticeEvent{Text: "This message is too old to ask your phone for. WhatsApp asks for messages up to 14 days old."})
		return
	}
	cli := b.connected()
	if cli == nil {
		return
	}
	chat, err := types.ParseJID(m.ChatID)
	if err != nil {
		return
	}
	sender := b.senderOf(m)
	id := m.ID
	b.goWork(func() {
		if err := b.askPhone(b.ctx, cli, chat, sender, id); err != nil {
			b.log.Warnf("request %s in %s from the phone: %v", id, chat, err)
			b.emit(model.NoticeEvent{Text: "Couldn't ask your phone for this message."})
			return
		}
		b.log.Infof("asked the phone again for %s in %s", id, chat)
		b.emit(model.NoticeEvent{Text: "Asked your phone for this message. It should show once your phone sends it."})
	})
}

// rerequestWaiting asks your phone again for chat's waiting messages, once
// Restricted chat is off there (only the ones that came while it was on,
// with onlyRestricted). Offline, it's kept for the next connection
// (resumeWaiting).
func (b *Backend) rerequestWaiting(ctx context.Context, chatID string, onlyRestricted bool) {
	cli := b.client()
	if cli == nil || !cli.IsConnected() {
		b.asked.setPending(chatID, onlyRestricted)
		return
	}
	chat, err := types.ParseJID(chatID)
	if err != nil {
		return
	}
	if !b.asked.start(chatID, onlyRestricted) {
		return // already asking: it asks again once that's done
	}
	started, complete := false, false
	defer func() {
		if !started {
			b.finishWaiting(ctx, chatID, onlyRestricted, complete)
		}
	}()
	cut := b.now().Add(-waitingMaxAge).Unix()
	ws, err := b.waitingPage(ctx, chat, onlyRestricted, cut, waitingCursor{})
	if err != nil || len(ws) == 0 {
		complete = err == nil
		return
	}
	b.log.Infof("Restricted chat is off in %s: asking the phone again for its waiting messages", chatID)
	started = true
	b.goWork(func() {
		complete, failed := false, false
		defer func() { b.finishWaiting(b.ctx, chatID, onlyRestricted, complete) }()
		asked := 0
		for len(ws) > 0 {
			for _, w := range ws {
				if asked > 0 {
					select {
					case <-b.ctx.Done():
						return
					case <-time.After(waitingGap):
					}
				}
				if b.limitSharing(b.ctx, chatID) {
					return // on again: the phone would send nothing
				}
				if !cli.IsConnected() {
					b.asked.setPending(chatID, onlyRestricted)
					return
				}
				if b.now().Unix()-w.ts > int64(waitingMaxAge/time.Second) {
					complete = !failed // too old by now, and so is the rest
					return
				}
				if err := b.askPhone(b.ctx, cli, chat, w.sender, w.id); err != nil {
					b.log.Warnf("request %s in %s from the phone: %v", w.id, chatID, err)
					if !cli.IsConnected() {
						b.asked.setPending(chatID, onlyRestricted) // it went meanwhile
						return
					}
					failed = true // the pass isn't through: legacyChats keeps the chat
				}
				asked++
			}
			// The next page, older than the last one asked for.
			last := ws[len(ws)-1]
			if ws, err = b.waitingPage(b.ctx, chat, onlyRestricted, cut, last.waitingCursor); err != nil {
				return
			}
		}
		complete = !failed
		b.log.Infof("asked the phone again for %d waiting messages in %s", asked, chatID)
	})
}

// finishWaiting lets a chat go once rerequestWaiting is done with it, and
// starts another pass, from the newest, when it was asked for meanwhile. A
// pass that asked for every waiting message (complete, not onlyRestricted)
// takes the chat off the older versions' list (legacyChats).
func (b *Backend) finishWaiting(ctx context.Context, chatID string, onlyRestricted, complete bool) {
	if complete && !onlyRestricted {
		b.legacyDone(ctx, chatID)
	}
	if again, onlyRestricted := b.asked.done(chatID); again && b.ctx.Err() == nil {
		b.rerequestWaiting(b.ctx, chatID, onlyRestricted)
	}
}

// waitingCursor is where a page of waiting messages ends: they're read
// newest first, by time and then ID.
type waitingCursor struct {
	ts int64
	id string
}

type waitingMsg struct {
	waitingCursor
	sender types.JID
}

// waitingPage reads up to waitingAsked of chat's waiting messages, newest
// first, older than after (none when after is zero) and not before cut.
func (b *Backend) waitingPage(ctx context.Context, chat types.JID, onlyRestricted bool, cut int64, after waitingCursor) ([]waitingMsg, error) {
	chatID := chat.String()
	rows, err := b.db.QueryContext(ctx, `SELECT id, ts, sender_jid, from_me FROM wz_messages
		WHERE chat = ? AND kind = ? AND ts >= ? AND (restricted = 1 OR ?)
			AND (? OR ts < ? OR ts = ? AND id < ?)
		ORDER BY ts DESC, id DESC LIMIT ?`,
		chatID, int(model.KindWaiting), cut, !onlyRestricted,
		after.id == "", after.ts, after.ts, after.id, waitingAsked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ws []waitingMsg
	for rows.Next() {
		var w waitingMsg
		var senderJID string
		var fromMe bool
		if rows.Scan(&w.id, &w.ts, &senderJID, &fromMe) != nil {
			continue
		}
		w.sender = chat
		if fromMe {
			w.sender = b.ownJID(chatID)
		} else if j, err := types.ParseJID(senderJID); err == nil && !j.IsEmpty() {
			w.sender = j.ToNonAD()
		}
		ws = append(ws, w)
	}
	return ws, rows.Err()
}

// resumeWaiting asks again, once connected, for what rerequestWaiting
// couldn't ask offline, and after a start for the messages that came while
// Restricted chat was on in chats where it's off now (the first time, for
// every waiting message: older versions didn't mark them).
func (b *Backend) resumeWaiting(ctx context.Context) {
	chats, scan := b.asked.takePending()
	cut := b.now().Add(-waitingMaxAge).Unix()
	add := func(query string, onlyRestricted bool) {
		rows, err := b.db.QueryContext(ctx, query, int(model.KindWaiting), cut)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var chat string
			if rows.Scan(&chat) == nil {
				chats[chat] = mergeOnly(chats, chat, onlyRestricted)
			}
		}
	}
	if scan {
		add(`SELECT DISTINCT chat FROM wz_messages WHERE kind = ? AND restricted = 1 AND ts >= ?`, true)
		for _, chat := range b.legacyChats(ctx) {
			chats[chat] = mergeOnly(chats, chat, false)
		}
	}
	for chat, onlyRestricted := range chats {
		if !b.limitSharing(ctx, chat) {
			b.rerequestWaiting(ctx, chat, onlyRestricted)
		}
	}
}

// waitingLegacyKey keeps, in wz_meta, the chats whose waiting messages from
// older versions are still to be asked for (legacyChats), as JSON.
const waitingLegacyKey = "waiting_legacy"

// legacyChats lists the chats whose waiting messages are to be asked for
// once, every one of them: older versions didn't mark those that came while
// Restricted chat was on (their column reads 0), and their phone's empty
// answers then say nothing (phoneLacks). The list is made the first time
// and kept until each chat's pass gets through (legacyDone), restarts and
// lost connections included.
func (b *Backend) legacyChats(ctx context.Context) []string {
	b.asked.legacyMu.Lock()
	defer b.asked.legacyMu.Unlock()
	var chats []string
	if raw := b.store.meta(ctx, waitingLegacyKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &chats)
		return chats
	}
	rows, err := b.db.QueryContext(ctx, `SELECT DISTINCT chat FROM wz_messages WHERE kind = ? AND ts >= ?`,
		int(model.KindWaiting), b.now().Add(-waitingMaxAge).Unix())
	if err != nil {
		return nil
	}
	for rows.Next() {
		var chat string
		if rows.Scan(&chat) == nil {
			chats = append(chats, chat)
		}
	}
	if rows.Close() != nil || rows.Err() != nil {
		return chats // made again next time
	}
	raw, _ := json.Marshal(append([]string{}, chats...))
	_ = b.store.setMetaValue(ctx, waitingLegacyKey, string(raw))
	return chats
}

// legacyDone takes a chat off legacyChats' list.
func (b *Backend) legacyDone(ctx context.Context, chatID string) {
	b.asked.legacyMu.Lock()
	defer b.asked.legacyMu.Unlock()
	var chats []string
	if raw := b.store.meta(ctx, waitingLegacyKey); raw == "" || json.Unmarshal([]byte(raw), &chats) != nil ||
		!slices.Contains(chats, chatID) {
		return
	}
	chats = slices.DeleteFunc(chats, func(c string) bool { return c == chatID })
	raw, _ := json.Marshal(append([]string{}, chats...))
	_ = b.store.setMetaValue(ctx, waitingLegacyKey, string(raw))
}

// mergeOnly merges a request for chat's restricted waiting messages alone
// (onlyRestricted) or for all of them into those in m: all of them wins.
func mergeOnly(m map[string]bool, chat string, onlyRestricted bool) bool {
	if only, ok := m[chat]; ok {
		return only && onlyRestricted
	}
	return onlyRestricted
}

// limitSharing reads whether a chat's Restricted chat is on.
func (b *Backend) limitSharing(ctx context.Context, chatID string) bool {
	var info model.ChatInfo
	if raw := b.store.meta(ctx, "info:"+chatID); raw != "" && json.Unmarshal([]byte(raw), &info) == nil {
		return info.LimitSharing
	}
	return false
}

// A message deleted while Restricted chat is on: the delete comes to this
// device (edit="7" from its sender, "8" from an admin), but encrypted with a
// sender key that was never shared with it, so it can't be read, and it
// doesn't say which message it deletes. Once Restricted chat is off, your
// phone has no copy of a deleted message to send: it answers the request
// with nothing (the "Missing response" of a restricted message). So the
// deletes that couldn't be read are kept (wz_lost_revokes), and a waiting
// message the phone has nothing for is taken as deleted by its sender's
// own (or else an admin's), the first that came after it.

const lostRevokesSchema = `CREATE TABLE IF NOT EXISTS wz_lost_revokes (
	chat    TEXT NOT NULL,
	id      TEXT NOT NULL,              -- the delete's own ID
	revoker TEXT NOT NULL,              -- who sent it, as the stanza named them
	admin   INTEGER NOT NULL DEFAULT 0, -- 1 for an admin's (edit="8")
	ts      INTEGER NOT NULL,           -- unix seconds
	PRIMARY KEY (chat, id)
) WITHOUT ROWID;`

// askedMsg is a waiting message asked of the phone, by the request's ID,
// with the chat's Restricted chat as it was then: an empty answer to a
// request made while it was on, or before it last changed, says nothing.
type askedMsg struct {
	chat, id   string
	restricted bool
	// epoch counts the chat's Restricted chat changes when it was asked
	// for (askedMsgs.bump). Times can't tell: they're in seconds, and a
	// change at the same second as the last one is taken.
	epoch uint64
}

type askedMsgs struct {
	mu   sync.Mutex
	m    map[string]askedMsg
	busy map[string]bool // chats being asked for (rerequestWaiting)
	// again holds the chats asked for while busy, to go through once more
	// when done: true for the restricted messages alone.
	again   map[string]bool
	pending map[string]bool   // chats to ask for once connected: true for the restricted alone
	epochs  map[string]uint64 // each chat's Restricted chat changes
	// legacyMu guards the list of legacyChats in wz_meta.
	legacyMu sync.Mutex
	scanned  bool // resumeWaiting looked through every chat
}

// start claims a chat for rerequestWaiting; done lets it go. A chat already
// claimed is noted to be gone through again, every waiting message unless
// both asked for the restricted ones alone.
func (a *askedMsgs) start(chat string, onlyRestricted bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy[chat] {
		if a.again == nil {
			a.again = map[string]bool{}
		}
		a.again[chat] = mergeOnly(a.again, chat, onlyRestricted)
		return false
	}
	if a.busy == nil {
		a.busy = map[string]bool{}
	}
	a.busy[chat] = true
	return true
}

// done lets a chat go, and says whether it's to be gone through again
// (and how) since it was claimed.
func (a *askedMsgs) done(chat string) (again, onlyRestricted bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.busy, chat)
	onlyRestricted, again = a.again[chat]
	delete(a.again, chat)
	return again, onlyRestricted
}

func (a *askedMsgs) setPending(chat string, onlyRestricted bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending == nil {
		a.pending = map[string]bool{}
	}
	a.pending[chat] = mergeOnly(a.pending, chat, onlyRestricted)
}

// takePending returns the chats waiting for a connection (true for their
// restricted waiting messages alone), and whether every chat is still to be
// looked through (once a start).
func (a *askedMsgs) takePending() (map[string]bool, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	chats := a.pending
	if chats == nil {
		chats = map[string]bool{}
	}
	a.pending = nil
	scan := !a.scanned
	a.scanned = true
	return chats, scan
}

// bump counts a change of chat's Restricted chat (setLimitSharing).
func (a *askedMsgs) bump(chat string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.epochs == nil {
		a.epochs = map[string]uint64{}
	}
	a.epochs[chat]++
}

// epoch reads how many changes of chat's Restricted chat bump counted.
func (a *askedMsgs) epoch(chat string) uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.epochs[chat]
}

func (a *askedMsgs) put(req string, m askedMsg) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		a.m = map[string]askedMsg{}
	}
	a.m[req] = m
}

func (a *askedMsgs) take(req string) (askedMsg, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	m, ok := a.m[req]
	delete(a.m, req)
	return m, ok
}

// askPhone sends one request for a waiting message, remembering it so its
// answer can be read (noteWaitingAnswer).
func (b *Backend) askPhone(ctx context.Context, cli *whatsmeow.Client, chat, sender types.JID, id string) error {
	// The epoch first: a change between the two then shows as one.
	epoch := b.asked.epoch(chat.String())
	on := b.limitSharing(ctx, chat.String())
	resp, err := cli.SendPeerMessage(ctx, cli.BuildUnavailableMessageRequest(chat, sender, id))
	if err != nil {
		return err
	}
	b.asked.put(resp.ID, askedMsg{chat: chat.String(), id: id, restricted: on, epoch: epoch})
	return nil
}

// noteLostRevoke keeps a delete that came but couldn't be decrypted.
func (b *Backend) noteLostRevoke(e *events.UndecryptableMessage) {
	if e.Info.Edit != types.EditAttributeSenderRevoke && e.Info.Edit != types.EditAttributeAdminRevoke ||
		isStatus(e.Info.Chat) || isChannel(e.Info.Chat) {
		return
	}
	ctx := b.ctx
	chat := b.canonical(ctx, e.Info.Chat).String()
	_, _ = b.db.ExecContext(ctx, `INSERT OR IGNORE INTO wz_lost_revokes (chat, id, revoker, admin, ts) VALUES (?, ?, ?, ?, ?)`,
		chat, e.Info.ID, e.Info.Sender.ToNonAD().String(), boolInt(e.Info.Edit == types.EditAttributeAdminRevoke),
		e.Info.Timestamp.Unix())
	_, _ = b.db.ExecContext(ctx, `DELETE FROM wz_lost_revokes WHERE ts < ?`, b.now().Add(-waitingMaxAge).Unix())
}

// noteWaitingAnswer reads the phone's answer to a request for a waiting
// message.
func (b *Backend) noteWaitingAnswer(ctx context.Context, e *events.Message) {
	pm := e.Message.GetProtocolMessage()
	resp := pm.GetPeerDataOperationRequestResponseMessage()
	if resp == nil || resp.GetPeerDataOperationRequestType() != waE2E.PeerDataOperationRequestType_PLACEHOLDER_MESSAGE_RESEND {
		return
	}
	asked, ok := b.asked.take(resp.GetStanzaID())
	if !ok {
		return
	}
	for _, r := range resp.GetPeerDataOperationResult() {
		if r.GetPlaceholderMessageResendResponse() != nil {
			return // it came, and took the placeholder's place
		}
	}
	b.phoneLacks(ctx, asked)
}

// forgetLostRevoke drops a kept delete that turned out readable after all
// (its sender answered the retry), once apply has done what it says.
func (b *Backend) forgetLostRevoke(ctx context.Context, chat, id string) {
	if id == "" {
		return
	}
	_, _ = b.db.ExecContext(ctx, `DELETE FROM wz_lost_revokes WHERE chat = ? AND id = ?`, chat, id)
}

// phoneLacks handles a waiting message your phone has no copy of. One that
// came while Restricted chat was on, asked for while it was off and still
// off since, is one deleted, by the first delete kept for it.
func (b *Backend) phoneLacks(ctx context.Context, asked askedMsg) {
	chat, id := asked.chat, asked.id
	if asked.restricted || b.asked.epoch(chat) != asked.epoch || b.limitSharing(ctx, chat) {
		return // the phone sends nothing while it's on
	}
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	var senderJID string
	var ts int64
	// Only one that came while Restricted chat was on: one that failed to
	// decrypt otherwise wasn't left out, and a delete kept isn't its.
	if tx.QueryRowContext(ctx, `SELECT sender_jid, ts FROM wz_messages WHERE chat = ? AND id = ? AND kind = ? AND restricted = 1`,
		chat, id, int(model.KindWaiting)).Scan(&senderJID, &ts) != nil {
		return // it came meanwhile, or it's gone, or it wasn't restricted
	}
	var revokeID, revoker string
	var admin bool
	err = tx.QueryRowContext(ctx, `SELECT id, revoker, admin FROM wz_lost_revokes
		WHERE chat = ? AND ts >= ? AND (revoker = ? AND admin = 0 OR admin = 1)
		ORDER BY admin, ts LIMIT 1`, chat, ts, senderJID).Scan(&revokeID, &revoker, &admin)
	if err != nil {
		b.log.Infof("the phone has no copy of %s in %s, and no delete for it came", id, chat)
		return
	}
	by := ""
	if admin && revoker != senderJID {
		by = revoker
	}
	if r, err := tx.ExecContext(ctx, `DELETE FROM wz_lost_revokes WHERE chat = ? AND id = ?`, chat, revokeID); err != nil {
		return
	} else if n, _ := r.RowsAffected(); n != 1 {
		return
	}
	if err := b.store.markDeletedIn(ctx, tx, chat, id, by); err != nil {
		b.log.Warnf("mark %s in %s deleted: %v", id, chat, err)
		return
	}
	if err := tx.Commit(); err != nil {
		b.log.Warnf("mark %s in %s deleted: %v", id, chat, err)
		return
	}
	b.log.Infof("%s in %s was deleted while Restricted chat was on (delete %s)", id, chat, revokeID)
	b.emitMessage(chat, id)
	b.emitChat(chat)
}
