package mock

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Demo data for the non-chat parts of the UI: statuses, channels,
// communities and the info panel.
type extras struct {
	statuses    []*model.StatusThread
	privacy     model.StatusPrivacy
	channels    []*model.Channel
	suggested   []*model.Channel
	discovered  bool // DiscoverChannels was called: every suggestion shows
	created     int  // channels CreateChannel made
	communities []*model.Community
	infos       map[string]*model.ChatInfo
	summaries   map[string]model.MediaSummaryEvent // canned info panel media
	posted      int                                // status updates posted, for their IDs
}

func (b *Backend) Statuses() []*model.StatusThread { return b.statuses }

func (b *Backend) ViewStatus(threadID, statusID string) {
	for _, t := range b.statuses {
		for _, u := range t.Updates {
			if t.ID == threadID && u.ID == statusID && !t.Mine {
				u.Viewed = true
			}
		}
	}
	b.emit(model.StatusEvent{})
}

// LikeStatus likes or unlikes a demo status update.
func (b *Backend) LikeStatus(statusID string, like bool) {
	for _, t := range b.statuses {
		for _, u := range t.Updates {
			if u.ID == statusID && !t.Mine {
				u.Liked = like
			}
		}
	}
	b.emit(model.StatusEvent{})
}

// StatusViews returns demo viewers of your own updates, and a reply.
func (b *Backend) StatusViews(statusID string) model.StatusViews {
	var v model.StatusViews
	for _, t := range b.statuses {
		for _, u := range t.Updates {
			if !t.Mine || u.ID != statusID || u.Views == 0 {
				continue
			}
			now := b.now()
			people := []model.StatusViewer{
				{ID: "rina", Name: "Rina Kartika", At: now.Add(-2 * time.Minute), Reaction: "❤️"},
				{ID: "budi", Name: "Budi Santoso", At: now.Add(-5 * time.Minute)},
				{ID: "dewi", Name: "Dewi Lestari", At: now.Add(-14 * time.Minute)},
				{ID: "clara", Name: "Clara Wijaya", At: now.Add(-47 * time.Minute)},
			}
			v.Viewers = people[:min(u.Views, len(people))]
			v.Replies = []model.StatusReply{{ID: "rina", Name: "Rina Kartika", Msg: &model.Message{
				ID: "status-reply-1", ChatID: "rina", Sender: "Rina Kartika", SenderID: "rina",
				Text: "So pretty! Where is this?", Time: now.Add(-90 * time.Second)}}}
		}
	}
	return v
}

// PostStatus adds the update to your own thread. A photo is its own
// preview.
func (b *Backend) PostStatus(p model.StatusPost) {
	b.posted++
	up := &model.StatusUpdate{ID: "posted-" + strconv.Itoa(b.posted), FromMe: true, Sender: "You", SenderID: "me", Text: p.Text, Background: p.Background, Time: b.now()}
	if f := p.File; f != nil {
		up.Media = f.Media
		if st, err := os.Stat(f.Path); f.Media == model.MediaImage && err == nil && st.Size() < 8<<20 {
			up.Thumb, _ = os.ReadFile(f.Path)
			b.mu.Lock()
			if b.media == nil {
				b.media = map[string][]byte{}
			}
			b.media["status@broadcast/"+up.ID] = up.Thumb
			b.mu.Unlock()
		}
	}
	if sh := p.Share; sh != nil {
		// A channel's post, as the picture of its card the UI drew.
		up.Channel, up.CardArea = sh.Post.FromChannel, sh.Card
		if up.Channel == nil {
			up.Channel = &model.ChannelOrigin{ID: sh.Post.ChatID}
		}
		if p.File != nil {
			_ = os.Remove(p.File.Path)
		}
		if sh.Base != "" {
			_ = os.Remove(sh.Base)
		}
	}
	var mine *model.StatusThread
	for _, t := range b.statuses {
		if p.GroupID == "" && t.Mine || p.GroupID != "" && t.Group && t.ID == p.GroupID {
			mine = t
		}
	}
	if mine == nil {
		mine = &model.StatusThread{ID: "me", Mine: true}
		if p.GroupID != "" {
			mine = &model.StatusThread{ID: p.GroupID, Name: "Group status", Group: true}
		}
		b.statuses = append([]*model.StatusThread{mine}, b.statuses...)
	}
	mine.Updates = append(mine.Updates, up)
	b.emit(model.StatusEvent{})
}

