// Package auto sends messages for you: while you're away (/afk), a reply
// to whoever messages or mentions you. It wraps the Backend, so it sees
// every event and every message you send, and keeps its state in the
// backend's prefs: it goes on with the window closed, and after a restart.
//
// Scheduled messages are WhatsApp's own now (Backend.Schedule): its
// server holds them. The ones an earlier version queued here (/schedule)
// go to WhatsApp once online, when their time is far enough off for it,
// and the others are sent from here when due, as they were.
//
// In ghost mode (model.PrefGhost) it refuses everything you'd send
// yourself, with a notice: messages, reactions, votes, edits, deleting or
// pinning for everyone and status updates. What it sends for you still
// goes, since it sends through the backend it wraps.
//
// Like the Backend, it's used from the UI goroutine only; its timer just
// pokes the backend's notify function, and the work happens in Poll.
package auto

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Pref keys for the state it keeps. PrefAway is the AFK state (Away) as
// JSON, "" when you're not away.
const (
	prefJobs = "auto_scheduled"
	PrefAway = "auto_away"
)

// Job is a message an earlier version scheduled here.
type Job struct {
	ID   string    `json:"id"`
	Chat string    `json:"chat"`
	At   time.Time `json:"at"`
	// Text is the message as sent, with mentions as "@<user>", and Shown
	// as you typed it ("@Budi"), for listing it.
	Text          string   `json:"text"`
	Shown         string   `json:"shown,omitempty"`
	Mentions      []string `json:"mentions,omitempty"`
	MentionAll    bool     `json:"all,omitempty"`
	MentionAdmins bool     `json:"admins,omitempty"`
	// MentionChat is the name of a custom mention (model.Draft.MentionChat).
	MentionChat string `json:"named,omitempty"`
	// GroupNames are further custom mentions (model.Draft.GroupNames).
	GroupNames []string `json:"names,omitempty"`
	// Reply is the ID of the message it replies to, or "".
	Reply string `json:"reply,omitempty"`
}

// Away is the AFK state.
type Away struct {
	Reason string    `json:"reason,omitempty"`
	Since  time.Time `json:"since"`
	// Told lists who got the reply, as "chat|sender": each once.
	Told []string `json:"told,omitempty"`
}

// Backend is a model.Backend that also sends scheduled messages and AFK
// replies.
type Backend struct {
	model.Backend
	now    func() time.Time
	jobs   []Job // by At
	away   *Away
	meID   string
	online bool
	// ours are the IDs of the messages it sent: they don't end AFK.
	ours map[string]bool
	// groups caches which chats are groups (see isGroup).
	groups map[string]bool
	out    []model.Event // for the next Poll
	notify func()
	timer  *time.Timer
	ghost  bool
	quiet  bool // see Quietly
	follow bool // see Follow
}

// Wrap returns b with scheduled messages and AFK, reading the time from
// now.
func Wrap(b model.Backend, now func() time.Time) *Backend {
	a := &Backend{Backend: b, now: now, ours: map[string]bool{}, groups: map[string]bool{},
		ghost: b.Pref(model.PrefGhost) == "on"}
	if s := b.Pref(prefJobs); s != "" {
		json.Unmarshal([]byte(s), &a.jobs)
	}
	a.away = parseAway(b.Pref(PrefAway))
	return a
}

func parseAway(s string) *Away {
	var w Away
	if s == "" || json.Unmarshal([]byte(s), &w) != nil {
		return nil
	}
	return &w
}

// Follow returns b as Wrap does, for an account that runs on another
// computer (remote/client), where a Backend of Wrap's does the work: this
// one answers nobody, sends nothing when due and refuses nothing. It only
// says what that one is at, which b keeps in the same prefs, and turns it
// on and off through them.
func Follow(b model.Backend, now func() time.Time) *Backend {
	return &Backend{Backend: b, now: now, ours: map[string]bool{}, groups: map[string]bool{}, follow: true}
}

// Start starts the backend.
func (a *Backend) Start(notify func()) {
	a.notify = notify
	a.Backend.Start(notify)
	a.arm()
}

// Close stops the backend.
func (a *Backend) Close() {
	if a.timer != nil {
		a.timer.Stop()
	}
	a.Backend.Close()
}

