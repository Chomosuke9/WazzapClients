package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"image"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/download"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// The methods of model.Backend, most of them the other computer's.

// How long a call that sends or changes something waits for its result, on
// the window's goroutine.
var (
	waitSend   = 150 * time.Millisecond // it shows meanwhile
	waitResult = 3 * time.Second
	waitPage   = 6 * time.Second
)

var _ interface {
	model.Backend
	model.Backgrounder
	model.PhonePairer
} = (*Backend)(nil)

// Messages.

// Messages implements model.Backend.
func (b *Backend) Messages(chatID string, limit int) []*model.Message {
	b.ahead(chatID, "PinnedMessages", "Scheduled", "SharedTheme", "Info")
	var page jsontext.Value
	// By the hundred, and one that says there are more: each message more
	// would be another answer to keep, that isn't here without the network.
	n := max((limit+98)/100, 1)*100 + 1
	if !b.ask("Page", chatID, nil, []any{"last", chatID, "", n}, &page) && n > 101 {
		b.ask("Page", chatID, nil, []any{"last", chatID, "", 101}, &page)
	}
	ms := b.readPage(chatID, page)
	// Those on their way there come last.
	for _, m := range append(b.media.waiting(chatID), b.queue.waiting(chatID)...) {
		if !slices.ContainsFunc(ms, func(x *model.Message) bool { return x.ID == m.ID }) {
			ms = append(ms, m)
		}
	}
	return ms[max(0, len(ms)-limit):]
}

// page reads messages before or from another, waiting for them.
func (b *Backend) page(which, chatID, id string, limit int) []*model.Message {
	ms, _ := b.tryPage(which, chatID, id, limit, waitPage)
	return ms
}

func (b *Backend) tryPage(which, chatID, id string, limit int, wait time.Duration) ([]*model.Message, error) {
	if wait == waitPage && b.mute.Load() {
		wait = waitNew // the window waited long enough for the last one
	}
	ctx, cancel := b.living(wait)
	defer cancel()
	var page jsontext.Value
	if err := b.now(ctx, "Page", []any{which, chatID, id, limit}, &page); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			b.mute.Store(true)
		}
		// It isn't the end of the chat: it's read once it can be.
		b.mu.Lock()
		b.missed[chatID] = true
		b.mu.Unlock()
		return nil, err
	}
	return b.readPage(chatID, page), nil
}

// MessagesBefore implements model.Backend.
func (b *Backend) MessagesBefore(chatID, id string, limit int) []*model.Message {
	return b.page("before", chatID, id, limit)
}

// MessagesFrom implements model.Backend.
func (b *Backend) MessagesFrom(chatID, id string, limit int) []*model.Message {
	return b.page("from", chatID, id, limit)
}

// FirstUnread implements model.Backend: found there, in one call, since what's
// unread may be thousands of messages.
func (b *Backend) FirstUnread(chatID string, n int) (id string) {
	b.aside("FirstUnread", []any{chatID, n}, &id)
	return id
}

// UnreadMentions implements model.Backend.
func (b *Backend) UnreadMentions(chatID, meID string, n int) (ids []string) {
	b.aside("UnreadMentions", []any{chatID, meID, n}, &ids)
	return ids
}

// aside reads what the window asks for off its goroutine (PagesAsync), so it
// can take its time. It gives up with the connection.
func (b *Backend) aside(method string, args []any, out any) {
	ctx, cancel := b.living(callMax)
	defer cancel()
	_ = b.now(ctx, method, args, out)
}

// pageFrom is MessagesFrom for what needs every page: it waits for the other
// computer when it's away.
func (b *Backend) pageFrom(chatID, id string, limit int) ([]*model.Message, error) {
	for {
		ms, err := b.tryPage("from", chatID, id, limit, callMax)
		if err == nil || !passing(err) {
			return ms, err
		}
		select {
		case <-time.After(retryMin):
		case <-b.ctx.Done():
			return nil, b.ctx.Err()
		}
	}
}