// ReshareStatus posts a copy of a demo status update as your own, if its
// poster allowed it.
func (b *Backend) ReshareStatus(statusID string) {
	for _, t := range b.statuses {
		for _, u := range t.Updates {
			if u.ID != statusID || t.Mine || !u.Reshare {
				continue
			}
			b.mu.Lock()
			pic := b.media["status@broadcast/"+u.ID]
			b.mu.Unlock()
			b.posted++
			cp := &model.StatusUpdate{ID: "posted-" + strconv.Itoa(b.posted), FromMe: true, Sender: "You", SenderID: "me",
				Media: u.Media, Text: u.Text, Background: u.Background, Thumb: u.Thumb, Duration: u.Duration, Song: u.Song, Time: b.now()}
			if pic != nil {
				b.mu.Lock()
				b.media["status@broadcast/"+cp.ID] = pic
				b.mu.Unlock()
			}
			for _, m := range b.statuses {
				if m.Mine {
					m.Updates = append(m.Updates, cp)
					b.emit(model.StatusEvent{})
					return
				}
			}
			b.statuses = append([]*model.StatusThread{{ID: "me", Mine: true, Updates: []*model.StatusUpdate{cp}}}, b.statuses...)
			b.emit(model.StatusEvent{})
			return
		}
	}
}

// StatusPrivacy returns the demo setting, as if synced from the phone.
func (b *Backend) StatusPrivacy() *model.StatusPrivacy {
	p := b.privacy
	p.Editable = true
	p.Lists = slices.Clone(p.Lists)
	return &p
}

// SetStatusPrivacy keeps the new setting; a new audience gets an ID.
func (b *Backend) SetStatusPrivacy(p model.StatusPrivacy) {
	p.Lists = slices.Clone(p.Lists)
	for i := range p.Lists {
		if p.Lists[i].ID == "" {
			b.posted++
			p.Lists[i].ID = "list-" + strconv.Itoa(b.posted)
			if p.Audience == model.AudienceList && p.ListID == "" {
				p.ListID = p.Lists[i].ID
			}
		}
	}
	switch p.Audience {
	case model.AudienceContacts:
		p.Count = 0
	case model.AudienceExcept:
		p.Count = len(p.Except)
	case model.AudienceOnly:
		p.Count = len(p.Only)
	case model.AudienceClose:
		p.Count = len(p.Close)
	case model.AudienceList:
		if l := p.List(p.ListID); l != nil {
			p.Count = len(l.Members)
		}
	}
	b.privacy = p
	b.emit(model.StatusEvent{})
}

// MuteStatus hides or shows a demo poster's status updates.
func (b *Backend) MuteStatus(id string, muted bool) {
	for _, t := range b.statuses {
		if t.ID == id && !t.Mine && !t.Group {
			t.Muted = muted
		}
	}
	b.emit(model.StatusEvent{})
}

func (b *Backend) Channels() []*model.Channel { return b.channels }

func (b *Backend) FollowChannel(id string) {
	for i, ch := range b.suggested {
		if ch.ID == id {
			ch.Following = true
			ch.Time = b.now()
			b.channels = append([]*model.Channel{ch}, b.channels...)
			b.suggested = append(b.suggested[:i:i], b.suggested[i+1:]...)
			b.emit(model.ChannelsEvent{})
			return
		}
	}
}

func (b *Backend) SuggestedChannels() []*model.Channel {
	if b.discovered {
		return b.suggested
	}
	return b.suggested[:min(len(b.suggested), 3)]
}

