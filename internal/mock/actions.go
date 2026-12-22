package mock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Message and chat actions. They change the demo data in memory only.

func (b *Backend) chat(id string) *model.Chat {
	for _, c := range b.chats {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (b *Backend) emitChat(id string) {
	if c := b.chat(id); c != nil {
		cc := *c
		b.emit(model.ChatEvent{Chat: &cc})
	}
}

// find returns the stored message behind m.
func (b *Backend) find(m *model.Message) *model.Message {
	for _, x := range b.msgs[m.ChatID] {
		if x.ID == m.ID {
			return x
		}
	}
	return nil
}

func (b *Backend) add(m *model.Message) {
	m.ID = fmt.Sprintf("%s-%d", m.ChatID, len(b.msgs[m.ChatID]))
	b.msgs[m.ChatID] = append(b.msgs[m.ChatID], m)
	if c := b.chat(m.ChatID); c != nil {
		c.Last, c.Time = m, m.Time
		b.emitChat(c.ID)
	}
}

func (b *Backend) Send(chatID string, d model.Draft) *model.Message {
	m := &model.Message{ChatID: chatID, FromMe: true, Text: b.showMentions(chatID, d), Time: b.now(), Receipt: model.Sent}
	m.Quote = quoteOf(d.Reply)
	if d.Link.Shown(d.Text) {
		m.Link, m.Thumb = d.Link, d.LinkThumb
	}
	if d.ViewOnce {
		m.Kind = model.KindViewOnce
	}
	b.add(m)
	b.keepGroupPeople(m, d)
	cp := *m
	return &cp
}

// keepGroupPeople keeps whom the group mentions of d, sent as m, notify,
// for EditText.
func (b *Backend) keepGroupPeople(m *model.Message, d model.Draft) {
	var names []string
	switch {
	case d.MentionAdmins:
		names = append(names, "admin")
	case d.MentionChat != "":
		names = append(names, d.MentionChat)
	}
	names = append(names, d.GroupNames...)
	if len(names) != len(d.GroupPeople) {
		return
	}
	if b.groupPeople == nil {
		b.groupPeople = map[string]map[string][]string{}
	}
	byName := map[string][]string{}
	for i, name := range names {
		byName[name] = d.GroupPeople[i]
	}
	b.groupPeople[m.ChatID+"/"+m.ID] = byName
}

// Receive delivers a message from who in chat, as if it just arrived.
func (b *Backend) Receive(chatID, who, text string) {
	m := &model.Message{ChatID: chatID, Sender: who, SenderID: who, Text: text, Time: b.now()}
	b.add(m)
	cp := *m
	b.emit(model.MessageEvent{Msg: &cp, New: true})
}

// quoteOf returns the quote of a reply to r, or nil.
func quoteOf(r *model.Message) *model.Quote {
	if r == nil {
		return nil
	}
	name := r.Sender
	if r.FromMe {
		name = ""
	}
	if r.Whole != nil {
		q := &model.Quote{ID: r.Album, Sender: name, SenderID: r.SenderID, Album: true}
		q.Text, q.Media = r.Whole.Text()
		return q
	}
	return &model.Quote{ID: r.ID, Sender: name, SenderID: r.SenderID, Text: r.Text, Media: r.Media, Round: r.Round,
		Status: r.ChatID == "status@broadcast"}
}

func (b *Backend) copyTo(src *model.Message, chatID string, forwarded bool, quote *model.Quote) {
	m := *src
	m.ChatID, m.FromMe, m.Time, m.Receipt = chatID, true, b.now(), model.Sent
	m.Sender, m.SenderID, m.Quote, m.Reactions, m.MyReaction, m.Starred, m.Pinned = "", "", quote, nil, "", false, false
	m.Forwarded = forwarded
	m.ForwardedMany = forwarded && src.ForwardedMany
	if !forwarded || strings.HasSuffix(chatID, "@newsletter") {
		m.FromChannel = nil
	} else if strings.HasSuffix(src.ChatID, "@newsletter") {
		// As phones send it: the post's channel, by the name it has.
		m.FromChannel = &model.ChannelOrigin{ID: src.ChatID}
		for _, list := range [][]*model.Channel{b.channels, b.suggested} {
			for _, ch := range list {
				if ch.ID == src.ChatID {
					m.FromChannel.Name = ch.Name
				}
			}
		}
	}
	b.add(&m)
	m.Cards = nil
	for i, c := range src.Cards {
		// A carousel's cards go by their message.
		card := *c
		card.ID, card.ChatID, card.FromMe, card.Time = model.CardID(m.ID, i), m.ChatID, true, m.Time
		if data := b.media[c.ChatID+"/"+c.ID]; data != nil {
			b.media[card.ChatID+"/"+card.ID] = data
		}
		m.Cards = append(m.Cards, &card)
	}
	cp := m
	b.emit(model.MessageEvent{Msg: &cp})
}

func (b *Backend) PressButton(m *model.Message, i int, row string) *model.Message {
	if i < 0 || i >= len(m.Buttons) {
		return nil
	}
	switch bt := m.Buttons[i]; bt.Kind {
	case model.ButtonReply:
		return b.Send(m.ChatID, model.Draft{Text: bt.Label, Reply: m})
	case model.ButtonList:
		for _, s := range bt.Sections {
			for _, r := range s.Rows {
				if r.ID == row {
					return b.Send(m.ChatID, model.Draft{Text: r.Title, Reply: m})
				}
			}
		}
	}
	return nil
}

func (b *Backend) SendSticker(chatID string, s, reply *model.Message) {
	b.copyTo(s, chatID, false, quoteOf(reply))
}

func (b *Backend) Stickers(model.StickerSet) []*model.Message { return nil }

func (b *Backend) FavoriteSticker(m *model.Message) bool { return b.favs[m.ChatID+"/"+m.ID] }

func (b *Backend) SetFavoriteSticker(m *model.Message, fav bool) {
	if b.favs == nil {
		b.favs = map[string]bool{}
	}
	b.favs[m.ChatID+"/"+m.ID] = fav
	b.emit(model.StickersEvent{})
}

func (b *Backend) Forward(msgs []*model.Message, chatIDs []string) {
	for _, c := range chatIDs {
		for _, m := range msgs {
			b.copyTo(m, c, true, nil)
		}
	}
}

// update changes a stored message and reports it.
func (b *Backend) update(m *model.Message, f func(*model.Message)) {
	if x := b.find(m); x != nil {
		f(x)
		b.emit(model.MessageEvent{Msg: deepCopy(x)})
	}
}

func (b *Backend) Delete(m *model.Message, forEveryone bool) {
	if forEveryone {
		b.update(m, func(x *model.Message) {
			x.DeletedByMe = !x.FromMe
			if b.Pref(model.PrefKeepDeleted) == "on" {
				x.Revoked, x.Pinned = b.now(), false
				return
			}
			x.Kind, x.Media, x.Text, x.Quote, x.Thumb, x.ImageA, x.ImageB = model.KindDeleted, model.MediaNone, "", nil, nil, 0, 0
		})
		return
	}
	msgs := b.msgs[m.ChatID]
	for i, x := range msgs {
		if x.ID == m.ID {
			b.msgs[m.ChatID] = append(msgs[:i:i], msgs[i+1:]...)
		}
	}
	b.emit(model.DeletedEvent{ChatID: m.ChatID, IDs: []string{m.ID}})
}

// RequestAgain has the phone send a waiting message at once.
func (b *Backend) RequestAgain(m *model.Message) {
	if m == nil || m.Kind != model.KindWaiting {
		return
	}
	b.update(m, func(x *model.Message) {
		x.Kind, x.Text = model.KindText, "Sorry, sent that while the chat was restricted"
	})
}

func (b *Backend) DeleteGroupStatus(group, id string) error {
	for _, t := range b.statuses {
		if group == "" && t.Mine || t.Group && t.ID == group {
			t.Updates = slices.DeleteFunc(t.Updates, func(u *model.StatusUpdate) bool { return u.ID == id })
			b.emit(model.StatusEvent{})
			return nil
		}
	}
	return errors.New("No such group status here.")
}

func (b *Backend) Star(m *model.Message, starred bool) {
	b.update(m, func(x *model.Message) { x.Starred = starred })
}

func (b *Backend) OpenedViewOnce(m *model.Message) {
	b.update(m, func(x *model.Message) { x.Opened = true })
}

func (b *Backend) PinMessage(m *model.Message, d time.Duration) {
	pinned := d != 0
	keep := b.pins[m.ChatID][:0:0]
	if pinned {
		keep = append(keep, m.ID)
	}
	for _, x := range b.PinnedMessages(m.ChatID) {
		if x.ID != m.ID {
			keep = append(keep, x.ID)
		}
	}
	keep = keep[:min(len(keep), model.PinsMax)]
	if b.pins == nil {
		b.pins = map[string][]string{}
	}
	b.pins[m.ChatID] = keep
	for _, x := range b.msgs[m.ChatID] {
		x.Pinned = slices.Contains(keep, x.ID)
	}
	b.emit(model.DeletedEvent{ChatID: m.ChatID})
}

func (b *Backend) KeepInChat(m *model.Message, keep bool) {
	b.update(m, func(x *model.Message) { x.Kept = keep })
}

func (b *Backend) SaveMedia(...*model.Message) {
	b.emit(model.NoticeEvent{Text: "Demo mode doesn't save files."})
}

// copyOf returns a copy of the stored message behind m.
func (b *Backend) copyOf(m *model.Message) *model.Message {
	return deepCopy(b.find(m))
}

func (b *Backend) OpenMedia(*model.Message) {
	b.emit(model.NoticeEvent{Text: "Demo mode doesn't open files."})
}

// StickerSound plays the file named by $WAZZAP_DEMO_AUDIO.
func (b *Backend) StickerSound(m *model.Message) string {
	if p := os.Getenv("WAZZAP_DEMO_AUDIO"); p != "" {
		return p
	}
	b.emit(model.NoticeEvent{Text: "Demo mode doesn't download files."})
	b.emit(model.MediaEvent{ChatID: m.ChatID, MsgID: m.ID, Failed: true})
	return ""
}

// MediaFile plays the file named by $WAZZAP_DEMO_VIDEO (videos) or
// $WAZZAP_DEMO_AUDIO (voice and audio messages), to try the players.
func (b *Backend) MediaFile(m *model.Message) string {
	if p := b.demoFile(m); p != "" {
		return p
	}
	b.emit(model.NoticeEvent{Text: "Demo mode doesn't download files."})
	b.emit(model.MediaEvent{ChatID: m.ChatID, MsgID: m.ID, Failed: true})
	return ""
}

func (b *Backend) HasMediaFile(m *model.Message) bool {
	if m.Media == model.MediaImage || m.Media == model.MediaSticker {
		return b.MediaData(m.ChatID, m.ID) != nil
	}
	return b.files[m.ChatID+"/"+m.ID] || b.demoFile(m) != ""
}

func (b *Backend) demoFile(m *model.Message) string {
	switch m.Media {
	case model.MediaVideo, model.MediaGIF:
		return os.Getenv("WAZZAP_DEMO_VIDEO")
	case model.MediaVoice, model.MediaAudio:
		return os.Getenv("WAZZAP_DEMO_AUDIO")
	}
	return ""
}

// SendFile sends a file in name only: its content isn't read.
func (b *Backend) SendFile(chatID string, a model.Attachment, d model.Draft) *model.Message {
	m := b.Send(chatID, d)
	b.update(m, func(x *model.Message) {
		x.Media, x.FileName = a.Media, filepath.Base(a.Path)
		if st, err := os.Stat(a.Path); err == nil {
			x.FileSize = st.Size()
		}
		switch a.Media {
		case model.MediaImage, model.MediaVideo:
			x.Kind, x.ImageA, x.ImageB, x.Album = model.KindImage, 0x5f6f7f, 0x9fafbf, a.Album
			if a.ViewOnce || a.Zap {
				x.Kind, x.Album, x.Zap = model.KindViewOnce, "", a.Zap
			}
		case model.MediaGIF:
			x.Kind, x.Thumb = model.KindImage, a.Thumb
		case model.MediaDocument:
			if x.Text == "" {
				x.Text = x.FileName
			}
		case model.MediaVoice:
			x.Duration, x.Waveform = a.Seconds, a.Waveform
		}
	})
	return b.copyOf(m)
}

// NewAlbum names an album after the chat's next message.
func (b *Backend) NewAlbum(chatID string, photos, videos int) string {
	if photos+videos < 2 {
		return ""
	}
	return fmt.Sprintf("%s-album-%d", chatID, len(b.msgs[chatID]))
}

func (b *Backend) SendContacts(chatID string, ids []string) *model.Message {
	var names []string
	for _, id := range ids {
		if c := b.chat(id); c != nil {
			names = append(names, c.Name)
		}
	}
	m := b.Send(chatID, model.Draft{Text: strings.Join(names, ", ")})
	b.update(m, func(x *model.Message) {
		x.Media = model.MediaContact
		for _, n := range names {
			x.Contacts = append(x.Contacts, model.ContactCard{Name: n,
				Phones: []model.ContactPhone{{Number: "+62 812-5550-1234", WAID: "6281255501234"}}})
		}
	})
	return b.copyOf(m)
}

// SendInteractive implements model.Backend.
func (b *Backend) SendInteractive(chatID string, d model.InteractiveDraft) *model.Message {
	m := b.Send(chatID, model.Draft{Text: d.Body})
	b.update(m, func(x *model.Message) {
		var p *model.Message
		if d.Type == model.IxTypeCarousel {
			p, x.Cards = d.CarouselPreview(x.ID)
			for _, c := range x.Cards {
				c.ChatID, c.FromMe, c.Time = x.ChatID, true, x.Time
			}
		} else {
			p = d.Preview(x.ID, x.Time)
		}
		x.Kind, x.Media, x.Thumb, x.Text, x.Footer, x.Buttons = p.Kind, p.Media, p.Thumb, p.Text, p.Footer, p.Buttons
		x.FileName, x.LocationRequest, x.Offer = p.FileName, p.LocationRequest, p.Offer
		if p.Media == model.MediaDocument {
			x.FileType = "application/octet-stream"
		}
	})
	return b.copyOf(m)
}

func (b *Backend) SendPoll(chatID string, p model.Poll) *model.Message {
	m := b.Send(chatID, model.Draft{Text: p.Question})
	b.update(m, func(x *model.Message) {
		x.Media, x.Poll = model.MediaPoll, &model.PollState{Max: 1}
		if p.Multiple {
			x.Poll.Max = 0
		}
		for _, o := range p.Options {
			x.Poll.Options = append(x.Poll.Options, model.PollOption{Name: o})
		}
	})
	return b.copyOf(m)
}

func (b *Backend) SendEvent(chatID string, e model.NewEvent) *model.Message {
	m := b.Send(chatID, model.Draft{Text: e.Name})
	b.update(m, func(x *model.Message) {
		x.Media = model.MediaEventInvite
		x.Event = &model.EventInfo{Name: e.Name, Description: e.Description, Start: e.Start, End: e.End}
		if e.Place != "" {
			x.Event.Place = &model.Location{Name: e.Place}
		}
	})
	return b.copyOf(m)
}

func (b *Backend) setChat(id string, f func(*model.Chat)) {
	if c := b.chat(id); c != nil {
		f(c)
		b.emitChat(id)
	}
}

func (b *Backend) SetArchived(id string, v bool) {
	b.setChat(id, func(c *model.Chat) { c.Archived = v; c.Pinned = c.Pinned && !v })
}
func (b *Backend) SetLocked(id string, v bool) {
	b.setChat(id, func(c *model.Chat) { c.Locked = v; c.Archived = c.Archived && !v })
}

// DemoLockCode is the demo's Chat lock secret code.
const DemoLockCode = "1234"

func (b *Backend) ChatLock() model.ChatLock { return model.ChatLock{Code: true, Hide: b.HideLocked} }

func (b *Backend) CheckLockCode(code string) bool { return code == DemoLockCode }

func (b *Backend) SetMuteAll(id string, on bool) {
	b.setChat(id, func(c *model.Chat) { c.MuteAll = on })
}

func (b *Backend) SetMuted(id string, v bool, d time.Duration) {
	b.setChat(id, func(c *model.Chat) {
		c.Muted, c.MuteUntil = v, time.Time{}
		if v && d > 0 {
			c.MuteUntil = b.now().Add(d)
		}
	})
}
func (b *Backend) SetPinned(id string, v bool) {
	b.setChat(id, func(c *model.Chat) {
		c.Pinned, c.PinnedAt = v, time.Time{}
		if v {
			c.PinnedAt = b.now()
		}
	})
}
func (b *Backend) SetFavorite(id string, v bool) {
	b.setChat(id, func(c *model.Chat) { c.Favorite = v })
}

func (b *Backend) SetUnread(id string, v bool) {
	b.setChat(id, func(c *model.Chat) {
		c.Unread = 0
		if v {
			c.Unread = -1
		}
	})
}

func (b *Backend) Lists() []*model.ChatList { return b.lists }

func (b *Backend) SetInList(chatID, listID string, in bool) {
	for _, l := range b.lists {
		if l.ID != listID {
			continue
		}
		var chats []string
		for _, c := range l.Chats {
			if c != chatID {
				chats = append(chats, c)
			}
		}
		if in {
			chats = append(chats, chatID)
		}
		l.Chats = chats
	}
	b.emit(model.ListsEvent{})
}

func (b *Backend) CreateList(name string, chats []string) {
	b.lists = append(b.lists, &model.ChatList{ID: "l" + strconv.Itoa(len(b.lists)+1), Name: name, Chats: chats})
	b.emit(model.ListsEvent{})
}

func (b *Backend) ClearChat(id string, keepStarred bool) {
	var kept []*model.Message
	if keepStarred {
		for _, m := range b.msgs[id] {
			if m.Starred {
				kept = append(kept, m)
			}
		}
	}
	b.msgs[id] = kept
	b.setChat(id, func(c *model.Chat) {
		c.Last = nil
		if len(kept) > 0 {
			c.Last = kept[len(kept)-1]
		}
	})
	b.emit(model.DeletedEvent{ChatID: id})
}

func (b *Backend) DeleteChat(id string) {
	for i, c := range b.chats {
		if c.ID == id {
			b.chats = append(b.chats[:i:i], b.chats[i+1:]...)
			break
		}
	}
	delete(b.msgs, id)
	b.emit(model.ChatsEvent{Chats: b.Chats()})
}

func (b *Backend) LeaveGroup(id string) {
	b.setChat(id, func(c *model.Chat) { c.Left = true })
	b.emit(model.NoticeEvent{Text: "You exited the group."})
}

func (b *Backend) Pref(key string) string { return b.prefs[key] }

func (b *Backend) SetPref(key, value string) {
	if b.prefs == nil {
		b.prefs = map[string]string{}
	}
	b.prefs[key] = value
}

// showMentions turns a draft's "@<user>" mentions into highlighted names,
// like the real backend does when it loads a message.
func (b *Backend) showMentions(chatID string, d model.Draft) string {
	mark := func(name string) string { return "⁨@" + name + "⁩" }
	txt := d.Text
	if d.MentionAll {
		txt = strings.ReplaceAll(txt, "@all", "⁨"+string(model.MentionNotifies)+"@all⁩")
	}
	// Before the chat's own: demo IDs have no server, so "@work" starts "@work-1@".
	for i, name := range d.GroupNames {
		mark := model.MentionGroup
		if name == "admin" {
			mark = model.MentionAdmins
		}
		txt = strings.ReplaceAll(txt, "@"+model.GroupNameJID(chatID, i+1), "⁨"+string(mark)+"@"+name+"⁩")
	}
	if d.MentionAdmins {
		txt = strings.ReplaceAll(txt, "@"+chatID, "⁨"+string(model.MentionAdmins)+"@admin⁩")
	}
	if d.MentionChat != "" {
		txt = strings.ReplaceAll(txt, "@"+chatID, "⁨"+string(model.MentionGroup)+"@"+d.MentionChat+"⁩")
	}
	if info := b.Info(chatID); info != nil {
		for _, m := range info.Members {
			user, _, _ := strings.Cut(m.ID, "@")
			for _, id := range d.Mentions {
				if id == m.ID {
					txt = strings.ReplaceAll(txt, "@"+user, mark(m.Name))
				}
			}
		}
	}
	return txt
}

func (b *Backend) SetBlocked(id string, blocked bool) {
	if info := b.Info(id); info != nil {
		info.Blocked = blocked
		if b.infos == nil {
			b.infos = map[string]*model.ChatInfo{}
		}
		b.infos[id] = info
	}
	b.setBlockedContact(id, blocked)
	b.emit(model.InfoEvent{ChatID: id})
}

func (b *Backend) ExportChat(string, time.Time, time.Time) {
	b.emit(model.NoticeEvent{Text: "Demo mode doesn't export chats."})
}

// EditText returns m's text with its mentions as "@Name".
func (b *Backend) EditText(m *model.Message) (string, []model.MentionRef) {
	x := b.find(m)
	if x == nil {
		return "", nil
	}
	var refs []model.MentionRef
	var sb strings.Builder
	for rest := x.Text; ; {
		i := strings.IndexRune(rest, '⁨')
		j := strings.IndexRune(rest, '⁩')
		if i < 0 || j < i {
			sb.WriteString(rest)
			break
		}
		sb.WriteString(rest[:i])
		raw := rest[i+len("⁨") : j]
		name := strings.TrimLeft(raw, string([]rune{model.MentionNotifies, model.MentionAdmins, model.MentionGroup}))
		sb.WriteString(name)
		name = strings.TrimPrefix(name, "@")
		id := "@" + name
		var people []string
		if strings.ContainsRune(raw, model.MentionGroup) {
			id = "@custom"
		} else if info := b.Info(m.ChatID); info != nil && name != "all" && name != "admin" {
			for _, mb := range info.Members {
				if mb.Name == name {
					id = mb.ID
				}
			}
		}
		if id == "@custom" || id == "@admin" {
			people = b.groupPeople[m.ChatID+"/"+m.ID][name]
		}
		refs = append(refs, model.MentionRef{Name: name, ID: id, People: people})
		rest = rest[j+len("⁩"):]
	}
	return sb.String(), refs
}

func (b *Backend) Edit(m *model.Message, d model.Draft) {
	b.update(m, func(x *model.Message) {
		if b.versions == nil {
			b.versions = map[string][]model.Version{}
		}
		since := x.Edited
		if since.IsZero() {
			since = x.Time
		}
		k := x.ChatID + "/" + x.ID
		b.versions[k] = append(b.versions[k], model.Version{Text: x.Text, Time: since})
		x.Text, x.Edited = b.showMentions(m.ChatID, d), b.now()
		b.keepGroupPeople(x, d)
	})
	if c := b.chat(m.ChatID); c != nil && c.Last != nil && c.Last.ID == m.ID {
		b.emitChat(c.ID)
	}
}

func (b *Backend) Versions(m *model.Message) []model.Version {
	return b.versions[m.ChatID+"/"+m.ID]
}

// Transcript implements model.Backend.
func (b *Backend) Transcript(chatID, id string) *model.Transcript {
	b.transcriptMu.Lock()
	defer b.transcriptMu.Unlock()
	if t, ok := b.transcripts[chatID+"/"+id]; ok {
		return &t
	}
	return nil
}

// SetTranscript implements model.Backend.
func (b *Backend) SetTranscript(chatID, id string, t model.Transcript) {
	b.transcriptMu.Lock()
	defer b.transcriptMu.Unlock()
	if b.transcripts == nil {
		b.transcripts = map[string]model.Transcript{}
	}
	b.transcripts[chatID+"/"+id] = t
}

// Translation implements model.Backend.
func (b *Backend) Translation(chatID, id string) *model.Translation {
	b.transcriptMu.Lock()
	defer b.transcriptMu.Unlock()
	if t, ok := b.translations[chatID+"/"+id]; ok {
		return &t
	}
	return nil
}

// SetTranslation implements model.Backend.
func (b *Backend) SetTranslation(chatID, id string, t model.Translation) {
	b.transcriptMu.Lock()
	defer b.transcriptMu.Unlock()
	if b.translations == nil {
		b.translations = map[string]model.Translation{}
	}
	b.translations[chatID+"/"+id] = t
}

// MessageInfo makes up when the people a message went to got and read it,
// in step with its ticks: a minute or two apart, after it was sent.
func (b *Backend) MessageInfo(m *model.Message) *model.MessageInfo {
	info := &model.MessageInfo{Members: 1}
	var people []model.Member
	if c := b.chat(m.ChatID); c != nil && c.IsGroup {
		if ci := b.Info(m.ChatID); ci != nil {
			for _, p := range ci.Members {
				if !p.Me {
					people = append(people, p)
				}
			}
		}
		info.Members = max(len(people), 1)
	} else if c != nil {
		people = []model.Member{{ID: c.ID, Name: c.Name}}
	}
	for i, p := range people {
		r := model.PersonReceipt{ID: p.ID, Name: p.Name}
		got := m.Receipt >= model.Delivered || m.Receipt == model.Sent && i < len(people)/2
		read := m.Receipt == model.Read || m.Receipt == model.Delivered && i < len(people)/2
		if got {
			r.Delivered = m.Time.Add(time.Duration(i+1) * 20 * time.Second)
		}
		if read {
			r.Read = r.Delivered.Add(time.Duration(i+2) * time.Minute)
			if m.Media == model.MediaVoice {
				r.Played = r.Read.Add(30 * time.Second)
			}
		}
		if got {
			info.Receipts = append(info.Receipts, r)
		}
	}
	return info
}