// PagesAsync implements model.Backend.
func (b *Backend) PagesAsync() bool { return true }

// MessageAt implements model.Backend.
func (b *Backend) MessageAt(chatID string, at time.Time) (id string, oldest time.Time) {
	b.ask("MessageAt", chatID, nil, []any{chatID, at}, &id, &oldest)
	return id, oldest
}

func (b *Backend) SearchMessages(chatID, query string, limit int) {
	b.do("SearchMessages", chatID, query, limit)
}

func (b *Backend) PinnedMessages(chatID string) (ms []*model.Message) {
	b.ask("PinnedMessages", chatID, nil, []any{chatID}, &ms)
	return ms
}

func (b *Backend) AlbumMessage(chatID, albumID string) (id string) {
	b.ask("AlbumMessage", chatID, nil, []any{chatID, albumID}, &id)
	return id
}

func (b *Backend) Open(chatID string)        { b.do("Open", chatID) }
func (b *Backend) MarkRead(chatIDs []string) { b.do("MarkRead", chatIDs) }

// ReportTyping implements model.Backend. It says what's happening now, so
// it doesn't wait for anything.
func (b *Backend) ReportTyping(chatID string) {
	b.queue.mu.Lock()
	idle := len(b.queue.jobs) == 0
	b.queue.mu.Unlock()
	if idle && b.connected() {
		b.do("ReportTyping", chatID)
	}
}

// knownInfo is a chat's info if it was read before, or nil.
func (b *Backend) knownInfo(chatID string) *model.ChatInfo {
	c := &b.cache
	c.mu.Lock()
	args, _ := wire.Args(chatID)
	data := c.answer(c.entry("Info", chatID, nil, args))
	c.mu.Unlock()
	var info *model.ChatInfo
	if data == nil || wire.Results(data, &info) != nil {
		return nil
	}
	return info
}

// Send implements model.Backend.
func (b *Backend) Send(chatID string, d model.Draft) *model.Message {
	if d.ID == "" {
		d.ID = model.NewMessageID()
	}
	m := &model.Message{ID: d.ID, ChatID: chatID, FromMe: true, Time: time.Now(), Receipt: model.Pending,
		Text: d.Shown(chatID, b.knownInfo(chatID)), Quote: model.QuoteOf(d.Reply)}
	if d.Link.Shown(d.Text) {
		m.Link, m.Thumb = d.Link, d.LinkThumb
	}
	if d.ViewOnce {
		m.Kind = model.KindViewOnce
	}
	j := b.doing("Send", m, chatID, d)
	if b.connected() {
		var sent *model.Message
		if err := j.wait(waitSend, &sent); err == nil || !errors.Is(err, errLate) && j.err != nil {
			return sent
		}
		b.queue.save() // the connection may be dead
	}
	cp := *m
	return &cp
}

// sendNow sends something whose message only the other computer makes. A
// message that comes late comes as an event.
func (b *Backend) sendNow(method string, args ...any) (m *model.Message) {
	j := b.do(method, args...)
	if !b.connected() {
		b.notice("It goes once " + b.Computer() + " is connected again.")
		return nil
	}
	_ = j.wait(waitResult, &m)
	return m
}

func (b *Backend) PressButton(m *model.Message, i int, row string) *model.Message {
	return b.sendNow("PressButton", m, i, row)
}

func (b *Backend) SendContacts(chatID string, contactIDs []string) *model.Message {
	return b.sendNow("SendContacts", chatID, contactIDs)
}

func (b *Backend) SendPoll(chatID string, p model.Poll) *model.Message {
	return b.sendNow("SendPoll", chatID, p)
}

func (b *Backend) SendEvent(chatID string, e model.NewEvent) *model.Message {
	return b.sendNow("SendEvent", chatID, e)
}

func (b *Backend) SendNewSticker(chatID string, webp []byte, sound *model.StickerSound, reply *model.Message) *model.Message {
	return b.sendNow("SendNewSticker", chatID, webp, sound, reply)
}