func (b *Backend) UnfollowChannel(id string) {
	for i, ch := range b.channels {
		if ch.ID == id {
			ch.Following, ch.Owner = false, false
			b.channels = slices.Delete(b.channels, i, i+1)
			b.suggested = append([]*model.Channel{ch}, b.suggested...)
			b.emit(model.ChannelsEvent{})
			return
		}
	}
}

func (b *Backend) MuteChannel(id string, muted bool) {
	for _, ch := range b.channels {
		if ch.ID == id {
			ch.Muted = muted
		}
	}
	b.emit(model.ChannelsEvent{})
}

func (b *Backend) RefreshChannel(string) { b.emit(model.ChannelsEvent{}) }

func (b *Backend) DiscoverChannels() {
	b.discovered = true
	b.emit(model.ChannelsEvent{})
}

func (b *Backend) CreateChannel(name, description string, picture []byte) {
	b.created++
	ch := &model.Channel{ID: fmt.Sprintf("mine%d@newsletter", b.created), Name: name, Description: description,
		Invite: fmt.Sprintf("DemoChannelMine%d", b.created), Following: true, Owner: true, Followers: 1,
		Created: b.now(), Time: b.now()}
	ch.Last = &model.Message{ID: ch.ID + "-0", ChatID: ch.ID, FromMe: true, Kind: model.KindText,
		Text: `You created this channel, "` + name + `"`, Time: ch.Created}
	b.channels = append([]*model.Channel{ch}, b.channels...)
	b.emit(model.ChannelsEvent{})
	b.emit(model.ChannelCreatedEvent{ID: ch.ID})
}

func (b *Backend) DeleteChannel(id string) {
	b.channels = slices.DeleteFunc(b.channels, func(ch *model.Channel) bool { return ch.ID == id && ch.Owner })
	delete(b.msgs, id)
	b.emit(model.ChannelsEvent{})
}
func (b *Backend) Communities() []*model.Community { return b.communities }

// demoAdmins administer the demo groups besides you, Admin pill shown.
var demoAdmins = map[string]bool{"andre": true}

// Info returns canned details, or builds them from the chat's messages.
func (b *Backend) Info(chatID string) *model.ChatInfo {
	if info, ok := b.infos[chatID]; ok {
		return info
	}
	var chat *model.Chat
	for _, c := range b.chats {
		if c.ID == chatID {
			chat = c
		}
	}
	if chat == nil {
		// A group member you have no chat with.
		name := ""
		for _, ms := range b.msgs {
			for _, m := range ms {
				if m.SenderID == chatID {
					name = m.Sender
				}
			}
		}
		if name == "" {
			return nil
		}
		chat = &model.Chat{ID: chatID, Name: name}
	}
	info := &model.ChatInfo{ID: chatID, Name: chat.Name, IsGroup: chat.IsGroup, Disappearing: chat.Disappearing}
	if !chat.IsGroup {
		info.Phone = "+62 812-5550-" + itoa4(len(chat.Name)*37)
		info.About, info.AboutSet = demoAbout(chatID), b.now().AddDate(0, -7, -12)
		info.Common = b.commonGroups(chatID)
		return info
	}
	info.ShareKnown = true // every group's node has Send message history
	info.Members = []model.Member{{ID: "me", Name: "You", Admin: true, Me: true}}
	seen := map[string]bool{}
	for _, m := range b.msgs[chatID] {
		if m.Sender != "" && !seen[m.Sender] {
			seen[m.Sender] = true
			id := m.SenderID
			if id == "" {
				id = strings.ToLower(m.Sender) // demo messages may leave it out
			}
			mem := model.Member{ID: id, Name: m.Sender, Label: m.SenderLabel, Admin: demoAdmins[id], ShowAdmin: demoAdmins[id]}
			if push, ok := strings.CutPrefix(m.Sender, "~"); ok {
				mem.Push = push // a hidden number, or Name would be it
			} else {
				mem.Contact, mem.Phone = m.Sender, "+62 812-5550-"+itoa4(len(m.Sender)*37)
			}
			info.Members = append(info.Members, mem)
		}
	}
	return info
}

