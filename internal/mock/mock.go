// Package mock is a Backend with fake chats, for the demo mode and screenshots.
package mock

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Backend serves demo data. It never touches the network.
type Backend struct {
	// HideLocked is the Chat lock setting that hides the Locked chats row.
	HideLocked bool
	snippets   map[int64]model.Snippet
	snippetSeq int64
	snippetSrc map[int64]*model.Message // see snippets.go
	mu         sync.Mutex
	chats      []*model.Chat
	msgs       map[string][]*model.Message
	replies    map[string][]model.Reply // of announcements, by message
	replySeq   int
	pins       map[string][]string // pinned messages' IDs by chat, the latest first
	events     []model.Event
	notify     func()
	now        func() time.Time
	meName     string
	prefs      map[string]string
	// transfers are what moves, and files the messages whose file is here,
	// by chat and ID (transfer.go).
	transfers []model.Transfer
	files     map[string]bool
	// sharedThemes are chats' themes set for everyone, and SharedThemesSent
	// those ShareTheme set (chattheme.go).
	sharedThemes     map[string]*model.SharedTheme
	SharedThemesSent []model.SharedTheme
	lists            []*model.ChatList
	favs             map[string]bool // favourite stickers, by message
	acc              *model.Account  // see demoAccount
	// media holds the pictures of stickers sent with SendNewSticker, by
	// chat and message ID.
	media      map[string][]byte
	linkResets int // invite links reset, to make a new one
	// scheduled are the messages scheduled (schedule.go), soonest first.
	scheduled  []*model.Scheduled
	schedSeq   int
	schedFiles map[string]model.Attachment // the files of scheduled messages, by ID
	// versions are the earlier texts of edited messages, by chat and ID.
	versions map[string][]model.Version
	// groupPeople are whom the group mentions of sent messages notify, by
	// chat and ID, then by the mention's name (model.Draft.GroupPeople).
	groupPeople map[string]map[string][]string
	// pics makes Avatar draw profile pictures (the demo has them, the
	// reference data doesn't); avatars caches them by ID.
	pics    bool
	avatars map[string][]byte
	// votes are the votes in polls and answers to events, by chat and
	// message ID, newest first.
	votes map[string][]model.Vote
	// reactors are who reacted to messages, by chat and message ID.
	reactors map[string][]model.Reactor
	// stickerReacts counts the sticker reactions given, for their IDs.
	stickerReacts int
	calls         callState // see calls.go
	extras
	// transcripts are voice messages' transcripts, by chat and message ID;
	// transcriptMu guards them.
	transcripts  map[string]model.Transcript
	transcriptMu sync.Mutex
	// translations are messages' translations, by chat and message ID;
	// transcriptMu guards them too.
	translations map[string]model.Translation
	packs        packs // sticker packs opened and added (packs.go)

	// Running as a background account (see background.go).
	bg bgState
}

// Clock is the time new demo backends read. They date their chats by it
// ("today at 09:02"), so tests pin it to a fixed day.
var Clock = time.Now

// New returns a demo backend with timestamps relative to the current time.
func New() *Backend {
	b := &Backend{msgs: make(map[string][]*model.Message), now: Clock, pics: true}
	for _, d := range demo(b.now()) {
		for i, m := range d.Messages {
			m.ID = fmt.Sprintf("%s-%d", d.ID, i)
			m.ChatID = d.ID
			if m.Sender != "" && m.SenderID == "" {
				m.SenderID = strings.ToLower(m.Sender) // so their picture and info match
			}
			if m.FromMe && m.Receipt == model.Pending {
				m.Receipt = model.Read
			}
		}
		c := model.Chat{
			ID: d.ID, Name: d.Name, IsGroup: d.IsGroup, Pinned: d.Pinned, Favorite: d.Favorite,
			Muted: d.Muted, Archived: d.Archived, Self: d.Self, Unread: d.Unread, Mentioned: d.Mentioned, Disappearing: d.Disappearing, Presence: d.Presence, Typing: demoTypists(d.Typing), Bot: d.Bot,
		}
		if n := len(d.Messages); n > 0 {
			c.Last = d.Messages[n-1]
			c.Time = c.Last.Time
		}
		b.chats = append(b.chats, &c)
		b.msgs[d.ID] = d.Messages
	}
	now := b.now()
	b.extras = demoExtras(func(d, h, m int) time.Time {
		y, mo, dd := now.AddDate(0, 0, -d).Date()
		return time.Date(y, mo, dd, h, m, 0, 0, now.Location())
	})
	b.addChannelPosts()
	b.seedReplies()
	b.demoStatusMentions()
	b.demoVotes()
	b.demoReactions()
	b.seedReactors()
	// Rina's edited message says what it said before each edit.
	for _, m := range b.msgs["rina"] {
		if !m.Edited.IsZero() {
			b.versions = map[string][]model.Version{m.ChatID + "/" + m.ID: {
				{Text: "Let's go there on Saturday", Time: m.Time},
				{Text: "Let's go there on Saturday morning", Time: m.Time.Add(time.Minute)},
			}}
			break
		}
	}
	b.lists = []*model.ChatList{{ID: "l1", Name: "Family", Chats: []string{"family", "mom"}}, {ID: "l2", Name: "Work"}}
	return b
}