func (b *Backend) SendSticker(chatID string, sticker, reply *model.Message) {
	b.do("SendSticker", chatID, sticker, reply)
}

// SendInteractive implements model.Backend.
func (b *Backend) SendInteractive(chatID string, d model.InteractiveDraft) *model.Message {
	d.Cards = slices.Clone(d.Cards)
	var paths []*string
	if isPath(d.Header.File) {
		paths = append(paths, &d.Header.File)
	}
	for i := range d.Cards {
		if isPath(d.Cards[i].Header.File) {
			paths = append(paths, &d.Cards[i].Header.File)
		}
	}
	if len(paths) == 0 {
		return b.sendNow("SendInteractive", chatID, d)
	}
	b.post("send the message", "SendInteractive", paths, func() []any { return []any{chatID, d} })
	return nil
}

// SendPayload implements model.Backend.
func (b *Backend) SendPayload(chatID, payload string, o model.PayloadOptions) (m *model.Message, shown bool, err error) {
	if !b.connected() {
		return nil, false, errAway
	}
	if o.ID == "" {
		o.ID = model.NewMessageID()
	}
	var failed error
	if err := b.do("SendPayload", chatID, payload, o).wait(waitResult, &m, &shown, &failed); errors.Is(err, errLate) {
		// It goes; an error would have it sent again.
		return &model.Message{ID: o.ID, ChatID: chatID, FromMe: true, Time: time.Now(), Receipt: model.Pending}, false, nil
	} else if err != nil {
		return nil, false, err
	}
	return m, shown, failed
}

// SendSnippet implements model.Backend.
func (b *Backend) SendSnippet(chatID string, id int64, reply *model.Message, vars map[string]string) (m *model.Message, err error) {
	if !b.connected() {
		return nil, errAway
	}
	var failed error
	if err := b.do("SendSnippet", chatID, id, reply, vars).wait(waitResult, &m, &failed); errors.Is(err, errLate) {
		return nil, nil // it comes as an event, and so does what went wrong
	} else if err != nil {
		return nil, err
	}
	return m, failed
}

// SendWhisper implements model.Backend.
func (b *Backend) SendWhisper(w model.Whisper) <-chan error {
	done := make(chan error, 1)
	w.Parts = slices.Clone(w.Parts)
	var paths []*string
	for i := range w.Parts {
		if f := w.Parts[i].File; f != nil {
			cp := *f
			w.Parts[i].File = &cp
			paths = append(paths, &cp.Path)
		}
	}
	b.withFiles(paths, func(err error) {
		if err == nil {
			err = b.slowly("SendWhisper", w)
		}
		done <- err
		close(done)
	})
	return done
}

// slowly makes a call that ends once something is done there, apart from
// the queue, which it would hold up, and returns its error.
func (b *Backend) slowly(method string, args ...any) error {
	data, err := wire.Args(args...)
	if err != nil {
		return err
	}
	b.queue.settled(b.ctx)
	id := randomID()
	for {
		// Each try ends with its stream: one on a dead connection would go
		// on waiting. The same ID gets the same call's answer.
		ctx, cancel := b.living(24 * time.Hour)
		out, err := b.call(ctx, method, id, data)
		cancel()
		if passing(err) && b.ctx.Err() == nil {
			select {
			case <-time.After(retryMin):
			case <-b.ctx.Done():
			}
			continue
		}
		var failed error
		if err == nil {
			err = wire.Results(out, &failed)
		}
		if err == nil {
			err = failed
		}
		return err
	}
}

// WhenSent implements model.Backend.
func (b *Backend) WhenSent(chatID, msgID string, f func(error)) {
	b.goWork(func() {
		// A file's message isn't known there until its file is.
		if err := b.media.sentOff(chatID, msgID); err != nil {
			f(err)
			return
		}
		f(b.slowly("WhenSent", chatID, msgID))
	})
}