// Poll returns the backend's events, plus the messages it sent and its
// notices.
func (a *Backend) Poll() []model.Event {
	evs := a.Backend.Poll()
	if a.follow {
		return evs
	}
	for _, ev := range evs {
		switch e := ev.(type) {
		case model.ConnEvent:
			if e.MeID != "" {
				a.meID = e.MeID
			}
			a.online = e.State == model.StateOnline
		case model.ChatsEvent:
			for _, c := range e.Chats {
				a.groups[c.ID] = c.IsGroup
			}
		case model.ChatEvent:
			a.groups[e.Chat.ID] = e.Chat.IsGroup
		case model.MessageEvent:
			a.seen(e)
		}
	}
	a.migrate()
	a.sendDue()
	if len(a.out) > 0 {
		evs = append(evs, a.out...)
		a.out = nil
	}
	return evs
}

// Next is when the next scheduled message is due, or zero without one.
// An account checked in the background is checked then too.
func (a *Backend) Next() time.Time {
	if len(a.jobs) == 0 {
		return time.Time{}
	}
	return a.jobs[0].At
}

// SetBackground passes on to the backend it wraps, if that one can run
// in the background (model.Backgrounder).
func (a *Backend) SetBackground(on bool) {
	if b, ok := a.Backend.(model.Backgrounder); ok {
		b.SetBackground(on)
	}
}

// PairPhone passes on to the backend it wraps (model.PhonePairer).
func (a *Backend) PairPhone(phone string) (string, error) {
	if b, ok := a.Backend.(model.PhonePairer); ok {
		return b.PairPhone(phone)
	}
	return "", errors.New("this backend can't link with a phone number")
}

// KeepPrefs passes on to the backend it wraps (model.PrefKeeper).
func (a *Backend) KeepPrefs(keys []string) {
	if b, ok := a.Backend.(model.PrefKeeper); ok {
		b.KeepPrefs(keys)
	}
}

// lateBy is how late a scheduled message may still go: past it (the app
// was closed or offline), it's dropped with a notice instead.
const lateBy = 5 * time.Minute

// migrate hands WhatsApp the queued jobs it can hold, once online.
func (a *Backend) migrate() {
	if !a.online || len(a.jobs) == 0 {
		return
	}
	now := a.now()
	kept := a.jobs[:0:0]
	for _, j := range a.jobs {
		if j.At.Sub(now.Truncate(time.Minute)) < model.ScheduleMin || j.At.Sub(now) > model.ScheduleMax {
			kept = append(kept, j)
			continue
		}
		d := model.Draft{Text: j.Text, Mentions: j.Mentions, MentionAll: j.MentionAll, MentionAdmins: j.MentionAdmins,
			MentionChat: j.MentionChat, GroupNames: j.GroupNames}
		if j.Reply != "" {
			d.Reply = &model.Message{ID: j.Reply, ChatID: j.Chat}
			if ms := a.Backend.MessagesFrom(j.Chat, j.Reply, 1); len(ms) > 0 && ms[0].ID == j.Reply {
				d.Reply = ms[0]
			}
		}
		if err := a.Backend.Schedule(j.Chat, d, j.Shown, j.At); err != nil {
			kept = append(kept, j) // sent from here when due
		}
	}
	if len(kept) != len(a.jobs) {
		a.jobs = kept
		a.saveJobs()
		a.arm()
	}
}

// sendDue sends the jobs whose time has come, once online, and drops the
// ones too late to send.
func (a *Backend) sendDue() {
	if !a.online {
		return
	}
	now := a.now()
	n := 0
	for n < len(a.jobs) && !a.jobs[n].At.After(now) {
		n++
	}
	if n == 0 {
		return
	}
	due := a.jobs[:n:n]
	a.jobs = append([]Job(nil), a.jobs[n:]...)
	a.saveJobs()
	for _, j := range due {
		if now.Sub(j.At) > lateBy {
			a.out = append(a.out, model.NoticeEvent{Text: MissedText(j, now)})
			continue
		}
		if m := a.send(j); m != nil {
			a.out = append(a.out, model.MessageEvent{Msg: m})
		}
	}
	a.arm()
}

func (a *Backend) send(j Job) *model.Message {
	d := model.Draft{Text: j.Text, Mentions: j.Mentions, MentionAll: j.MentionAll, MentionAdmins: j.MentionAdmins, MentionChat: j.MentionChat, GroupNames: j.GroupNames}
	if j.Reply != "" {
		if ms := a.Backend.MessagesFrom(j.Chat, j.Reply, 1); len(ms) > 0 && ms[0].ID == j.Reply {
			d.Reply = ms[0]
		}
	}
	m := a.Backend.Send(j.Chat, d)
	if m != nil {
		a.ours[m.ID] = true
	}
	return m
}

