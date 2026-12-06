package wa

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waWeb"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// statusChat is the pseudo-chat status updates are posted to.
var statusChat = types.StatusBroadcastJID.String()

// statusTTL is how long a status stays visible.
const statusTTL = 24 * time.Hour

func isStatus(j types.JID) bool {
	return j.Server == types.BroadcastServer && j.User == types.StatusBroadcastJID.User
}

// storedStatus is one status update as kept in wz_status.
type storedStatus struct {
	id, sender, push string
	participant      string // the poster as the status came (sender is canonical), for its read receipt
	group            string
	fromMe           bool
	ts               time.Time
	c                content
	viewed           bool
	revoke           string // ID of a status that was deleted (ts and fromMe are the delete's)
	audience, emoji  string // the poster's audience it was shared with (audienceLabel)
	music            string // its song (musicColumn)
	channel          string // the channel post it shares (channelColumn)
	reshare          bool   // its poster lets others share it (canBeReshared)
}

// parseStatus interprets a message posted to status@broadcast.
func (b *Backend) parseStatus(ctx context.Context, evt *events.Message) (storedStatus, bool) {
	m := unwrap(evt.Message)
	if m == nil {
		return storedStatus{}, false
	}
	if pm := m.GetProtocolMessage(); pm != nil {
		if pm.GetType() == waE2E.ProtocolMessage_REVOKE && pm.GetKey().GetID() != "" {
			return storedStatus{revoke: pm.GetKey().GetID(), fromMe: evt.Info.IsFromMe, ts: evt.Info.Timestamp}, true
		}
		return storedStatus{}, false
	}
	if statusCopy(evt) {
		return storedStatus{}, false
	}
	c := describe(m)
	if c.text == "" && c.media == model.MediaNone {
		return storedStatus{}, false
	}
	s := storedStatus{
		id:     evt.Info.ID,
		sender: b.canonical(ctx, evt.Info.Sender).String(),
		push:   evt.Info.PushName,
		fromMe: evt.Info.IsFromMe,
		ts:     evt.Info.Timestamp,
		c:      c,
		music:  musicColumn(statusMusic(m)),
	}
	s.reshare, _ = canReshare(c.ctx)
	if o := channelOrigin(c.ctx); o != nil {
		s.channel = channelColumn(o, cardArea(m))
		f := c.ctx.GetForwardedNewsletterMessageInfo()
		b.log.Infof("status %s shares post %d of %s (content type %v, origin %v): %s", evt.Info.ID, o.ServerID, o.ID,
			f.GetContentType(), c.ctx.GetForwardOrigin(), fieldNames(m))
	}
	if !evt.Info.Sender.IsEmpty() {
		s.participant = evt.Info.Sender.ToNonAD().String()
	}
	s.emoji, s.audience = audienceLabel(c.ctx.GetStatusAudienceMetadata())
	if isGroupStatus(evt) {
		s.group = evt.Info.Chat.String()
		for _, a := range c.ctx.GetStatusAttributions() {
			if author, err := types.ParseJID(a.GetGroupStatus().GetAuthorJID()); err == nil && evt.Info.Sender.IsEmpty() && (author.Server == types.HiddenUserServer || author.Server == types.DefaultUserServer) {
				s.sender = b.canonical(ctx, author).String()
				s.participant = author.ToNonAD().String()
				break
			}
		}
	}
	if w := evt.SourceWebMsg; w != nil && !s.fromMe {
		st := w.GetStatus()
		s.viewed = st == waWeb.WebMessageInfo_READ || st == waWeb.WebMessageInfo_PLAYED
	}
	return s, true
}

// statusCopy reports whether a status update is another file of one posted
// just before it, which its messageContextInfo points back to (copies.go). A
// video with a song comes again that way, seconds later and without the
// song's annotation. Phones show one update, so the copy is dropped; it
// showed as a second update, without the song.
func statusCopy(evt *events.Message) bool {
	raw := evt.RawMessage
	if raw == nil {
		raw = evt.Message
	}
	id := first(copyOf(raw), copyOf(unwrap(evt.Message)))
	return id != "" && id != evt.Info.ID
}