// late is the error of a call that has one: none yet, if it isn't done.
func (j *job) late() error {
	var failed error
	if err := j.wait(waitResult, &failed); err != nil && !errors.Is(err, errLate) {
		return err
	}
	return failed
}

// Schedule implements model.Backend.
func (b *Backend) Schedule(chatID string, d model.Draft, shown string, at time.Time) error {
	if !b.connected() {
		return errAway // its time may pass
	}
	return b.do("Schedule", chatID, d, shown, at).late()
}

// ScheduleFile implements model.Backend.
func (b *Backend) ScheduleFile(chatID string, a model.Attachment, d model.Draft, shown string, at time.Time) error {
	if _, err := os.Stat(a.Path); err != nil {
		return err
	}
	if b.post("schedule the file", "ScheduleFile", []*string{&a.Path}, func() []any { return []any{chatID, a, d, shown, at} }) == "" {
		return errors.New("The file couldn't be scheduled.")
	}
	return nil
}

func (b *Backend) Scheduled(chatID string) (out []*model.Scheduled) {
	b.ask("Scheduled", chatID, nil, []any{chatID}, &out)
	return out
}

func (b *Backend) Unschedule(chatID, id string) bool {
	if !b.connected() {
		// It would be sent by its time, whatever is asked for here.
		b.notice(errAway.Error())
		return false
	}
	var ok bool
	err := b.do("Unschedule", chatID, id).wait(waitResult, &ok)
	if errors.Is(err, errLate) {
		// It may be sent by now: "Send now" mustn't send it again.
		b.notice(b.Computer() + " hasn't answered yet. The scheduled message is deleted there if it still can be.")
	}
	return err == nil && ok
}

func (b *Backend) NewAlbum(chatID string, photos, videos int) (id string) {
	if b.connected() {
		_ = b.do("NewAlbum", chatID, photos, videos).wait(waitResult, &id)
	}
	return id
}

func (b *Backend) Forward(msgs []*model.Message, chatIDs []string) { b.do("Forward", msgs, chatIDs) }
func (b *Backend) React(m *model.Message, emoji string)            { b.do("React", m, emoji) }
func (b *Backend) ReactSticker(m, sticker *model.Message)          { b.do("ReactSticker", m, sticker) }
func (b *Backend) TakeBackSticker(m *model.Message, id string)     { b.do("TakeBackSticker", m, id) }
func (b *Backend) RequestAgain(m *model.Message)                   { b.do("RequestAgain", m) }
func (b *Backend) Star(m *model.Message, starred bool)             { b.do("Star", m, starred) }
func (b *Backend) PinMessage(m *model.Message, d time.Duration)    { b.do("PinMessage", m, d) }
func (b *Backend) SendReply(m *model.Message, text string)         { b.do("SendReply", m, text) }
func (b *Backend) DeleteReply(m *model.Message, r model.Reply)     { b.do("DeleteReply", m, r) }
func (b *Backend) KeepInChat(m *model.Message, keep bool)          { b.do("KeepInChat", m, keep) }
func (b *Backend) OpenedViewOnce(m *model.Message)                 { b.do("OpenedViewOnce", m) }
func (b *Backend) Edit(m *model.Message, d model.Draft)            { b.do("Edit", m, d) }
func (b *Backend) VotePoll(m *model.Message, options []int)        { b.do("VotePoll", m, options) }
func (b *Backend) AddPollOption(m *model.Message, option string)   { b.do("AddPollOption", m, option) }

// Delete implements model.Backend. A message whose file isn't there yet
// doesn't go.
func (b *Backend) Delete(m *model.Message, forEveryone bool) {
	if !b.takeBack(m.ChatID, m.ID) {
		b.do("Delete", m, forEveryone)
	}
}

func (b *Backend) DeleteGroupStatus(group, id string) error {
	return b.do("DeleteGroupStatus", group, id).late()
}

// about reads what a method says of a message.
func (b *Backend) about(method string, m *model.Message, out ...any) {
	b.ask(method, m.ChatID, m, []any{m}, out...)
}