// demoStatusMentions gives the demo's status mentions their statuses, and
// the statuses the messages that say they mentioned someone.
func (b *Backend) demoStatusMentions() {
	for chat, msgs := range b.msgs {
		for _, m := range msgs {
			sm := m.StatusMention
			if sm == nil {
				continue
			}
			for _, t := range b.statuses {
				for _, up := range t.Updates {
					if up.ID == sm.StatusID {
						sm.Found, sm.Media, sm.Text, sm.Thumb, sm.Background = true, up.Media, up.Text, up.Thumb, up.Background
						up.MentionChat, up.MentionMsg = chat, m.ID
					}
				}
			}
		}
	}
}

// addChannelPosts makes each channel's last post openable.
func (b *Backend) addChannelPosts() {
	for _, ch := range b.channels {
		if ch.Last == nil {
			continue
		}
		ch.Last.ID = ch.ID + "-0"
		ch.Last.ChatID = ch.ID
		if ch.Last.Receipt == model.Pending {
			ch.Last.Receipt = model.Read
		}
		b.msgs[ch.ID] = append(demoPosts(ch.ID, ch.Last.Time), ch.Last)
	}
	for _, ch := range b.suggested {
		// A suggestion opens to show what it posts before you follow it.
		if posts := demoPosts(ch.ID, b.now().Add(-3*time.Hour)); len(posts) > 0 {
			b.msgs[ch.ID] = posts
		}
	}
}

// demoPosts are a demo channel's posts before its last one, at.
func demoPosts(id string, at time.Time) []*model.Message {
	var texts []string
	var reacts [][]model.ReactionCount
	var views, forwards []int
	mine := false
	switch id {
	case "techdaily@newsletter":
		texts = []string{"Good morning! Here's what we're following today ☕",
			"A new open-source text editor hit 10k stars in a week. We tried it.",
			"Poll results: 62% of you still keep a notebook next to the keyboard 📓"}
		reacts = [][]model.ReactionCount{{{Emoji: "👍", Count: 410}}, {{Emoji: "🔥", Count: 1200}, {Emoji: "😮", Count: 88}}, nil}
	case "bola@newsletter":
		texts = []string{"FULL TIME: 2-1! What a comeback in the second half ⚽",
			"Transfer window: three signings confirmed so far. Thread below 👇"}
		reacts = [][]model.ReactionCount{{{Emoji: "⚽", Count: 5200}, {Emoji: "❤️", Count: 1300}}, nil}
		forwards = []int{1300, 0}
	case "wazzapnews@newsletter":
		texts = []string{"Status replies now show who saw your update", "Scheduled messages are WhatsApp's own now"}
		reacts = [][]model.ReactionCount{nil, {{Emoji: "👍", Count: 3}}}
		views, forwards, mine = []int{28, 22}, []int{0, 2}, true
	}
	out := make([]*model.Message, len(texts))
	for i, t := range texts {
		out[i] = &model.Message{ID: fmt.Sprintf("%s-p%d", id, i), ChatID: id, Kind: model.KindText, Text: t,
			Time: at.Add(-time.Duration(len(texts)-i) * 2 * time.Hour), Receipt: model.Read, Reactions: reacts[i], FromMe: mine}
		if i < len(views) {
			out[i].Views = views[i]
		}
		if i < len(forwards) {
			out[i].Forwards = forwards[i]
		}
	}
	return out
}

func (b *Backend) Start(notify func()) {
	b.notify = notify
	b.bg.starts++
	b.bg.closed.Store(false)
	me := b.meName
	if me == "" {
		me = "Me Myself"
	}
	b.emit(model.ConnEvent{State: model.StateOnline, Me: me, MeID: "me@lid"})
	b.deliverOffline()
}

func (b *Backend) ReportTyping(chatID string) {}

// SetTyping shows who as typing in chat, or stops it (for filming the
// typing bubble). An empty who stops everyone.
func (b *Backend) SetTyping(chat, who string, on bool) {
	b.emit(model.TypingEvent{ChatID: chat, Who: who, WhoID: strings.ToLower(who), Typing: on})
}

// demoTypists is who a demo chat shows typing: names separated by ", ",
// each with the ID its messages use (the name in lower case).
func demoTypists(names string) []model.Typist {
	var ts []model.Typist
	for n := range strings.SplitSeq(names, ", ") {
		if n != "" {
			ts = append(ts, model.Typist{Name: n, ID: strings.ToLower(n)})
		}
	}
	return ts
}

func (b *Backend) emit(e model.Event) {
	b.mu.Lock()
	b.events = append(b.events, e)
	b.mu.Unlock()
	if b.notify != nil {
		b.notify()
	}
}

func (b *Backend) Poll() []model.Event {
	b.revealDue()
	b.mu.Lock()
	defer b.mu.Unlock()
	ev := b.events
	b.events = nil
	return ev
}