// MissedText says that j wasn't sent because it was too late.
func MissedText(j Job, now time.Time) string {
	text := []rune(j.Shown)
	if len(text) == 0 {
		text = []rune(j.Text)
	}
	if len(text) > 40 {
		text = append(text[:39], '…')
	}
	at := j.At.In(now.Location())
	when := daytime.Format(at)
	if y, m, d := at.Date(); y != now.Year() || m != now.Month() || d != now.Day() {
		when = at.Format("Mon 2 Jan " + daytime.Layout())
	}
	return "Not sent, the app was closed or offline at " + when + ": \"" + string(text) + "\""
}

// arm sets the timer for the next job. It wakes at least hourly, in case
// the clock jumped (the computer slept).
func (a *Backend) arm() {
	if a.notify == nil {
		return
	}
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	if len(a.jobs) == 0 {
		return
	}
	d := min(max(a.jobs[0].At.Sub(a.now()), 0), time.Hour)
	a.timer = time.AfterFunc(d, a.notify)
}

func (a *Backend) saveJobs() {
	if len(a.jobs) == 0 {
		a.Backend.SetPref(prefJobs, "")
		return
	}
	if b, err := json.Marshal(a.jobs); err == nil {
		a.Backend.SetPref(prefJobs, string(b))
	}
}

// Away returns the AFK state, or nil when you're not away.
func (a *Backend) Away() *Away {
	if a.follow {
		return parseAway(a.Backend.Pref(PrefAway))
	}
	return a.away
}

// SetAway marks you away for reason, from now on, until you send a
// message.
func (a *Backend) SetAway(reason string) {
	a.away = &Away{Reason: reason, Since: a.now()}
	a.saveAway()
}

// Back ends AFK, and returns how many got the reply.
func (a *Backend) Back() int {
	w := a.Away()
	if w == nil {
		return 0
	}
	n := len(w.Told)
	a.away = nil
	a.saveAway()
	return n
}

func (a *Backend) saveAway() {
	if a.away == nil {
		a.Backend.SetPref(PrefAway, "")
		return
	}
	if b, err := json.Marshal(a.away); err == nil {
		a.Backend.SetPref(PrefAway, string(b))
	}
}

// seen looks at a message coming in or going out.
func (a *Backend) seen(e model.MessageEvent) {
	w, m := a.away, e.Msg
	if w == nil || m == nil || m.Time.Before(w.Since) {
		return
	}
	if m.FromMe {
		if !a.ours[m.ID] {
			a.cameBack() // sent from another device
		}
		return
	}
	if !e.New || !a.answers(m) {
		return
	}
	who := m.SenderID
	if who == "" {
		who = m.Sender
	}
	key := m.ChatID + "|" + who
	for _, k := range w.Told {
		if k == key {
			return
		}
	}
	w.Told = append(w.Told, key)
	a.saveAway()
	if r := a.Backend.Send(m.ChatID, model.Draft{Text: AwayText(w, a.now()), Reply: m}); r != nil {
		a.ours[r.ID] = true
		a.out = append(a.out, model.MessageEvent{Msg: r})
	}
}

// answers reports whether m gets the AFK reply: a message to you, or one
// in a group that mentions you by name (not @all, nor a reply to you).
// Channels, status and broadcasts don't.
func (a *Backend) answers(m *model.Message) bool {
	id := m.ChatID
	switch {
	case strings.HasSuffix(id, "@newsletter"), strings.HasSuffix(id, "@broadcast"):
		return false
	case a.isGroup(id):
		return mentionsMe(m.Text)
	}
	return true
}

// mentionsMe reports whether text, as a backend resolved it, mentions you:
// a mention marked model.MentionNotifies that isn't "@all".
func mentionsMe(text string) bool {
	mark := string(model.MentionNotifies)
	for {
		i := strings.Index(text, mark)
		if i < 0 {
			return false
		}
		text = text[i+len(mark):]
		if !strings.HasPrefix(text, "@all\u2069") {
			return true
		}
	}
}

// isGroup reports whether chat id is a group, asking the backend about
// chats it hasn't heard of.
func (a *Backend) isGroup(id string) bool {
	if strings.HasSuffix(id, "@g.us") {
		return true
	}
	g, ok := a.groups[id]
	if !ok {
		for _, c := range a.Backend.Chats() {
			a.groups[c.ID] = c.IsGroup
		}
		g = a.groups[id]
		a.groups[id] = g
	}
	return g
}