func (b *Backend) Reactors(m *model.Message) (out []model.Reactor) {
	b.about("Reactors", m, &out)
	return out
}

func (b *Backend) Replies(m *model.Message) (out []model.Reply) {
	b.about("Replies", m, &out)
	return out
}

func (b *Backend) Votes(m *model.Message) (out []model.Vote) {
	b.about("Votes", m, &out)
	return out
}

func (b *Backend) Versions(m *model.Message) (out []model.Version) {
	b.about("Versions", m, &out)
	return out
}

func (b *Backend) EditText(m *model.Message) (text string, refs []model.MentionRef) {
	if b.about("EditText", m, &text, &refs); text == "" {
		text = m.Text
	}
	return text, refs
}

func (b *Backend) MessageInfo(m *model.Message) *model.MessageInfo {
	var out *model.MessageInfo
	if b.about("MessageInfo", m, &out); out == nil {
		out = &model.MessageInfo{Members: 1}
	}
	return out
}

func (b *Backend) PostServerID(chat, id string) (n int) {
	b.ask("PostServerID", chat, nil, []any{chat, id}, &n)
	return n
}

// Stickers.

func (b *Backend) Stickers(set model.StickerSet) (ms []*model.Message) {
	b.ask("Stickers", "", nil, []any{set}, &ms)
	return ms
}

func (b *Backend) StickerPacks() (ps []*model.StickerPack) {
	b.ask("StickerPacks", "", nil, nil, &ps)
	return ps
}

func (b *Backend) PackStickers(id string) (ms []*model.Message) {
	b.ask("PackStickers", "", nil, []any{id}, &ms)
	return ms
}

func (b *Backend) FavoriteSticker(m *model.Message) (fav bool) {
	b.about("FavoriteSticker", m, &fav)
	return fav
}

func (b *Backend) OpenStickerPack(m *model.Message)              { b.do("OpenStickerPack", m) }
func (b *Backend) SetStickerPackOrder(ids []string)              { b.do("SetStickerPackOrder", ids) }
func (b *Backend) AddStickerPack(id string, add bool)            { b.do("AddStickerPack", id, add) }
func (b *Backend) SetFavoriteSticker(m *model.Message, fav bool) { b.do("SetFavoriteSticker", m, fav) }

// Chats.

func (b *Backend) SetArchived(chatID string, on bool)       { b.do("SetArchived", chatID, on) }
func (b *Backend) SetLocked(chatID string, on bool)         { b.do("SetLocked", chatID, on) }
func (b *Backend) SetMuteAll(chatID string, on bool)        { b.do("SetMuteAll", chatID, on) }
func (b *Backend) SetPinned(chatID string, on bool)         { b.do("SetPinned", chatID, on) }
func (b *Backend) SetUnread(chatID string, on bool)         { b.do("SetUnread", chatID, on) }
func (b *Backend) SetFavorite(chatID string, on bool)       { b.do("SetFavorite", chatID, on) }
func (b *Backend) SetInList(chatID, listID string, in bool) { b.do("SetInList", chatID, listID, in) }
func (b *Backend) CreateList(name string, chats []string)   { b.do("CreateList", name, chats) }
func (b *Backend) DeleteChat(chatID string)                 { b.do("DeleteChat", chatID) }
func (b *Backend) SetBlocked(chatID string, on bool)        { b.do("SetBlocked", chatID, on) }
func (b *Backend) SecurityCode(chatID string)               { b.do("SecurityCode", chatID) }
func (b *Backend) Gallery(q model.GalleryQuery)             { b.do("Gallery", q) }
func (b *Backend) MediaSummary(chatID string)               { b.do("MediaSummary", chatID) }
func (b *Backend) DropSharedTheme(chatID string)            { b.do("DropSharedTheme", chatID) }

func (b *Backend) SetMuted(chatID string, muted bool, d time.Duration) {
	b.do("SetMuted", chatID, muted, d)
}