func (b *Backend) Chats() []*model.Chat {
	out := make([]*model.Chat, len(b.chats))
	for i, c := range b.chats {
		cc := *c
		out[i] = &cc
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		if out[i].Pinned && !out[i].PinnedAt.Equal(out[j].PinnedAt) {
			return out[i].PinnedAt.After(out[j].PinnedAt)
		}
		return out[i].Time.After(out[j].Time)
	})
	return out
}

func (b *Backend) Messages(chatID string, limit int) []*model.Message {
	m := b.msgs[chatID]
	if len(m) > limit {
		m = m[len(m)-limit:]
	}
	return append([]*model.Message(nil), m...)
}

func (b *Backend) MessagesBefore(chatID, id string, limit int) []*model.Message {
	m := b.msgs[chatID]
	i := slices.IndexFunc(m, func(m *model.Message) bool { return m.ID == id })
	if i < 0 {
		return nil
	}
	return append([]*model.Message(nil), m[max(0, i-limit):i]...)
}

func (b *Backend) FirstUnread(chatID string, n int) string {
	id, _, _ := model.Unread(b.msgs[chatID], "", n)
	return id
}

func (b *Backend) UnreadMentions(chatID, meID string, n int) []string {
	_, ids, _ := model.Unread(b.msgs[chatID], meID, n)
	return ids
}

// PagesAsync implements model.Backend: the demo's messages are plain maps
// the UI goroutine changes.
func (b *Backend) PagesAsync() bool { return false }

func (b *Backend) MessagesFrom(chatID, id string, limit int) []*model.Message {
	m := b.msgs[chatID]
	i := slices.IndexFunc(m, func(m *model.Message) bool { return m.ID == id })
	if i < 0 {
		return nil
	}
	return append([]*model.Message(nil), m[i:min(len(m), i+limit)]...)
}

// MessageAt returns the first message at or after at, or the newest.
func (b *Backend) MessageAt(chatID string, at time.Time) (string, time.Time) {
	m := b.msgs[chatID]
	if len(m) == 0 {
		return "", time.Time{}
	}
	for _, x := range m {
		if !x.Time.Before(at) {
			return x.ID, m[0].Time
		}
	}
	return m[len(m)-1].ID, m[0].Time
}

func (b *Backend) SearchMessages(chatID, query string, limit int) {
	key := model.SearchKey(query)
	var out []*model.Message
	var m []*model.Message
	if chatID == "" {
		for _, c := range b.chats {
			m = append(m, b.msgs[c.ID]...)
		}
		slices.SortStableFunc(m, func(a, b *model.Message) int { return a.Time.Compare(b.Time) })
	} else {
		m = b.msgs[chatID]
	}
	for i := len(m) - 1; i >= 0 && len(out) < limit && key != ""; i-- {
		if m[i].Kind != model.KindDeleted && strings.Contains(model.SearchKey(m[i].Text), key) {
			out = append(out, m[i])
		}
	}
	b.emit(model.SearchEvent{ChatID: chatID, Query: query, Msgs: out})
}

func (b *Backend) PinnedMessages(chatID string) []*model.Message {
	var out []*model.Message
	for _, id := range b.pins[chatID] {
		for _, m := range b.msgs[chatID] {
			if m.ID == id && m.Pinned && m.Kind != model.KindDeleted {
				out = append(out, m)
			}
		}
	}
	// Those pinned from the start, the newest first.
	m := b.msgs[chatID]
	for i := len(m) - 1; i >= 0; i-- {
		if m[i].Pinned && m[i].Kind != model.KindDeleted && !slices.Contains(b.pins[chatID], m[i].ID) {
			out = append(out, m[i])
		}
	}
	return out[:min(len(out), model.PinsMax)]
}

func (b *Backend) AlbumMessage(chatID, albumID string) string {
	for _, m := range b.msgs[chatID] {
		if m.Album == albumID && albumID != "" {
			return m.ID
		}
	}
	return ""
}

// Open marks the chat read, unless ghost mode is on: like the real
// backend, it then leaves the chat unread for its next opening.
func (b *Backend) Open(chatID string) {
	if b.prefs[model.PrefGhost] == "on" {
		return
	}
	for _, c := range b.chats {
		if c.ID == chatID && c.Unread > 0 {
			c.Unread = 0
			cc := *c
			b.emit(model.ChatEvent{Chat: &cc})
		}
	}
}

func (b *Backend) MarkRead(chatIDs []string) {
	for _, id := range chatIDs {
		b.setChat(id, func(c *model.Chat) { c.Unread = 0 })
	}
}

// WantHD implements model.Backend: the demo's pictures have no HD file
// apart, so the offer just goes.
func (b *Backend) WantHD(m *model.Message) {
	b.mu.Lock()
	for _, x := range b.msgs[m.ChatID] {
		if x.ID == m.ID {
			x.HD, x.HDOffered = true, false
		}
	}
	b.mu.Unlock()
}

func (b *Backend) MediaData(chatID, msgID string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.media[chatID+"/"+msgID]
}
func (b *Backend) Logout() {
	// Back to linking, which the demo can't do.
	b.emit(model.ChatsEvent{})
	b.emit(model.ConnEvent{State: model.StateQR, QR: "demo"})
}
func (b *Backend) Retry() {}