// AwayText is the AFK reply.
func AwayText(w *Away, now time.Time) string {
	title, since := awayLines(w, now)
	return "💤 *AFK*" + title + "\n_" + since + "_"
}

// AwayPlain is the AFK reply without its formatting, as notes show it.
func AwayPlain(w *Away, now time.Time) string {
	title, since := awayLines(w, now)
	return "💤 AFK" + title + "\n" + since
}

func awayLines(w *Away, now time.Time) (reason, since string) {
	if w.Reason != "" {
		reason = ": " + w.Reason
	}
	t := w.Since.In(now.Location())
	layout := "15:04"
	switch y, m, d := t.Date(); {
	case y != now.Year():
		layout = "2 Jan 2006 15:04"
	case m != now.Month() || d != now.Day():
		layout = "Mon 2 Jan 15:04"
	}
	return reason, "Away since " + t.Format(layout)
}

// cameBack ends AFK because you sent a message, with a notice saying so.
func (a *Backend) cameBack() {
	a.out = append(a.out, model.NoticeEvent{Text: BackText(a.Back())})
}

// BackText says you're no longer AFK, and how many got the reply.
func BackText(told int) string {
	switch told {
	case 0:
		return "Welcome back! You're no longer AFK."
	case 1:
		return "Welcome back! The AFK reply went to 1 person."
	}
	return "Welcome back! The AFK reply went to " + strconv.Itoa(told) + " people."
}

// Quietly runs f, which sends for you as a bot does (package bot): that
// doesn't end AFK, and ghost mode refuses it without a notice.
func (a *Backend) Quietly(f func()) {
	defer func(q bool) { a.quiet = q }(a.quiet)
	a.quiet = true
	f()
}

// Ours marks a message sent for you, so its event doesn't end AFK.
func (a *Backend) Ours(id string) { a.ours[id] = true }

// sent ends AFK when you send something yourself.
func (a *Backend) sent() {
	if a.away != nil && !a.quiet && !a.follow {
		a.cameBack()
		if a.notify != nil {
			a.notify() // the notice shows on the next Poll
		}
	}
}

// Ghost reports whether ghost mode is on.
func (a *Backend) Ghost() bool {
	if a.follow {
		return a.Backend.Pref(model.PrefGhost) == "on"
	}
	return a.ghost
}

// SetPref keeps a pref, and notices ghost mode and AFK turning on or off
// that way, as from another computer (Follow).
func (a *Backend) SetPref(key, value string) {
	a.Backend.SetPref(key, value)
	if a.follow {
		return // read from the pref each time: it may change on the other computer
	}
	switch key {
	case model.PrefGhost:
		a.ghost = value == "on"
	case PrefAway:
		a.away = parseAway(value)
	}
}

// GhostText is the notice of something refused in ghost mode.
const GhostText = "Ghost mode is on. Turn it off to send messages."

// refused reports whether ghost mode refuses what you're sending, and
// says so.
func (a *Backend) refused() bool {
	if !a.ghost {
		return false
	}
	if a.quiet {
		return true
	}
	a.out = append(a.out, model.NoticeEvent{Text: GhostText})
	if a.notify != nil {
		a.notify() // the notice shows on the next Poll
	}
	return true
}

// The ways you send a message, which end AFK, and which ghost mode
// refuses.

func (a *Backend) Send(chatID string, d model.Draft) *model.Message {
	if a.refused() {
		return nil
	}
	a.sent()
	return a.Backend.Send(chatID, d)
}

// Schedule refuses in ghost mode, like a message sent now.
func (a *Backend) Schedule(chatID string, d model.Draft, shown string, at time.Time) error {
	if a.ghost {
		return errors.New(GhostText)
	}
	return a.Backend.Schedule(chatID, d, shown, at)
}

// ScheduleFile refuses in ghost mode, like Schedule.
func (a *Backend) ScheduleFile(chatID string, f model.Attachment, d model.Draft, shown string, at time.Time) error {
	if a.ghost {
		return errors.New(GhostText)
	}
	return a.Backend.ScheduleFile(chatID, f, d, shown, at)
}

func (a *Backend) SendSnippet(chatID string, id int64, reply *model.Message, vars map[string]string) (*model.Message, error) {
	if a.refused() {
		return nil, errors.New(GhostText)
	}
	m, err := a.Backend.SendSnippet(chatID, id, reply, vars)
	if err == nil && m != nil {
		a.sent()
	}
	return m, err
}