func (b *Backend) ClearChat(chatID string, keepStarred bool) {
	b.do("ClearChat", chatID, keepStarred)
}

func (b *Backend) SetDisappearing(chatID string, d time.Duration) {
	b.do("SetDisappearing", chatID, d)
}

func (b *Backend) ChatLock() (l model.ChatLock) {
	b.ask("ChatLock", "", nil, nil, &l)
	return l
}

func (b *Backend) CheckLockCode(code string) (ok bool) {
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	_ = b.now(ctx, "CheckLockCode", []any{code}, &ok)
	return ok
}

func (b *Backend) Lists() (ls []*model.ChatList) {
	b.ask("Lists", "", nil, nil, &ls)
	return ls
}

func (b *Backend) MemberChanges(chatID string) (cs []model.MemberChange) {
	b.ask("MemberChanges", chatID, nil, []any{chatID}, &cs)
	return cs
}

func (b *Backend) SharedTheme(chatID string) (t *model.SharedTheme) {
	if b.ask("SharedTheme", chatID, nil, []any{chatID}, &t); t != nil && isPath(t.Wall.Photo) {
		var here bool
		if t.Wall.Photo, here = b.media.themePhoto(chatID, t.Wall.Photo); !here {
			t.Wall.Kind = model.WallKeep // until it's here
		}
	}
	return t
}

// ShareTheme implements model.Backend.
func (b *Backend) ShareTheme(chatID string, t model.SharedTheme) {
	if !isPath(t.Wall.Photo) {
		b.do("ShareTheme", chatID, t)
		return
	}
	b.post("set the theme", "ShareTheme", []*string{&t.Wall.Photo}, func() []any { return []any{chatID, t} })
}

func (b *Backend) Info(chatID string) *model.ChatInfo {
	var info *model.ChatInfo
	b.ask("Info", chatID, nil, []any{chatID}, &info)
	if info == nil {
		info = &model.ChatInfo{ID: chatID, IsGroup: strings.HasSuffix(chatID, "@g.us")}
	}
	return info
}

// ExportChat implements model.Backend: to this computer's Downloads folder.
func (b *Backend) ExportChat(chatID string, from, to time.Time) {
	b.goWork(func() {
		x := download.Export{ChatID: chatID, Name: chatID, Me: "You", From: from, To: to}
		chats, _ := b.cachedChats()
		for _, c := range chats {
			if c.ID == chatID {
				x.Name = c.Name
			}
		}
		if a := b.Account(); a.Name != "" {
			x.Me = a.Name
		}
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		if err := b.now(ctx, "MessageAt", []any{chatID, time.Time{}}, &x.First); err != nil {
			b.notice("Couldn't export the chat: " + err.Error())
			return
		}
		if x.First == "" {
			b.notice("This chat has no messages to export.")
			return
		}
		text, _ := download.ExportChat(b.pageFrom, x)
		b.notice(text)
	})
}

// People and groups.

func (b *Backend) Contacts() (cs []*model.Contact) {
	b.ask("Contacts", "", nil, nil, &cs)
	return cs
}

func (b *Backend) ChatID(id string) (chat string) {
	b.ask("ChatID", "", nil, []any{id}, &chat)
	return chat
}

func (b *Backend) AltID(id string) (alt string) {
	b.ask("AltID", "", nil, []any{id}, &alt)
	return alt
}

func (b *Backend) LookupPhone(phone string)                     { b.do("LookupPhone", phone) }
func (b *Backend) ResolveLink(kind model.LinkKind, code string) { b.do("ResolveLink", kind, code) }
func (b *Backend) CreateGroup(g model.NewGroup)                 { b.do("CreateGroup", g) }
func (b *Backend) GroupInvite(code string)                      { b.do("GroupInvite", code) }
func (b *Backend) JoinGroup(code string)                        { b.do("JoinGroup", code) }
func (b *Backend) LeaveGroup(chatID string)                     { b.do("LeaveGroup", chatID) }
func (b *Backend) ManageGroup(r model.GroupRequest)             { b.do("ManageGroup", r) }