func (s *msgStore) putStatus(ctx context.Context, x execer, st storedStatus) error {
	if st.revoke != "" {
		_, err := x.ExecContext(ctx, `DELETE FROM wz_status WHERE id = ?`, st.revoke)
		if err == nil && st.fromMe {
			_, _ = x.ExecContext(ctx, `DELETE FROM wz_receipts WHERE chat = ? AND id = ?`, statusChat, st.revoke)
			_, _ = x.ExecContext(ctx, `DELETE FROM wz_status_replies WHERE status = ?`, st.revoke)
		}
		if err == nil {
			_, _ = x.ExecContext(ctx, `DELETE FROM wz_status_mentions WHERE status = ?`, st.revoke)
			_, _ = x.ExecContext(ctx, `DELETE FROM wz_reactions WHERE chat = ? AND id = ?`, statusChat, st.revoke)
		}
		return err
	}
	var blob []byte
	if st.c.inner != nil {
		blob = marshal(st.c.inner)
	}
	_, err := x.ExecContext(ctx, `
		INSERT INTO wz_status (id, sender, push, from_me, ts, media, text, bg, thumb, media_blob, viewed, group_jid, duration, file_type, participant,
			audience, audience_emoji, music, channel, reshare)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET viewed = MAX(wz_status.viewed, excluded.viewed),
			thumb = COALESCE(excluded.thumb, wz_status.thumb),
			participant = COALESCE(NULLIF(wz_status.participant, ''), excluded.participant)`,
		st.id, st.sender, st.push, boolInt(st.fromMe), st.ts.Unix(), int(st.c.media), st.c.text, int64(st.c.bg),
		st.c.thumb, blob, boolInt(st.viewed), st.group, st.c.duration, st.c.file.Type, st.participant, st.audience, st.emoji, st.music, st.channel, boolInt(st.reshare))
	return err
}

// markStatusRevoked flags a status its poster deleted at at, keeping it
// (model.PrefKeepDeleted).
func (s *msgStore) markStatusRevoked(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE wz_status SET revoked = ? WHERE id = ? AND revoked = 0`, at.UnixMilli(), id)
	return err
}

// statusSeenByMe reports whether a receipt says you saw what it names on
// another device. Others' reads of a status are of your own.
func statusSeenByMe(e *events.Receipt) bool {
	switch e.Type {
	case types.ReceiptTypeReadSelf, types.ReceiptTypePlayedSelf:
		return true
	case types.ReceiptTypeRead, types.ReceiptTypePlayed:
		return e.IsFromMe
	}
	return false
}

// statusesSeen marks the statuses among ids viewed: those of group (a
// group's stories), or of status@broadcast when group is "". It returns
// how many of ids are such statuses.
func (s *msgStore) statusesSeen(ctx context.Context, group string, ids []types.MessageID) int64 {
	if len(ids) == 0 {
		return 0
	}
	args := []any{group}
	for _, id := range ids {
		args = append(args, id)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE wz_status SET viewed = 1 WHERE group_jid = ? AND id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return n
}

func (s *msgStore) setStatusViewed(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	_, err := s.db.ExecContext(ctx, `UPDATE wz_status SET viewed = 1 WHERE id IN (`+placeholders(len(ids))+`)`, args...)
	return err
}

// statusMessage rebuilds a stored status update for a reply's context:
// media keep their original (downloadable) message, text keeps its
// background color.
func (s *msgStore) statusMessage(ctx context.Context, id string) *waE2E.Message {
	var (
		media int
		text  string
		bg    int64
		blob  []byte
	)
	err := s.db.QueryRowContext(ctx, `SELECT media, text, bg, media_blob FROM wz_status WHERE id = ?`, id).
		Scan(&media, &text, &bg, &blob)
	if err != nil {
		return &waE2E.Message{Conversation: proto.String("")}
	}
	if len(blob) > 0 {
		if m := mediaMessage(model.Media(media), blob); m != nil {
			return m
		}
	}
	et := &waE2E.ExtendedTextMessage{Text: proto.String(text)}
	if bg != 0 {
		et.BackgroundArgb = proto.Uint32(uint32(bg))
	}
	return &waE2E.Message{ExtendedTextMessage: et}
}

type statusRow struct {
	sender, push string
	group        string
	fromMe       bool
	u            *model.StatusUpdate
}

// dropStatuses deletes updates older than before and returns their IDs.
func (s *msgStore) dropStatuses(ctx context.Context, before time.Time) []string {
	rows, err := s.db.QueryContext(ctx, `DELETE FROM wz_status WHERE ts < ? RETURNING id`, before.Unix())
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	// So do the mentions of them, and those of statuses that never came
	// (the poster hid them from you), once their message is as old.
	_, _ = s.db.ExecContext(ctx, `DELETE FROM wz_status_mentions WHERE NOT EXISTS (SELECT 1 FROM wz_messages m
		WHERE m.chat = wz_status_mentions.chat AND m.id = wz_status_mentions.id AND m.ts >= ?)`, before.Unix())
	// Who saw them and replied goes with them.
	for _, id := range ids {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM wz_receipts WHERE chat = ? AND id = ?`, statusChat, id)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM wz_status_replies WHERE status = ?`, id)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM wz_status_mentions WHERE status = ?`, id)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM wz_reactions WHERE chat = ? AND id = ?`, statusChat, id)
	}
	return ids
}

// recentStatuses returns updates newer than since, oldest first.
func (s *msgStore) recentStatuses(ctx context.Context, since time.Time) ([]statusRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, sender, push, from_me, ts, media, text, bg, thumb, viewed, revoked, group_jid, duration, file_type,
			audience, audience_emoji, music, channel, reshare
		FROM wz_status WHERE ts >= ? ORDER BY ts`, since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []statusRow
	for rows.Next() {
		var (
			r                     statusRow
			u                     model.StatusUpdate
			fromMe, media, viewed int
			ts, bg, revoked       int64
			music, channel        string
			reshare               int
		)
		if err := rows.Scan(&u.ID, &r.sender, &r.push, &fromMe, &ts, &media, &u.Text, &bg, &u.Thumb, &viewed, &revoked, &r.group, &u.Duration, &u.FileType,
			&u.Audience, &u.AudienceEmoji, &music, &channel, &reshare); err != nil {
			return nil, err
		}
		readMusic(&u, music)
		u.Channel, u.CardArea = readChannelColumn(channel)
		u.Time = time.Unix(ts, 0)
		u.Media = model.Media(media)
		u.Background = uint32(bg)
		if revoked != 0 {
			u.Revoked = time.UnixMilli(revoked)
		}
		// Your own ring stays green; your updates in a group's are seen
		// once you watch them, like anyone's.
		u.Viewed = viewed != 0 && (fromMe == 0 || r.group != "")
		u.FromMe = fromMe != 0
		u.SenderID = r.sender
		u.Reshare = reshare == 1
		r.fromMe = fromMe != 0
		r.u = &u
		out = append(out, r)
	}
	return out, rows.Err()
}