// MediaSummary returns canned media, or counts the chat's pictures.
func (b *Backend) MediaSummary(chatID string) {
	if ev, ok := b.summaries[chatID]; ok {
		b.emit(ev)
		return
	}
	ev := model.MediaSummaryEvent{ChatID: chatID}
	for _, m := range b.msgs[chatID] {
		if m.Kind == model.KindImage {
			ev.Count++
			ev.Media = append(ev.Media, m)
		}
	}
	b.emit(ev)
}

// commonGroups lists the groups where id has sent a message.
func (b *Backend) commonGroups(id string) []model.CommonGroup {
	var out []model.CommonGroup
	for _, c := range b.chats {
		if !c.IsGroup {
			continue
		}
		for _, m := range b.msgs[c.ID] {
			if m.SenderID == id {
				g := model.CommonGroup{ID: c.ID, Name: c.Name, Members: c.Presence}
				for _, cm := range b.communities {
					if c.ID == cm.Announcements || slices.Contains(cm.Groups, c.ID) {
						g.Community, g.CommunityID = cm.Name, cm.ID
					}
				}
				out = append(out, g)
				break
			}
		}
	}
	return out
}

func itoa4(n int) string {
	b := []byte{'0', '0', '0', '0'}
	for i := 3; i >= 0; i-- {
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b)
}

// thumb makes a small JPEG gradient standing in for a photo preview.
func thumb(a, b uint32) []byte {
	const n = 48
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	ca, cb := rgb(a), rgb(b)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			t := float32(x+y) / (2 * n)
			img.Set(x, y, color.RGBA{
				R: uint8(float32(ca.R)*(1-t) + float32(cb.R)*t),
				G: uint8(float32(ca.G)*(1-t) + float32(cb.G)*t),
				B: uint8(float32(ca.B)*(1-t) + float32(cb.B)*t),
				A: 0xff,
			})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80})
	return buf.Bytes()
}