// Status and channels.

func (b *Backend) Statuses() (ts []*model.StatusThread) {
	b.ask("Statuses", "", nil, nil, &ts)
	return ts
}

func (b *Backend) StatusViews(statusID string) (v model.StatusViews) {
	b.ask("StatusViews", "", nil, []any{statusID}, &v)
	return v
}

func (b *Backend) StatusPrivacy() (p *model.StatusPrivacy) {
	b.ask("StatusPrivacy", "", nil, nil, &p)
	return p
}

func (b *Backend) ViewStatus(threadID, statusID string)   { b.do("ViewStatus", threadID, statusID) }
func (b *Backend) LikeStatus(statusID string, like bool)  { b.do("LikeStatus", statusID, like) }
func (b *Backend) ReshareStatus(statusID string)          { b.do("ReshareStatus", statusID) }
func (b *Backend) SetStatusPrivacy(p model.StatusPrivacy) { b.do("SetStatusPrivacy", p) }
func (b *Backend) MuteStatus(id string, muted bool)       { b.do("MuteStatus", id, muted) }

// PostStatus implements model.Backend.
func (b *Backend) PostStatus(p model.StatusPost) {
	var paths []*string
	var own []string // made for this, to delete
	if p.File != nil {
		f := *p.File
		if p.Share != nil {
			own = append(own, f.Path)
		}
		p.File = &f
		paths = append(paths, &f.Path)
	}
	if p.Share != nil {
		s := *p.Share
		p.Share = &s
		if isPath(s.Base) {
			own = append(own, s.Base)
			paths = append(paths, &p.Share.Base)
		}
	}
	b.post("post the status", "PostStatus", paths, func() []any { return []any{p} })
	for _, path := range own {
		_ = os.Remove(path)
	}
}

func (b *Backend) Channels() (cs []*model.Channel) {
	b.ask("Channels", "", nil, nil, &cs)
	return cs
}

func (b *Backend) SuggestedChannels() (cs []*model.Channel) {
	b.ask("SuggestedChannels", "", nil, nil, &cs)
	return cs
}

func (b *Backend) Communities() (cs []*model.Community) {
	b.ask("Communities", "", nil, nil, &cs)
	return cs
}

func (b *Backend) FollowChannel(id string)           { b.do("FollowChannel", id) }
func (b *Backend) UnfollowChannel(id string)         { b.do("UnfollowChannel", id) }
func (b *Backend) MuteChannel(id string, muted bool) { b.do("MuteChannel", id, muted) }
func (b *Backend) RefreshChannel(id string)          { b.do("RefreshChannel", id) }
func (b *Backend) DiscoverChannels()                 { b.do("DiscoverChannels") }
func (b *Backend) DeleteChannel(id string)           { b.do("DeleteChannel", id) }

func (b *Backend) CreateChannel(name, description string, picture []byte) {
	b.do("CreateChannel", name, description, picture)
}

// The account.

// Account implements model.Backend.
func (b *Backend) Account() *model.Account {
	var a *model.Account
	if b.ask("Account", "", nil, nil, &a); a == nil {
		a = new(model.Account)
	}
	if a.ID == "" {
		a.ID = b.config().ID // the list of accounts keeps it from here on
	}
	return a
}

func (b *Backend) SetProfileName(name string)      { b.do("SetProfileName", name) }
func (b *Backend) SetAbout(about string)           { b.do("SetAbout", about) }
func (b *Backend) SetPrivacy(key, value string)    { b.do("SetPrivacy", key, value) }
func (b *Backend) SetDefaultTimer(d time.Duration) { b.do("SetDefaultTimer", d) }

// SetProfilePhoto implements model.Backend.
func (b *Backend) SetProfilePhoto(path string) {
	if !isPath(path) {
		b.do("SetProfilePhoto", path)
		return
	}
	b.post("change the picture", "SetProfilePhoto", []*string{&path}, func() []any { return []any{path} })
}