func (b *Backend) onStatus(e *events.Message) {
	if r := unwrap(e.Message).GetReactionMessage(); r != nil {
		b.onStatusReaction(e, r)
		return
	}
	st, ok := b.parseStatus(b.ctx, e)
	if !ok {
		if m := unwrap(e.Message); m != nil && m.GetProtocolMessage() == nil && !statusCopy(e) {
			b.log.Infof("status message %s from %s not shown: %s", e.Info.ID, e.Info.Sender, fieldNames(m))
		}
		return
	}
	// Like revoke: with Keep deleted messages on, someone else's deleted
	// status stays (until it expires) and is only flagged.
	if st.revoke != "" && !st.fromMe && b.Pref(model.PrefKeepDeleted) == "on" {
		at := st.ts
		if at.IsZero() {
			at = time.Now()
		}
		if err := b.store.markStatusRevoked(b.ctx, st.revoke, at); err != nil {
			b.log.Warnf("flag deleted status %s: %v", st.revoke, err)
			return
		}
		b.emit(model.StatusEvent{})
		return
	}
	if err := b.store.putStatus(b.ctx, b.db, st); err != nil {
		b.log.Warnf("store status %s: %v", st.id, err)
		return
	}
	// An update your phone posted says whether yours may be shared: the
	// account's Allow sharing, which isn't synced otherwise.
	if st.fromMe && st.group == "" {
		if allowed, known := canReshare(st.c.ctx); known {
			b.noteStatusSharing(b.ctx, st.ts, allowed)
		}
	}
	b.emit(model.StatusEvent{})
}