// PairPhone gives a made-up pairing code: the demo can't link.
func (b *Backend) PairPhone(phone string) (string, error) { return "WAZZ-DEMO", nil }

type demoChat struct {
	ID, Name, Presence, Typing       string
	IsGroup, Pinned, Favorite, Muted bool
	Archived, Self                   bool
	Bot                              bool // an AI's chat (Meta AI)
	Unread                           int
	Mentioned                        bool
	Disappearing                     uint32 // seconds
	Messages                         []*model.Message
}

func demo(now time.Time) []*demoChat {
	day := func(d int, h, m int) time.Time {
		y, mo, dd := now.AddDate(0, 0, -d).Date()
		return time.Date(y, mo, dd, h, m, 0, 0, now.Location())
	}
	// The coming Sunday, for the family's lunch.
	toSunday := (7 - int(now.Weekday())) % 7
	if toSunday == 0 {
		toSunday = 7
	}
	sunday := day(-toSunday, 0, 0)
	txt := func(fromMe bool, t time.Time, s string) *model.Message {
		return &model.Message{FromMe: fromMe, Text: s, Time: t, Receipt: model.Read}
	}
	grp := func(sender string, t time.Time, s string) *model.Message {
		return &model.Message{Sender: sender, SenderID: strings.ToLower(sender), Text: s, Time: t}
	}
	// sys is a system message, worded as the backend words them.
	sys := func(t time.Time, s string, n model.Notice) *model.Message {
		return &model.Message{Kind: model.KindSystem, Text: s, Time: t, Notice: n, Receipt: model.Read}
	}

	rina := &demoChat{
		ID: "rina", Name: "Rina Kartika", Pinned: true, Favorite: true, Unread: 2,
		Presence: "online",
		Messages: []*model.Message{
			txt(false, day(1, 19, 2), "Hey! Are we still on for the weekend trip?"),
			txt(true, day(1, 19, 5), "Yes!! I already booked the villa in Ubud 🏡"),
			{FromMe: true, Text: "https://villakayu.example/ubud", Time: day(1, 19, 5), Receipt: model.Read,
				Link: &model.LinkPreview{URL: "https://villakayu.example/ubud", Title: "Villa Kayu · Ubud, Bali",
					Description: "A private pool villa among the rice fields, 10 minutes from Ubud center. 3 bedrooms, breakfast included."},
				ImageA: 0x56ab2f, ImageB: 0xa8e063},
			{FromMe: true, Text: "Check in Friday 2pm, check out Sunday noon", Time: day(1, 19, 5), Receipt: model.Read, Starred: true},
			txt(false, day(1, 19, 11), "Perfect. I'll bring the camera"),
			txt(false, day(1, 19, 11), "Should we rent a car or just use Grab the whole time?"),
			txt(true, day(1, 19, 20), "Rent a car I think, it's cheaper for 4 people and we can go to Tegallalang early in the morning before it gets crowded"),
			{FromMe: false, Kind: model.KindImage, Text: "Found this spot near the villa", Time: day(0, 8, 41), ImageA: 0x3a7bd5, ImageB: 0x00d2ff},
			{FromMe: false, Kind: model.KindViewOnce, Media: model.MediaImage, Time: day(0, 8, 42), ImageA: 0xff9a8b, ImageB: 0xff6a88},
			{FromMe: true, Text: "Wow that looks amazing", Time: day(0, 8, 45), Receipt: model.Read, Reactions: reacts("❤️"),
				Quote: &model.Quote{Sender: "Rina Kartika", Text: "📷 Found this spot near the villa"}},
			// Edited twice (see demoVersions).
			{FromMe: true, Text: "Let's go there on Saturday morning, before it gets hot", Time: day(0, 8, 46),
				Receipt: model.Read, Edited: day(0, 8, 49)},
			txt(false, day(0, 9, 30), "Deal 😄"),
			txt(false, day(0, 9, 31), "Also can you send me the villa address? My mom keeps asking"),
		},
	}

	family := &demoChat{
		ID: "family", Name: "Extended Family", IsGroup: true, Pinned: true, Unread: 14, Muted: true, Mentioned: true,
		Presence: "Mom, Dad, Dimas, Sari, You",
		Messages: []*model.Message{
			grp("Mom", day(0, 6, 2), "Good morning everyone 🌞"),
			grp("Dad", day(0, 6, 15), "Morning. Don't forget lunch at home on Sunday"),
			grp("Dimas", day(0, 7, 1), "Got it, Dad 👍"),
			// A view once photo whose media only the phone got.
			{Sender: "Dimas", Kind: model.KindViewOnce, Media: model.MediaImage, OnPhone: true, Time: day(0, 7, 2)},
			grp("Sari", day(0, 7, 3), "I'll bring the cake from that shop we went to yesterday"),
			// An album of five photos: a grid of four, the last one "+2".
			{Sender: "Sari", Kind: model.KindImage, Media: model.MediaImage, Time: day(0, 7, 4), Album: "family-album", ImageA: 0xf6d365, ImageB: 0xfda085},
			{Sender: "Sari", Kind: model.KindImage, Media: model.MediaImage, Time: day(0, 7, 4), Album: "family-album", ImageA: 0x84fab0, ImageB: 0x8fd3f4},
			{Sender: "Sari", Kind: model.KindImage, Media: model.MediaImage, Time: day(0, 7, 4), Album: "family-album", ImageA: 0xa18cd1, ImageB: 0xfbc2eb},
			{Sender: "Sari", Kind: model.KindImage, Media: model.MediaImage, Time: day(0, 7, 4), Album: "family-album", ImageA: 0xfccb90, ImageB: 0xd57eeb},
			{Sender: "Sari", Kind: model.KindImage, Media: model.MediaImage, Time: day(0, 7, 4), Album: "family-album", ImageA: 0x5ee7df, ImageB: 0xb490ca},
			txt(true, day(0, 7, 20), "I'll be a bit late, around noon"),
			grp("Mom", day(0, 9, 12), "Okay sweetie, drive safe"),
			{Sender: "Dad", Forwarded: true, Time: day(0, 9, 20),
				Text: "Reminder: family photo on Saturday at 4pm, wear something bright 📸"},
			{Sender: "Mom", Forwarded: true, ForwardedMany: true, Time: day(0, 9, 22),
				Text: "Good morning! Have a blessed day 🌸🙏"},
			{Sender: "Dad", Forwarded: true, Time: day(0, 9, 23),
				FromChannel: &model.ChannelOrigin{ID: "techdaily@newsletter", Name: "Tech Daily", ServerID: 118},
				Text:        "Phones with 7 years of updates are now the norm, not the exception."},
			// Answers in demoVotes.
			{Sender: "Mom", Media: model.MediaEventInvite, Text: "Sunday lunch at home", Time: day(0, 9, 25),
				Event: &model.EventInfo{Name: "Sunday lunch at home", Start: sunday.Add(12 * time.Hour), End: sunday.Add(15 * time.Hour),
					Description: "Opor ayam and the cake Sari is bringing. Come hungry!",
					Place:       &model.Location{Name: "Mom & Dad's house", Address: "Jl. Kenanga 7, Bandung", Lat: -6.9025, Lng: 107.6187}}},
		},
	}

	work := &demoChat{
		ID: "work", Name: "Product Team", IsGroup: true, Unread: 3,
		Presence: "Andre, Bima, Clara, Dewi, You", Typing: "Clara",
		Messages: []*model.Message{
			sys(day(0, 9, 0), "Andre added you", 0),
			grp("Andre", day(0, 9, 2), "Standup in 5"),
			grp("Andre", day(0, 9, 4), "Webhook payload from yesterday's failed upload:\n```json\n"+demoPayload+"\n```"),
			grp("Dewi", day(0, 9, 12), "⁨\u2063@all⁩ demo for the client moves to 3pm"),
			grp("Dewi", day(0, 9, 13), "⁨\u2062@admin⁩ can someone approve the staging deploy?"),
			// Dewi's status mentioned the group (demoStatusMentions).
			{Sender: "Dewi", Time: day(0, 9, 14), StatusMention: &model.StatusMention{StatusID: "s-d1", Group: true}},
			grp("Clara", day(0, 9, 30), "Release candidate is up on staging. ⁨\u2063@Me Myself⁩ can you check the release notes? ⁨@Bima⁩ too"),
			{Sender: "Bima", SenderID: "bima", Kind: model.KindSticker, Media: model.MediaSticker, Time: day(0, 9, 31),
				Quote: &model.Quote{Sender: "Clara", Text: "Release candidate is up on staging. ⁨\u2063@Me Myself⁩ can you check the release notes? ⁨@Bima⁩ too"}},
			grp("Bima", day(0, 9, 34), "Nice, I'll run the smoke tests"),
			sys(day(0, 9, 35), "Dewi changed the group description", 0),
			{Sender: "Clara", SenderID: "clara", Media: model.MediaDocument, Text: "Release notes v2.4.pdf", Time: day(0, 9, 36), Pinned: true,
				FileName: "Release notes v2.4.pdf", FileSize: 1_284_000, FileType: "application/pdf", Pages: 3},
			{Sender: "Andre", Media: model.MediaVoice, Duration: 42, Time: day(0, 9, 40),
				Waveform: []byte{4, 9, 22, 41, 60, 52, 33, 70, 88, 64, 40, 21, 12, 30, 55, 79, 92, 71, 45, 28, 18, 36, 58,
					74, 61, 39, 24, 15, 9, 27, 49, 66, 83, 95, 77, 52, 31, 19, 12, 25, 46, 68, 57, 34, 22, 14, 29, 51, 73,
					86, 62, 38, 21, 11, 7, 18, 35, 53, 44, 26, 13, 8, 5, 3}},
			{FromMe: true, Media: model.MediaDocument, Text: "Here are the test results", Time: day(0, 9, 52),
				Receipt: model.Read, FileName: "smoke-tests.xlsx", FileSize: 48_200,
				FileType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
			{FromMe: true, Media: model.MediaVoice, Duration: 7, Time: day(0, 9, 53), Receipt: model.Delivered},
			{FromMe: true, Text: "⁨@Andre⁩ ⁨@Dewi⁩ let's sync on the hotfix before standup", Time: day(0, 9, 55),
				Receipt: model.Sent, Whisper: []string{"Andre", "Dewi"}},
		},
	}
	// The labels members gave themselves, beside their names.
	labels := map[string]string{"andre": "Tech lead", "clara": "QA"}
	for _, m := range work.Messages {
		if m.Sender != "" && m.SenderID == "" {
			m.SenderID = strings.ToLower(m.Sender)
		}
		if q := m.Quote; q != nil && q.Sender != "" && q.SenderID == "" {
			q.SenderID = strings.ToLower(q.Sender)
		}
		m.SenderLabel = labels[m.SenderID]
	}

	// Meta AI, under its bot number, with an answer it streamed (edited).
	metaAI := &demoChat{ID: "867051314767696@bot", Name: "Meta AI", Bot: true, Messages: []*model.Message{
		txt(true, day(1, 19, 44), "What can I cook with rice, eggs and spinach?"),
		{Text: "*Spinach fried rice* is quick and filling:\n\n- Fry garlic, add the spinach until it wilts\n- Push it aside, scramble two eggs\n- Add day-old rice and soy sauce, toss well\n\nWant a version without soy sauce?",
			Time: day(1, 19, 45), Edited: day(1, 19, 45)},
	}}
	chats := []*demoChat{
		rina, family, work,
		{ID: "budi", Name: "Budi Santoso", Presence: "last seen today at 08:12", Messages: []*model.Message{
			// Calls: silenced by Do Not Disturb, a group call, missed,
			// answered, and yours.
			{Call: &model.Call{Outcome: model.CallSilenced}, Time: day(0, 7, 41)},
			{Call: &model.Call{Video: true, Outcome: model.CallSilenced}, Time: day(0, 7, 42)},
			{Call: &model.Call{Outcome: model.CallSilenced, Secs: 15, Group: true, Joined: 1}, Time: day(0, 7, 44)},
			{Call: &model.Call{}, Time: day(0, 7, 58)},
			{Call: &model.Call{Video: true, Outcome: model.CallAnswered, Secs: 15}, Time: day(0, 7, 59)},
			{FromMe: true, Call: &model.Call{}, Time: day(0, 8, 0)},
			{FromMe: true, Call: &model.Call{Video: true, Outcome: model.CallAnswered, Secs: 192}, Time: day(0, 8, 1)},
			txt(false, day(0, 8, 2), "Bro, are we still on for futsal tonight?"), {FromMe: true, Text: "Yep, 8 o'clock", Time: day(0, 8, 10), Receipt: model.Read, Reactions: reacts("👍")},
			// Not decrypted yet: "Waiting for this message".
			{Kind: model.KindWaiting, Time: day(0, 8, 12)},
			// Deleted for everyone, kept by Keep deleted messages.
			{Text: "Bring 50k for the court, Andi says he's not paying again 🙄", Time: day(0, 8, 14), Revoked: day(0, 8, 15)},
			// Disappearing messages, the first kept in the chat.
			{Text: "Court 3 this time, the one by the parking lot", Time: day(0, 8, 15), Disappears: true, Kept: true},
			{Text: "Sorry, wrong chat. See you at 8!", Time: day(0, 8, 15), Disappears: true},
		}},
		{ID: "shop", Name: "Sunset Coffee", Presence: "Business account", Messages: []*model.Message{
			{Text: "*Order #4821 is ready* ☕\nYour iced latte is waiting at the counter.", Footer: "Sunset Coffee · 12 Braga St.",
				Time: day(0, 7, 55), Buttons: []model.Button{
					{Kind: model.ButtonReply, Label: "On my way", Value: "otw"},
					{Kind: model.ButtonCopy, Label: "Copy code", Value: "KS-4821"},
					{Kind: model.ButtonURL, Label: "Track order", Value: "https://example.com/track/4821"},
					{Kind: model.ButtonList, Label: "Order again", Sections: []model.ListSection{
						{Title: "Coffee", Rows: []model.ListRow{
							{ID: "latte", Title: "Iced latte", Description: "Same as last time"},
							{ID: "americano", Title: "Americano", Description: "Hot, no sugar"},
						}},
						{Title: "Food", Rows: []model.ListRow{
							{ID: "croissant", Title: "Croissant"},
						}},
					}},
				}},
			{Kind: model.KindUnsupported, Time: day(0, 7, 56)},
			{Text: "Eh, `/setting` isn't a command I know 😅\n\n> Say it in plain words, like \"turn off greetings\"\n> or \"add a rule\".\n\n**Menu** today:\n- Iced latte\n- ~Croissant~ _sold out_\n1. Pick up at the counter\n2. Show code `KS-4821`\n\n【注文】ご来店ありがとうございます！ *太字* 谢谢\n\n```\nQuiz for you - 1/3\n```",
				Time: day(0, 7, 57)},
		}},
		{ID: "mom", Name: "Mom", Favorite: true, Presence: "online", Messages: []*model.Message{
			txt(false, day(1, 20, 1), "Have you eaten yet?"), txt(true, day(1, 20, 30), "Yes, Mom 😊"),
		}},
		{ID: "gym", Name: "Gym Buddies", IsGroup: true, Muted: true, Unread: 27, Presence: "Kevin, Leo, Mike, You", Messages: []*model.Message{
			grp("Kevin", day(1, 21, 40), "Leg day tomorrow, no excuses 🦵"),
			{Sender: "Mike", SenderID: "mike", Kind: model.KindImage, Media: model.MediaVideo, Round: true, Duration: 12,
				Time: day(1, 21, 46), ImageA: 0x3a6073, ImageB: 0x16222a},
			{Sender: "Leo", Kind: model.KindImage, Media: model.MediaVideo, Duration: 18, Text: "New PR on squats 💪",
				Time: day(1, 21, 52), ImageA: 0x232526, ImageB: 0x414345},
		}},
		{ID: "clara", Name: "Clara Wijaya", Presence: "last seen yesterday at 23:40", Messages: []*model.Message{
			{FromMe: true, Text: "Thanks for the review!", Time: day(1, 16, 3), Receipt: model.Read},
			{Text: "https://wa.me/stickerpack/Flump", Time: day(1, 16, 5),
				Link: &model.LinkPreview{URL: "https://wa.me/stickerpack/Flump", Title: "Flump Sticker Pack on WhatsApp",
					Description: "Soft, round, and totally unbothered."},
				Pack: &model.StickerPack{ID: "Flump", FirstParty: true}},
			{FromMe: true, Media: model.MediaStickerPack, Text: "Office cats", Time: day(1, 16, 6), Receipt: model.Read,
				Pack: &model.StickerPack{ID: "com.example.stickers office-cats", Name: "Office cats", Publisher: "Clara", Count: 12}},
		}},
		{ID: "landlord", Name: "Mr. Harto (Landlord)", Presence: "last seen 2 days ago", Messages: []*model.Message{
			txt(false, day(2, 10, 0), "Hi, I've received this month's payment. Thank you"),
			txt(false, day(2, 10, 3), "If the sink leaks again, call him directly"),
			{Media: model.MediaContact, Text: "Pak Joko (Plumber)", Time: day(2, 10, 3), Contacts: []model.ContactCard{
				{Name: "Pak Joko (Plumber)", Phones: []model.ContactPhone{{Number: "+62 812-9876-5432", WAID: "6281298765432"}}}}},
		}},
		{ID: "dewi", Name: "Dewi Lestari", Presence: "online", Disappearing: 7 * 24 * 3600, Messages: []*model.Message{
			{FromMe: true, Text: "See you at the conference!", Time: day(3, 14, 22), Receipt: model.Read},
			{Media: model.MediaLocation, Text: "Bali Nusa Dua Convention Center", Time: day(3, 14, 40),
				Location: &model.Location{Name: "Bali Nusa Dua Convention Center", Address: "Kawasan Pariwisata Nusa Dua, Bali",
					Lat: -8.8008, Lng: 115.2310}},
			txt(false, day(3, 14, 41), "The registration desk is at the north entrance"),
		}},
		{ID: "courier", Name: "+62 812-3456-7890", Presence: "", Messages: []*model.Message{
			txt(false, day(4, 11, 5), "Your package is at the front door"),
		}},
		{ID: "uni", Name: "CS Alumni 2019", IsGroup: true, Muted: true, Presence: "142 members", Messages: []*model.Message{
			grp("Fajar", day(5, 19, 0), "This year's reunion is in Bandung, fill in the form if you want to come"),
			grp("Fajar", day(5, 19, 2), "Want to join the organizing committee? Join here: "+inviteLink(inviteReunion)),
			grp("Kevin", day(5, 19, 10), "Futsal every Thursday, join: "+inviteLink(inviteFutsal)),
		}},
		{ID: "andre", Name: "Andre", Presence: "last seen recently", Messages: []*model.Message{
			{FromMe: true, Kind: model.KindImage, Text: "", Time: day(6, 12, 30), Receipt: model.Read, ImageA: 0xf7971e, ImageB: 0xffd200},
		}},
		{ID: "sari", Name: "Sari", Presence: "last seen recently", Messages: []*model.Message{
			txt(false, day(9, 17, 45), "Happy birthday!! 🎉🎂"), txt(true, day(9, 18, 0), "Thank you Sari!!"),
		}},
		{ID: "bank", Name: "Kevin Pratama", Presence: "last seen recently", Messages: []*model.Message{
			aiAnswer(day(15, 8, 52)),
			txt(false, day(15, 9, 0), "Ok noted"),
		}},

		// Two communities (see demoExtras): CS Alumni Hub, where you're a
		// member and only its admins post announcements, and Product HQ,
		// which you run.
		{ID: "alumni-ann", Name: "Announcements", IsGroup: true, Muted: true, Unread: 2, Messages: []*model.Message{
			grp("Fajar", day(3, 10, 0), "Welcome to the CS Alumni Hub! News that matters to every group in the community lands here."),
			{Sender: "Fajar", Kind: model.KindImage, Media: model.MediaImage, Text: "Reunion venue shortlist: vote in the 2019 group",
				Time: day(1, 18, 30), ImageA: 0x1d976c, ImageB: 0x93f9b9, Reactions: reacts("🎉")},
			grp("Fajar", day(0, 8, 30), "Reunion registration closes on the 30th. Don't forget to fill in the form!"),
		}},
		{ID: "jobs", Name: "Alumni Jobs Board", IsGroup: true, Muted: true, Unread: 5, Presence: "Fajar, Kevin, Sari, You", Messages: []*model.Message{
			grp("Kevin", day(1, 10, 15), "Backend engineer opening at my company, Go and Postgres. DM me if interested"),
			grp("Sari", day(1, 10, 40), "Is it remote?"),
			grp("Kevin", day(1, 10, 42), "Hybrid, two days in the office"),
			grp("Fajar", day(0, 7, 5), "Reminder: no recruiter spam please, only real openings"),
		}},
		{ID: "work-ann", Name: "Announcements", IsGroup: true, Messages: []*model.Message{
			{FromMe: true, Text: "Welcome to Product HQ! Every team's news goes here.", Time: day(8, 9, 0), Receipt: model.Read},
			{FromMe: true, Kind: model.KindImage, Media: model.MediaImage, Text: "Q4 roadmap is out. Details in the Product Team group",
				Time: day(2, 15, 10), Receipt: model.Read, ImageA: 0x667eea, ImageB: 0x764ba2, Reactions: reacts("😮")},
			{Sender: "Andre", SenderID: "andre", Text: "Heads up: the staging freeze starts Friday at noon", Time: day(0, 9, 45)},
		}},
		{ID: "design", Name: "Design Crew", IsGroup: true, Unread: 1, Presence: "Clara, Dewi, You", Messages: []*model.Message{
			grp("Dewi", day(1, 15, 0), "Updated the onboarding mockups, take a look when you can"),
			grp("Clara", day(1, 15, 20), "Love the new empty states! Can we try a darker header too?"),
			txt(true, day(1, 15, 30), "Agree, I'll try both and share a comparison"),
			grp("Dewi", day(0, 9, 40), "Comparison is in the Figma file 🎨"),
			// Votes in demoVotes.
			{Sender: "Dewi", Media: model.MediaPoll, Text: "Which header should we ship?", Time: day(0, 9, 41),
				Poll: &model.PollState{Max: 1, AllowAdd: true, End: day(-2, 18, 0), Options: []model.PollOption{{Name: "Light header"}, {Name: "Dark header"},
					{Name: "Both, as a setting"}}}},
		}},
		{ID: "old-project", Name: "Old Project Group", IsGroup: true, Archived: true, Presence: "Andre, Bima, You", Messages: []*model.Message{
			grp("Andre", day(40, 11, 0), "Project wrapped up, thanks everyone!"),
		}},
		{ID: "me@lid", Name: "Me Myself", Self: true, Messages: []*model.Message{
			txt(true, day(2, 22, 15), "Buy oat milk, call the dentist, renew the passport"),
		}},
		metaAI,
	}
	return chats
}

// demoPayload is a long message with words wider than a bubble.
const demoPayload = `{
  "key": {
    "id": "ACD80DE0EC2275EECAB1B4A487615253",
    "remoteJid": "120363425908525988@g.us",
    "fromMe": false
  },
  "message": {
    "imageMessage": {
      "URL": "https://mmg.whatsapp.net/v/t62.7118-24/796144583_4522803077960082_8ccb=11-4&oh=01_Q5Aa5gH7L8XOkHm8",
      "mimetype": "image/jpeg",
      "fileSHA256": "/yAxP7afG0KX+ig1w8S/mtcK4KvdGRP2HhcMuIa8FFA=",
      "fileLength": "44840",
      "height": 704,
      "width": 699,
      "mediaKey": "EWbkHEbqabqw2xi13RSWqfDqOlAr6QFNP7O0Y2Vb5mE=",
      "fileEncSHA256": "jhsPv3LYM8PU30c5M977a/sMI/T2PG3SJ0la1zuPrVI=",
      "directPath": "/v/t62.7118-24/796144583_4522803077960082_8ccb=11-4&oh=01_Q5Aa5gH7L8XOkHm8",
      "mediaKeyTimestamp": "1790817086",
      "JPEGThumbnail": "/9j/4AAQSkZJRgABAQAAAQABAAD/2wCEABsbGxscGx4hIR4qLSgtKj04MzM4PV1CR0JHQl2NWGdYWGdYjX2Xe3N7l33gsJycsOD/2c7Z//////////////////////////////////8BGxsbGxwbHiEhHiotKC0qPTgzMzg9XUJHQkdCXY1YZ1hYZ1iNfZd7c3uXfeCwnJyw4P/Zztn////////////////////////////////////"
    }
  }
}`