func (a *Backend) SendPayload(chatID, payload string, o model.PayloadOptions) (*model.Message, bool, error) {
	if a.refused() {
		return nil, false, errors.New(GhostText)
	}
	m, shown, err := a.Backend.SendPayload(chatID, payload, o)
	if err == nil && shown {
		a.sent()
	}
	return m, shown, err
}

func (a *Backend) SendFile(chatID string, at model.Attachment, d model.Draft) *model.Message {
	if a.refused() {
		return nil
	}
	a.sent()
	return a.Backend.SendFile(chatID, at, d)
}

func (a *Backend) NewAlbum(chatID string, photos, videos int) string {
	if a.ghost {
		return "" // each picture is refused
	}
	return a.Backend.NewAlbum(chatID, photos, videos)
}

func (a *Backend) SendSticker(chatID string, sticker, reply *model.Message) {
	if a.refused() {
		return
	}
	a.sent()
	a.Backend.SendSticker(chatID, sticker, reply)
}

func (a *Backend) SendNewSticker(chatID string, webp []byte, sound *model.StickerSound, reply *model.Message) *model.Message {
	if a.refused() {
		return nil
	}
	a.sent()
	return a.Backend.SendNewSticker(chatID, webp, sound, reply)
}

func (a *Backend) SendContacts(chatID string, contactIDs []string) *model.Message {
	if a.refused() {
		return nil
	}
	a.sent()
	return a.Backend.SendContacts(chatID, contactIDs)
}

func (a *Backend) SendInteractive(chatID string, d model.InteractiveDraft) *model.Message {
	if a.refused() {
		return nil
	}
	a.sent()
	return a.Backend.SendInteractive(chatID, d)
}

func (a *Backend) SendPoll(chatID string, p model.Poll) *model.Message {
	if a.refused() {
		return nil
	}
	a.sent()
	return a.Backend.SendPoll(chatID, p)
}

func (a *Backend) SendEvent(chatID string, e model.NewEvent) *model.Message {
	if a.refused() {
		return nil
	}
	a.sent()
	return a.Backend.SendEvent(chatID, e)
}

func (a *Backend) Forward(msgs []*model.Message, chatIDs []string) {
	if a.refused() {
		return
	}
	a.sent()
	a.Backend.Forward(msgs, chatIDs)
}

func (a *Backend) PressButton(m *model.Message, i int, row string) *model.Message {
	if a.refused() {
		return nil
	}
	return a.Backend.PressButton(m, i, row)
}

// What else others would see, which ghost mode refuses too.

func (a *Backend) React(m *model.Message, emoji string) {
	if !a.refused() {
		a.Backend.React(m, emoji)
	}
}

func (a *Backend) ReactSticker(m *model.Message, sticker *model.Message) {
	if !a.refused() {
		a.Backend.ReactSticker(m, sticker)
	}
}

func (a *Backend) TakeBackSticker(m *model.Message, id string) {
	if !a.refused() {
		a.Backend.TakeBackSticker(m, id)
	}
}

func (a *Backend) VotePoll(m *model.Message, options []int) {
	if !a.refused() {
		a.Backend.VotePoll(m, options)
	}
}

func (a *Backend) Edit(m *model.Message, d model.Draft) {
	if !a.refused() {
		a.Backend.Edit(m, d)
	}
}

// Delete deletes for you in ghost mode too; only for everyone is refused.
func (a *Backend) Delete(m *model.Message, forEveryone bool) {
	if !forEveryone || !a.refused() {
		a.Backend.Delete(m, forEveryone)
	}
}

func (a *Backend) PinMessage(m *model.Message, d time.Duration) {
	if !a.refused() {
		a.Backend.PinMessage(m, d)
	}
}

func (a *Backend) SendReply(m *model.Message, text string) {
	if !a.refused() {
		a.Backend.SendReply(m, text)
	}
}

func (a *Backend) DeleteReply(m *model.Message, r model.Reply) {
	if !a.refused() {
		a.Backend.DeleteReply(m, r)
	}
}

func (a *Backend) KeepInChat(m *model.Message, keep bool) {
	if !a.refused() {
		a.Backend.KeepInChat(m, keep)
	}
}

func (a *Backend) PostStatus(p model.StatusPost) {
	if !a.refused() {
		a.Backend.PostStatus(p)
	}
}