// Statuses implements model.Backend.
func (b *Backend) Statuses() []*model.StatusThread {
	ctx := b.ctx
	since := time.Now().Add(-statusTTL)
	// Old updates go, with their downloaded pictures and videos.
	for _, id := range b.store.dropStatuses(ctx, since) {
		path := b.mediaPath(statusChat, id)
		files, _ := filepath.Glob(path + ".*") // hashed cache key, including audio extensions
		for _, p := range append(files, path) {
			_ = os.Remove(p)
		}
	}
	rows, err := b.store.recentStatuses(ctx, since)
	if err != nil {
		b.log.Errorf("load statuses: %v", err)
		return nil
	}
	mutes := b.statusMutes(ctx)
	views := b.store.statusViewCounts(ctx)
	mentions := b.store.statusMentions(ctx)
	likes := b.store.statusLikes(ctx)
	byID := map[string]*model.StatusThread{}
	unsaved := map[string]bool{}
	var threads []*model.StatusThread
	for _, r := range rows {
		id := r.sender
		if r.group != "" {
			id = r.group
		} else if r.fromMe {
			id = "me"
		}
		if r.group == "" && !r.fromMe {
			un, ok := unsaved[id]
			if !ok {
				j, _ := types.ParseJID(r.sender)
				un = !b.savedContact(ctx, j)
				unsaved[id] = un
			}
			// WhatsApp shows the status updates of your saved contacts
			// only, but for one that mentioned you or a group of yours,
			// which its card in the chat opens.
			if _, mentioned := mentions[r.u.ID]; un && !mentioned {
				continue
			}
		}
		t := byID[id]
		if t == nil {
			t = &model.StatusThread{ID: r.sender, Mine: r.fromMe}
			if !r.fromMe {
				j, _ := types.ParseJID(r.sender)
				t.Name = b.statusName(ctx, j, r.push)
				if r.group == "" {
					t.Unlisted = unsaved[id]
					_, t.Muted = mutes[r.sender]
				}
			}
			if r.group != "" {
				t.ID, t.Group, t.Mine, t.Name = r.group, true, false, r.group
				if c, ok := b.store.chat(ctx, r.group); ok {
					t.Name = c.Name
				}
			}
			byID[id] = t
			threads = append(threads, t)
		}
		j, _ := types.ParseJID(r.sender)
		r.u.Sender = b.statusName(ctx, j, r.push)
		if r.fromMe {
			r.u.Sender = "You"
			r.u.Views = views[r.u.ID]
		}
		r.u.Liked = likes[r.u.ID] && !r.fromMe
		if k, ok := mentions[r.u.ID]; ok {
			r.u.MentionChat, r.u.MentionMsg = k[0], k[1]
			// Someone mentioned privately may share it whatever its
			// poster's Allow sharing says.
			if j, err := types.ParseJID(k[0]); err == nil && j.Server != types.GroupServer {
				r.u.Reshare = true
			}
		}
		if r.fromMe || r.group != "" || (r.u.Media != model.MediaNone && r.u.Media != model.MediaImage && r.u.Media != model.MediaVideo) {
			r.u.Reshare = false
		}
		t.Updates = append(t.Updates, r.u)
	}
	sort.SliceStable(threads, func(i, j int) bool {
		a, c := threads[i], threads[j]
		if a.Mine != c.Mine {
			return a.Mine
		}
		return a.Latest().Time.After(c.Latest().Time)
	})
	return threads
}

// savedContact reports whether j is in your address book. Without a
// device store (before logging in) nobody can be told apart: everyone is.
func (b *Backend) savedContact(ctx context.Context, j types.JID) bool {
	return b.client() == nil || b.lookup(ctx, j).saved != ""
}

// statusName labels a status poster: saved name, business name, push name
// (without the "~" group chats use), then the phone number.
func (b *Backend) statusName(ctx context.Context, j types.JID, push string) string {
	n := b.lookup(ctx, j)
	return first(n.saved, n.business, n.push, push, n.phone, n.redacted, j.User)
}

// ViewStatus marks a status as seen and tells its poster, unless ghost
// mode is on: a read receipt to status@broadcast (a group story's group)
// naming the poster as the status came, which also shows it seen on your
// phone.
func (b *Backend) ViewStatus(threadID, statusID string) {
	_ = b.store.setStatusViewed(b.ctx, []string{statusID})
	cli := b.client()
	if cli == nil || !cli.IsConnected() || b.ghost() {
		return
	}
	var author, participant, group string
	var fromMe bool
	if err := b.db.QueryRowContext(b.ctx, `SELECT sender, participant, group_jid, from_me FROM wz_status WHERE id = ?`, statusID).
		Scan(&author, &participant, &group, &fromMe); err != nil || fromMe {
		return
	}
	chat := types.StatusBroadcastJID
	if group != "" {
		var err error
		if chat, err = types.ParseJID(group); err != nil {
			return
		}
	}
	sender, err := types.ParseJID(first(participant, author))
	if err != nil || sender.IsEmpty() {
		return
	}
	go func() {
		if err := cli.MarkRead(b.ctx, []types.MessageID{statusID}, time.Now(), chat, sender); err != nil {
			b.log.Debugf("mark status read: %v", err)
		}
	}()
}