func rgb(c uint32) color.RGBA {
	return color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

func status(id string, t time.Time, viewed bool, a, b uint32) *model.StatusUpdate {
	return &model.StatusUpdate{ID: id, Media: model.MediaImage, Time: t, Viewed: viewed, Thumb: thumb(a, b)}
}

func textStatus(id string, t time.Time, viewed bool, text string, bg uint32) *model.StatusUpdate {
	return &model.StatusUpdate{ID: id, Text: text, Time: t, Viewed: viewed, Background: bg}
}

// withSong gives a demo status a song.
func withSong(up *model.StatusUpdate) *model.StatusUpdate {
	up.Song = &model.Song{Artist: "Nadin Amizah", Title: "Bertaut"}
	return up
}

// reshareable marks a demo update its poster lets others share.
func reshareable(up *model.StatusUpdate) *model.StatusUpdate {
	up.Reshare = true
	return up
}

// viewedBy marks one of your own updates seen by n people (StatusViews).
func viewedBy(n int, u *model.StatusUpdate) *model.StatusUpdate {
	u.Views = n
	return u
}

// closeFriends marks u as shared with its poster's close friends.
func closeFriends(u *model.StatusUpdate) *model.StatusUpdate {
	u.Audience, u.AudienceEmoji = "Close friends", "💜"
	return u
}

func demoDate(y int, mo time.Month, d int) time.Time {
	return time.Date(y, mo, d, 12, 0, 0, 0, time.Local)
}

// demoExtras fills statuses, channels and communities for the demo account.
func demoExtras(at func(daysAgo, h, m int) time.Time) extras {
	return extras{
		statuses: []*model.StatusThread{
			{ID: "me", Mine: true, Updates: []*model.StatusUpdate{viewedBy(4, status("s-me", at(0, 7, 12), false, 0x2c3e50, 0x4ca1af))}},
			{ID: "rina", Name: "Rina Kartika", Updates: []*model.StatusUpdate{
				reshareable(withSong(status("s-r1", at(0, 9, 2), false, 0xee9ca7, 0xffdde1))), closeFriends(status("s-r2", at(0, 9, 5), false, 0x3a7bd5, 0x00d2ff))}},
			{ID: "budi", Name: "Budi Santoso", Updates: []*model.StatusUpdate{
				reshareable(textStatus("s-b1", at(0, 6, 40), false, "Futsal tonight? ⚽", 0xff8a8c54))}},
			{ID: "dewi", Name: "Dewi Lestari", Updates: []*model.StatusUpdate{
				status("s-d1", at(1, 21, 15), true, 0x134e5e, 0x71b280)}},
			{ID: "landlord", Name: "Mr. Harto (Landlord)", Muted: true, Updates: []*model.StatusUpdate{
				textStatus("s-h1", at(0, 8, 15), false, "Water off 10:00–12:00 tomorrow for pipe repairs.", 0xff243640)}},
		},
		privacy: model.StatusPrivacy{
			Audience: model.AudienceList, ListID: "list-trip", Count: 3,
			Except: []string{"landlord", "bank"},
			Close:  []string{"rina", "dewi", "mom"},
			Lists: []model.StatusList{
				{ID: "list-trip", Name: "Bali trip", Emoji: "🌴", Members: []string{"rina", "budi", "sari"}},
				{ID: "list-work", Name: "Work", Emoji: "💼", Members: []string{"andre", "clara", "dewi", "bank"}},
			},
		},
		channels: []*model.Channel{
			{ID: "techdaily@newsletter", Name: "Tech Daily", Verified: true, Followers: 1200000, Following: true, Unread: 3, Time: at(0, 8, 0),
				Description: "Launches, leaks and the stories behind them. New posts every morning.", Invite: "DemoChannelTech",
				Created: demoDate(2024, 2, 11),
				Last: &model.Message{Text: "The biggest launches of the week, in one thread 🧵", Time: at(0, 8, 0), Forwards: 5800,
					Reactions: []model.ReactionCount{{Emoji: "👍", Count: 1840}, {Emoji: "❤️", Count: 912}, {Emoji: "🔥", Count: 230}}}},
			{ID: "resep@newsletter", Name: "Archipelago Recipes", Followers: 82000, Following: true, Muted: true, Time: at(1, 17, 30),
				Description: "Home cooking from Sabang to Merauke.", Invite: "DemoChannelResep", Created: demoDate(2023, 11, 2),
				Last: &model.Message{Media: model.MediaImage, Kind: model.KindImage, Text: "Authentic Padang rendang, step by step", Time: at(1, 17, 30)}},
			{ID: "wazzapnews@newsletter", Name: "Wazzap Updates", Followers: 214, Following: true, Owner: true, Time: at(2, 20, 15),
				Description: "What's new in WazzapClients.", Invite: "DemoChannelWazzap", Created: demoDate(2026, 9, 1),
				Last: &model.Message{FromMe: true, Text: "Channels now load older posts as you scroll up.", Time: at(2, 20, 15), Views: 14,
					Reactions: []model.ReactionCount{{Emoji: "🎉", Count: 12}}}},
		},
		suggested: []*model.Channel{
			{ID: "whatsapp@newsletter", Name: "WhatsApp", Verified: true, Followers: 220000000,
				Description: "Official channel of WhatsApp."},
			{ID: "bola@newsletter", Name: "National Football", Followers: 540000,
				Description: "Scores, transfers and match highlights from the national league, every matchday."},
			{ID: "gempa@newsletter", Name: "Earthquake Alerts", Verified: true, Followers: 3100000},
			{ID: "kopi@newsletter", Name: "Coffee Atlas", Followers: 46000},
			{ID: "kereta@newsletter", Name: "Rail Travel Tips", Verified: true, Followers: 128000},
		},
		communities: []*model.Community{
			{ID: "alumni-hub@g.us", Name: "CS Alumni Hub", Announcements: "alumni-ann", Groups: []string{"uni", "jobs"}},
			{ID: "product-hub@g.us", Name: "Product HQ", Announcements: "work-ann", Groups: []string{"work", "design"}},
		},
		summaries: map[string]model.MediaSummaryEvent{
			"shop": {ChatID: "shop", Count: 3, Media: []*model.Message{
				{ID: "s1", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0x8d6e63, ImageB: 0xd7ccc8},
				{ID: "s2", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0x5d4037, ImageB: 0xbcaaa4},
				{ID: "s3", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0xefebe9, ImageB: 0xa1887f},
			}},
		},
		infos: map[string]*model.ChatInfo{
			// Only admins post announcements: Fajar runs the alumni hub, you run Product HQ.
			"alumni-ann": {
				ID: "alumni-ann", Name: "CS Alumni Hub", IsGroup: true, Announce: true, Locked: true,
				Members: []model.Member{
					{ID: "me@lid", Name: "You", Me: true},
					{ID: "fajar", Name: "Fajar", Contact: "Fajar", Phone: "+62 812-5550-0518", Admin: true},
				},
			},
			"work-ann": {
				ID: "work-ann", Name: "Product HQ", IsGroup: true, Announce: true, Locked: true,
				Members: []model.Member{
					{ID: "me@lid", Name: "You", Admin: true, Me: true},
					{ID: "andre", Name: "Andre", Contact: "Andre", Phone: "+62 812-5550-0222", Admin: true},
				},
			},
			"shop": {
				ID: "shop", Name: "Sunset Coffee", Phone: "+62 812-5550-0123", About: "Coffee, pastries and good mornings.",
				Business: &model.Business{
					Name: "Sunset Coffee", Category: "Cafe",
					Description: "Small-batch coffee roasted in Bandung. Order ahead and skip the line.",
					Address:     "12 Braga St., Bandung", Email: "hello@sunsetcoffee.example",
					Websites: []string{"https://sunsetcoffee.example"}, TimeZone: "Asia/Jakarta",
					Hours: []model.BusinessHours{
						{Day: time.Sunday, Mode: "specific_hours", Open: 8 * 60, Close: 18 * 60},
						{Day: time.Monday, Mode: "specific_hours", Open: 7 * 60, Close: 21 * 60},
						{Day: time.Tuesday, Mode: "specific_hours", Open: 7 * 60, Close: 21 * 60},
						{Day: time.Wednesday, Mode: "specific_hours", Open: 7 * 60, Close: 21 * 60},
						{Day: time.Thursday, Mode: "specific_hours", Open: 7 * 60, Close: 21 * 60},
						{Day: time.Friday, Mode: "specific_hours", Open: 7 * 60, Close: 22 * 60},
						{Day: time.Saturday, Mode: "specific_hours", Open: 8 * 60, Close: 22 * 60},
					},
				},
			},
		},
	}
}

// referenceExtras fills the reference account's Status, Channels and
// Communities screens and the Bot Playground group's info panel.
func referenceExtras(at func(daysAgo, h, m int) time.Time) extras {
	date := func(y int, mo time.Month, d int) time.Time { return time.Date(y, mo, d, 12, 0, 0, 0, time.Local) }
	return extras{
		statuses: []*model.StatusThread{
			{ID: "me", Mine: true, Updates: []*model.StatusUpdate{status("me-1", at(1, 16, 55), false, 0x1f2a30, 0x8a8f7a)}},
			{ID: "maya@lid", Name: "Maya Putri", Updates: []*model.StatusUpdate{
				withSong(status("z1", at(0, 6, 30), false, 0xf5f0d8, 0x2f8a6b)), status("z2", at(0, 6, 40), false, 0xf0e6c0, 0x3f9a7b),
				status("z3", at(0, 6, 45), false, 0xf8f3e0, 0x2c7d5f)}},
			{ID: "luna@lid", Name: "luna°~~", Updates: []*model.StatusUpdate{status("i1", at(0, 6, 11), false, 0x5a5048, 0xcfc6bd)}},
			{ID: "greenleaf@lid", Name: "Greenleaf Invest", Updates: []*model.StatusUpdate{
				status("b1", at(1, 10, 2), true, 0x0f3b2a, 0x1d6b48), status("b2", at(1, 10, 12), false, 0x0c3324, 0x2a7a55)}},
			{ID: "orbit@lid", Name: "Orbit", Updates: []*model.StatusUpdate{textStatus("be1", at(1, 23, 29), true, "✨", 0xffa8327f)}},
			{ID: "tara@lid", Name: "Tara", Updates: []*model.StatusUpdate{status("q1", at(1, 22, 9), true, 0x6f6a66, 0xe7e2dc)}},
		},
		channels: []*model.Channel{
			{ID: "pastel@newsletter", Name: "Pastel Stickers", Following: true, Time: at(1, 19, 0),
				Last: &model.Message{Media: model.MediaSticker, Kind: model.KindSticker, Time: at(1, 19, 0)}},
			{ID: "scholar@newsletter", Name: "Campus Scholarships - Study Abroad Info", Following: true, Unread: 2, Time: at(1, 18, 0),
				Last: &model.Message{Text: "🎓 SUMMER SHORT COURSE 2026 – FULLY FUNDED", Time: at(1, 18, 0)}},
			{ID: "greenleaf@newsletter", Name: "Greenleaf Invest", Following: true, Time: at(1, 10, 12),
				Last: &model.Message{Media: model.MediaImage, Kind: model.KindImage, Text: "This week's bond yields in the secondary market", Time: at(1, 10, 12)}},
			{ID: "science@newsletter", Name: "science bits", Following: true, Time: date(2026, 9, 5),
				Last: &model.Message{Media: model.MediaSticker, Kind: model.KindSticker, Time: date(2026, 9, 5)}},
			{ID: "novabot@newsletter", Name: "Nova Bot", Following: true, Time: date(2026, 3, 17),
				Last: &model.Message{FromMe: true, Text: `You created this channel, "Nova Bot"`, Time: date(2026, 3, 17)}},
		},
		suggested: []*model.Channel{
			{ID: "pulse@newsletter", Name: "Market Pulse", Followers: 17000},
			{ID: "tickerly@newsletter", Name: "Tickerly", Verified: true, Followers: 736000},
			{ID: "japanese@newsletter", Name: "Learn Japanese 🇯🇵", Followers: 1400000},
			{ID: "harbor@newsletter", Name: "Harbor Securities", Followers: 31000},
			{ID: "weather@newsletter", Name: "Weather Alerts", Verified: true, Followers: 7000000},
		},
		communities: []*model.Community{
			{ID: "anime@g.us", Name: "Anime Watch Party", Announcements: "anime-ann@g.us",
				Groups: []string{"botsonly@g.us", "sketch@g.us", "anime-3@g.us"}},
			{ID: "novabot@g.us", Name: "Nova Bot", Announcements: "nova-ann@g.us",
				Groups: []string{"lounge@g.us", "support@g.us"}},
			{ID: "acme@g.us", Name: "Acme API Updates", Announcements: "apinews-ann@g.us",
				Groups: []string{"apinews@g.us"}},
		},
		summaries: map[string]model.MediaSummaryEvent{
			"botlab@g.us": {ChatID: "botlab@g.us", Count: 276, Media: []*model.Message{
				{ID: "m1", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0xd8d4cf, ImageB: 0x2b2b2b},
				{ID: "m2", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0xf4f4f4, ImageB: 0xdadde3},
				{ID: "m3", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0x1b2330, ImageB: 0x2d3a4d},
				{ID: "m4", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0xf4f4f4, ImageB: 0xdadde3},
			}},
			"nova@lid": {ChatID: "nova@lid", Count: 133, Media: []*model.Message{
				{ID: "v1", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0x1b2330, ImageB: 0x2d3a4d},
				{ID: "v2", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0xf4e4dc, ImageB: 0x8a3a3a},
				{ID: "v3", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0xf4e4dc, ImageB: 0x3a6a8a},
				{ID: "v4", Kind: model.KindImage, Media: model.MediaImage, ImageA: 0xf4f4f4, ImageB: 0xd88a9a},
			}},
		},
		infos: map[string]*model.ChatInfo{
			// Only admins post announcements: you run Nova Bot, not the anime community.
			"anime-ann@g.us": {
				ID: "anime-ann@g.us", Name: "Anime Watch Party", IsGroup: true, Announce: true, Locked: true,
				Members: []model.Member{
					{ID: "me@lid", Name: "You", Me: true},
					{ID: "mangafan@lid", Name: "~MangaFan42", Push: "MangaFan42", Admin: true},
				},
			},
			"nova-ann@g.us": {
				ID: "nova-ann@g.us", Name: "Nova Bot", IsGroup: true, Announce: true, Locked: true,
				Members: []model.Member{
					{ID: "me@lid", Name: "You", Admin: true, Me: true},
					{ID: "nova@lid", Name: "Nova", Admin: true},
				},
			},
			"botlab@g.us": {
				ID: "botlab@g.us", Name: "Bot Playground", IsGroup: true,
				About: "A group for trying out chat bots, Nova in particular",
				Members: []model.Member{
					{ID: "me@lid", Name: "You", Admin: true, SuperAdmin: true, Me: true},
					{ID: "dimas@lid", Name: "Dimas Arya", Admin: true},
					{ID: "nova@lid", Name: "Nova", Admin: true},
					{ID: "alazka@lid", Name: "~Alazka", Push: "Alazka", Phone: "+62 812-5550-0301", Admin: true},
					{ID: "bima@lid", Name: "~Bima", Push: "Bima", Phone: "+62 812-5550-0302"},
					{ID: "6281255500303@s.whatsapp.net", Name: "+62 812-5550-0303", Phone: "+62 812-5550-0303"},
				},
				Created: time.Date(2024, 8, 2, 8, 28, 0, 0, time.Local), CreatedBy: "you",
			},
			"nova@lid": {
				ID: "nova@lid", Name: "Nova", Phone: "+62 812-5550-0199",
				Business: &model.Business{
					Name: "Nova", Category: "Other business",
					Description: "This bot is free to use, however you like. Join the community below for news and updates.\n\nPrivate chats aren't answered.",
					Email:       "nova@example.com",
					Websites:    []string{"https://chat.whatsapp.com/ExampleInviteCode"},
					Hours: []model.BusinessHours{
						{Day: time.Sunday, Mode: "open_24h"}, {Day: time.Monday, Mode: "open_24h"},
						{Day: time.Tuesday, Mode: "open_24h"}, {Day: time.Wednesday, Mode: "open_24h"},
						{Day: time.Thursday, Mode: "open_24h"}, {Day: time.Friday, Mode: "open_24h"},
						{Day: time.Saturday, Mode: "open_24h"},
					},
				},
				Common: []model.CommonGroup{
					{ID: "bookclub@g.us", Name: "Book Club", Members: "Dimas, Rio, luna°~~, Mei, Sinta, Nova, You"},
					{ID: "lounge@g.us", Name: "Lounge", Community: "Nova Bot", CommunityID: "novabot@g.us", Members: "Ari, Bayu, Orbit, Fajri, Kai, Nova, You"},
					{ID: "botsonly@g.us", Name: "Bots Only", Community: "Anime Watch Party", CommunityID: "anime@g.us", Members: "Nova, +62 812-5550-0141, +62 812-5550-0187, You"},
					{ID: "study@g.us", Name: "Study Group 5", Members: "Nova, Leo, Yusuf, +62 812-5550-0163, You"},
					{ID: "botlab@g.us", Name: "Bot Playground", Members: "Dimas, Nova, You"},
				},
			},
		},
	}
}

// PostServerID numbers the demo's channel posts by their place in the
// channel, from 1.
func (b *Backend) PostServerID(chat, id string) int {
	for i, m := range b.msgs[chat] {
		if m.ID == id {
			return i + 1
		}
	}
	return 0
}
