package wa

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// linkCond picks the messages whose text holds a link. The index
// wz_messages_links has the same condition, word for word, which is how
// SQLite knows it may use it.
const linkCond = `(text LIKE '%http://%' OR text LIKE '%https://%' OR text LIKE '%www.%')`

// galleryWhere is the condition that picks a GalleryKind's messages.
// "media != 0" lets SQLite use wz_messages_media: it can't tell that a
// bound media type isn't 0, and otherwise reads every message.
func galleryWhere(k model.GalleryKind) (string, []any) {
	deleted := int(model.KindDeleted)
	switch k {
	case model.GalleryDocs:
		return `media = ? AND media != 0 AND kind <> ?`, []any{int(model.MediaDocument), deleted}
	case model.GalleryLinks:
		return `kind NOT IN (?, ?) AND ` + linkCond,
			[]any{deleted, int(model.KindUnsupported)}
	case model.GalleryStarred:
		return `starred <> 0 AND kind <> ?`, []any{deleted}
	}
	// View once media isn't kept in the Media panel, as in WhatsApp.
	return `media IN (?, ?, ?) AND media != 0 AND kind NOT IN (?, ?)`, []any{int(model.MediaImage), int(model.MediaVideo), int(model.MediaGIF),
		deleted, int(model.KindViewOnce)}
}

// gallery returns a page of q's messages, and whether more follow.
func (s *msgStore) gallery(ctx context.Context, q model.GalleryQuery) ([]rawMsg, bool, error) {
	where, args := galleryWhere(q.Kind)
	if q.ChatID != "" {
		where += ` AND chat = ?`
		args = append(args, q.ChatID)
	} else {
		// Channels aren't chats, and locked chats show only in Locked chats.
		where += ` AND chat NOT LIKE '%@newsletter' AND chat NOT IN (SELECT jid FROM wz_chats WHERE locked != 0)`
	}
	switch q.From {
	case model.GalleryMine:
		where += ` AND from_me <> 0`
	case model.GalleryOthers:
		where += ` AND from_me = 0`
	}
	order := `ts DESC, rowid DESC`
	if q.Oldest {
		order = `ts, rowid`
	}
	key := model.SearchKey(q.Text)
	if q.Largest {
		return s.galleryLargest(ctx, where, args, key, q)
	}
	if key == "" {
		// Only the page's rows are read: a sort reads every column it
		// returns of every row it sorts, thumbnails included (msgThumb).
		out, err := s.queryMessages(ctx, `SELECT `+msgColumns+` FROM wz_messages WHERE rowid IN (
			SELECT rowid FROM wz_messages WHERE `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?
		) ORDER BY `+order, append(args, q.Limit+1, q.Offset)...)
		more := len(out) > q.Limit
		if more {
			out = out[:q.Limit]
		}
		return out, more, err
	}
	// Match the text in Go, like searchMessages: SearchKey folds accents
	// and case, which LIKE can't. A document matches its file name too.
	rows, err := s.db.QueryContext(ctx, `SELECT rowid, text, CASE WHEN media = ? THEN raw_payload END FROM wz_messages
		WHERE `+where+` ORDER BY `+order, append([]any{int(model.MediaDocument)}, args...)...)
	if err != nil {
		return nil, false, err
	}
	var ids []string
	skip, more := q.Offset, false
	for rows.Next() {
		var id int64
		var text string
		var doc []byte
		if err := rows.Scan(&id, &text, &doc); err != nil {
			rows.Close()
			return nil, false, err
		}
		if doc != nil {
			c, _ := describeRaw(doc)
			text += " " + c.file.Name
		}
		if !strings.Contains(model.SearchKey(text), key) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(ids) == q.Limit {
			more = true
			break
		}
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(ids) == 0 {
		return nil, false, err
	}
	out, err := s.queryMessages(ctx, `SELECT `+msgColumns+` FROM wz_messages WHERE rowid IN (`+strings.Join(ids, ",")+
		`) ORDER BY `+order)
	return out, more, err
}

// galleryLargest returns a page of the messages where picks, biggest file
// first, keeping those that match key. Sizes are in the payloads, so each
// row's is read and only its rowid and size kept.
func (s *msgStore) galleryLargest(ctx context.Context, where string, args []any, key string, q model.GalleryQuery) ([]rawMsg, bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT rowid, text, raw_payload FROM wz_messages WHERE `+where+` ORDER BY ts DESC, rowid DESC`, args...)
	if err != nil {
		return nil, false, err
	}
	type sized struct {
		id   int64
		size int64
	}
	var all []sized
	for rows.Next() {
		var id int64
		var text string
		var raw []byte
		if err := rows.Scan(&id, &text, &raw); err != nil {
			rows.Close()
			return nil, false, err
		}
		c, _ := describeRaw(raw)
		if key != "" && !strings.Contains(model.SearchKey(text+" "+c.file.Name), key) {
			continue
		}
		all = append(all, sized{id, c.file.Size})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, false, err
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].size > all[j].size })
	if q.Offset >= len(all) {
		return nil, false, nil
	}
	all = all[q.Offset:]
	more := len(all) > q.Limit
	all = all[:min(len(all), q.Limit)]
	ids := make([]string, len(all))
	var byRank strings.Builder
	byRank.WriteString("CASE rowid")
	for i, x := range all {
		ids[i] = strconv.FormatInt(x.id, 10)
		byRank.WriteString(" WHEN " + ids[i] + " THEN " + strconv.Itoa(i))
	}
	byRank.WriteString(" END")
	out, err := s.queryMessages(ctx, `SELECT `+msgColumns+` FROM wz_messages WHERE rowid IN (`+strings.Join(ids, ",")+`) ORDER BY `+byRank.String())
	return out, more, err
}