// Snippets and scripts. Their calls come from other goroutines than the
// window's.

const waitStore = 30 * time.Second

// stored calls a method that gives an error last.
func (b *Backend) stored(method string, args []any, out ...any) error {
	ctx, cancel := context.WithTimeout(b.ctx, waitStore)
	defer cancel()
	var failed error
	if err := b.now(ctx, method, args, append(out, &failed)...); err != nil {
		return err
	}
	return failed
}

func (b *Backend) Snippets() (out []model.Snippet, err error) {
	err = b.stored("Snippets", nil, &out)
	return out, err
}

func (b *Backend) Snippet(id int64) (s model.Snippet, err error) {
	err = b.stored("Snippet", []any{id}, &s)
	return s, err
}

func (b *Backend) SaveSnippet(s model.Snippet) (out model.Snippet, err error) {
	err = b.stored("SaveSnippet", []any{s}, &out)
	return out, err
}

func (b *Backend) SaveMessageSnippet(chatID, messageID, name string) (s model.Snippet, err error) {
	err = b.stored("SaveMessageSnippet", []any{chatID, messageID, name}, &s)
	return s, err
}

func (b *Backend) DeleteSnippet(id int64) error { return b.stored("DeleteSnippet", []any{id}) }

func (b *Backend) MessagePayload(chatID, messageID string) (s string, err error) {
	err = b.stored("MessagePayload", []any{chatID, messageID}, &s)
	return s, err
}

func (b *Backend) ExportMessagePayload(chatID, messageID string) (string, error) {
	s, err := b.MessagePayload(chatID, messageID)
	if err != nil {
		return "", err
	}
	return download.Save("Message payload.json", []byte(s))
}

// listen asks again for the script events that are listened to, which the
// other computer forgot.
func (b *Backend) listen() {
	b.mu.Lock()
	ls := slices.Clone(b.listens)
	b.mu.Unlock()
	for _, l := range ls {
		ctx, cancel := b.living(callMax)
		_ = b.now(ctx, "ScriptCall", []any{"listen", l})
		cancel()
	}
}

// ScriptCall implements model.Backend.
func (b *Backend) ScriptCall(ctx context.Context, name string, args []any) (any, error) {
	if args == nil {
		args = []any{}
	}
	v, err := wire.MarshalAny(args)
	if err != nil {
		return nil, err
	}
	if name == "listen" {
		b.mu.Lock()
		if !slices.ContainsFunc(b.listens, func(l jsontext.Value) bool { return string(l) == string(v) }) {
			b.listens = append(b.listens, v)
		}
		b.mu.Unlock()
	}
	var out jsontext.Value
	var failed error
	if err := b.now(ctx, "ScriptCall", []any{name, v}, &out, &failed); err != nil {
		return nil, err
	}
	res, err := wire.UnmarshalAny(out)
	return res, errors.Join(failed, err)
}

// Calls. Their sound and pictures are of the computer the account is on, so
// none is made or answered from here: its CallEvents don't come either.

// StartCall implements model.CallBackend.
func (b *Backend) StartCall(string, bool) {
	b.notice("Calls can't be made from here with an account that's on another computer. Call from that computer, or your phone.")
}

// AnswerCall implements model.CallBackend.
func (b *Backend) AnswerCall() {}

// EndCall implements model.CallBackend.
func (b *Backend) EndCall() {}

// SetCallMuted implements model.CallBackend.
func (b *Backend) SetCallMuted(bool) {}

// SetCallCamera implements model.CallBackend.
func (b *Backend) SetCallCamera(bool) {}

// SetCallCameraSource implements model.CallBackend.
func (b *Backend) SetCallCameraSource(name string) { b.SetPref(model.PrefCamera, name) }

// CallFrame implements model.CallBackend.
func (b *Backend) CallFrame(string) (*image.RGBA, uint64) { return nil, 0 }