// Who saw your status updates: their read receipts, kept in wz_receipts
// under status@broadcast like a message's. Someone with read receipts off
// sends none, and so isn't counted, as on WhatsApp.

// onStatusView stores a read receipt of your own status updates.
func (b *Backend) onStatusView(e *events.Receipt) {
	if e.IsFromMe || e.Sender.IsEmpty() || (e.Type != types.ReceiptTypeRead && e.Type != types.ReceiptTypePlayed) {
		return
	}
	ctx := b.ctx
	who := b.canonical(ctx, e.Sender).String()
	ts := e.Timestamp.Unix()
	for _, id := range e.MessageIDs {
		if err := b.store.putReceipt(ctx, b.db, personReceipt{chat: statusChat, id: string(id), who: who, read: ts}); err != nil {
			b.log.Warnf("store status view: %v", err)
			return
		}
	}
	b.emit(model.StatusEvent{})
}

// statusViewCounts returns how many people saw each status update.
func (s *msgStore) statusViewCounts(ctx context.Context) map[string]int {
	rows, err := s.db.QueryContext(ctx, `SELECT id, count(*) FROM wz_receipts WHERE chat = ? AND read != 0 GROUP BY id`, statusChat)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

// noteStatusReply remembers a message someone sent that quotes one of
// your status updates, for StatusViews.
func (b *Backend) noteStatusReply(ctx context.Context, r rawMsg) {
	q := r.quote
	if q == nil || q.id == "" || r.FromMe || q.remote != statusChat {
		return
	}
	res, err := b.db.ExecContext(ctx, `INSERT OR IGNORE INTO wz_status_replies (status, chat, id)
		SELECT ?1, ?2, ?3 WHERE EXISTS (SELECT 1 FROM wz_status WHERE id = ?1 AND from_me = 1)`, q.id, r.ChatID, r.ID)
	if err != nil {
		b.log.Warnf("store status reply: %v", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		b.emit(model.StatusEvent{})
	}
}

// StatusViews implements model.Backend.
func (b *Backend) StatusViews(statusID string) model.StatusViews {
	ctx := b.ctx
	var v model.StatusViews
	for _, r := range b.store.receipts(ctx, statusChat, statusID) {
		j, err := types.ParseJID(r.who)
		if err != nil || r.read == 0 || b.isMe(j) {
			continue
		}
		v.Viewers = append(v.Viewers, model.StatusViewer{ID: r.who, Name: b.statusName(ctx, j, ""), At: time.Unix(r.read, 0)})
	}
	// Who reacted (liked it): beside their view, or as one when their
	// read receipt didn't come (read receipts off).
	if rs, err := b.store.reactions(ctx, b.db, statusChat, statusID); err == nil {
		for _, r := range rs {
			i := slices.IndexFunc(v.Viewers, func(x model.StatusViewer) bool { return x.ID == r.who })
			if i >= 0 {
				v.Viewers[i].Reaction = r.emoji
				continue
			}
			j, err := types.ParseJID(r.who)
			if err != nil || r.who == meVoter || r.who == oldReactor {
				continue
			}
			v.Viewers = append(v.Viewers, model.StatusViewer{ID: r.who, Name: b.statusName(ctx, j, ""), At: time.UnixMilli(r.ts), Reaction: r.emoji})
		}
	}
	sort.SliceStable(v.Viewers, func(i, j int) bool { return v.Viewers[i].At.After(v.Viewers[j].At) })

	rows, err := b.db.QueryContext(ctx, `SELECT chat, id FROM wz_status_replies WHERE status = ?`, statusID)
	if err != nil {
		return v
	}
	var at [][2]string
	for rows.Next() {
		var chat, id string
		if rows.Scan(&chat, &id) == nil {
			at = append(at, [2]string{chat, id})
		}
	}
	rows.Close()
	for _, k := range at {
		r, ok := b.store.message(ctx, k[0], k[1])
		if !ok || r.Kind == model.KindDeleted {
			continue
		}
		chat, _ := types.ParseJID(k[0])
		m := b.resolve(ctx, r, chat.Server == types.GroupServer)
		who := chat
		if j, err := types.ParseJID(m.SenderID); err == nil && !j.IsEmpty() {
			who = j
		}
		who = b.canonical(ctx, who) // as the viewers are named
		v.Replies = append(v.Replies, model.StatusReply{ID: who.String(), Name: b.statusName(ctx, who, ""), Msg: m})
	}
	sort.SliceStable(v.Replies, func(i, j int) bool { return v.Replies[i].Msg.Time.Before(v.Replies[j].Msg.Time) })
	return v
}