// Gallery implements model.Backend.
func (b *Backend) Gallery(q model.GalleryQuery) {
	ctx, cancel := context.WithCancel(b.ctx)
	b.galleryMu.Lock()
	if b.galleryCancel != nil {
		b.galleryCancel()
	}
	b.galleryCancel = cancel
	b.galleryMu.Unlock()
	go func() {
		defer cancel()
		raw, more, err := b.store.gallery(ctx, q)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			b.log.Errorf("gallery %+v: %v", q, err)
		}
		msgs := make([]*model.Message, len(raw))
		for i, r := range raw {
			isGroup := strings.HasSuffix(r.ChatID, "@"+types.GroupServer)
			msgs[i] = b.resolve(ctx, r, isGroup)
		}
		if ctx.Err() == nil {
			b.emit(model.GalleryEvent{Query: q, Msgs: msgs, More: more})
		}
	}()
}

// SetDisappearing implements model.Backend.
func (b *Backend) SetDisappearing(chatID string, d time.Duration) {
	cli := b.client()
	if cli == nil || !cli.IsConnected() {
		b.emit(model.NoticeEvent{Text: "You're offline. Try again once connected."})
		return
	}
	jid, err := types.ParseJID(chatID)
	if err != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		if err := cli.SetDisappearingTimer(ctx, jid, d, time.Now()); err != nil {
			b.log.Warnf("disappearing timer %s: %v", chatID, err)
			msg := "Couldn't change disappearing messages."
			if jid.Server == types.GroupServer {
				msg = groupError(err)
			}
			b.emit(model.NoticeEvent{Text: msg})
			return
		}
		if jid.Server == types.GroupServer {
			b.fetchInfo(jid)
			return
		}
		// WhatsApp keeps a contact's timer with the chat; remember it with
		// the info the panel shows.
		info := &model.ChatInfo{ID: chatID}
		if raw := b.store.meta(ctx, "info:"+chatID); raw != "" {
			_ = json.Unmarshal([]byte(raw), info)
		}
		info.Disappearing = uint32(d / time.Second)
		raw, _ := json.Marshal(info)
		_ = b.store.setMetaValue(ctx, "info:"+chatID, string(raw))
		b.setTimer(ctx, chatID, uint32(d/time.Second))
		b.emit(model.InfoEvent{ChatID: chatID})
	}()
}

// SecurityCode implements model.Backend.
func (b *Backend) SecurityCode(chatID string) {
	ev := model.SecurityCodeEvent{ChatID: chatID}
	cli := b.client()
	jid, err := types.ParseJID(chatID)
	switch {
	case err != nil || jid.Server == types.GroupServer:
		ev.Err = "Groups don't have a security code."
	case cli == nil || !cli.IsConnected():
		ev.Err = "You're offline. Try again once connected."
	}
	if ev.Err != "" {
		b.emit(ev)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		lid := jid
		if jid.Server != types.HiddenUserServer {
			if l, err := cli.Store.LIDs.GetLIDForPN(ctx, jid); err == nil && !l.IsEmpty() {
				lid = l
			}
		}
		codes, err := cli.GetIdentityVerificationCodes(ctx, lid)
		if err != nil {
			b.log.Warnf("security code %s: %v", chatID, err)
			ev.Err = "Couldn't get the security code. Try again later."
		} else {
			ev.Code = codes.NumericCode
		}
		b.emit(ev)
	}()
}

// recordMemberChanges keeps who joined, left or changed role in a group,
// for "See member changes".
func (b *Backend) recordMemberChanges(ctx context.Context, e *events.GroupInfo) {
	by := types.EmptyJID
	if e.Sender != nil {
		by = *e.Sender
	}
	pn := types.EmptyJID
	if e.SenderPN != nil {
		pn = *e.SenderPN
	}
	byName := ""
	if !by.IsEmpty() {
		byName = "You"
		if !b.isMe(by) {
			byName = b.memberName(ctx, by, pn)
		}
	}
	ts := e.Timestamp
	if ts.IsZero() {
		ts = time.Now()
	}
	add := func(js []types.JID, self, other model.MemberAction) {
		for _, j := range js {
			name := "You"
			if !b.isMe(j) {
				name = b.memberName(ctx, j, types.EmptyJID)
			}
			act, who := other, byName
			if by.IsEmpty() || by.User == j.User {
				act, who = self, ""
			}
			_, err := b.store.db.ExecContext(ctx, `INSERT INTO wz_member_changes (chat, ts, name, actor, action) VALUES (?, ?, ?, ?, ?)`,
				e.JID.String(), ts.Unix(), name, who, int(act))
			if err != nil {
				b.log.Warnf("member change %s: %v", e.JID, err)
			}
		}
	}
	add(e.Join, model.MemberJoined, model.MemberAdded)
	add(e.Leave, model.MemberLeft, model.MemberRemoved)
	add(e.Promote, model.MemberPromoted, model.MemberPromoted)
	add(e.Demote, model.MemberDemoted, model.MemberDemoted)
}

// MemberChanges implements model.Backend.
func (b *Backend) MemberChanges(chatID string) []model.MemberChange {
	rows, err := b.store.db.QueryContext(b.ctx, `SELECT ts, name, actor, action FROM wz_member_changes
		WHERE chat = ? ORDER BY ts DESC, rowid DESC LIMIT 500`, chatID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []model.MemberChange
	for rows.Next() {
		var ts int64
		var c model.MemberChange
		if rows.Scan(&ts, &c.Name, &c.By, &c.Action) != nil {
			break
		}
		c.Time = time.Unix(ts, 0)
		out = append(out, c)
	}
	return out
}
