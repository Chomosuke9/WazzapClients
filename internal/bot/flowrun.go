package bot

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/usercmd"
)

// Flows (flow.go) as they run: many at once, one for each time a start
// fits. One that waits, for an answer, a button or a time, is kept in the
// account's preferences, so it goes on after a restart.

const (
	prefWaits  = "bot_waits" // the runs that wait: their numbers, each kept as prefWait and its own
	prefWait   = "bot_wait:"
	prefClocks = "bot_clocks" // when each At a time last ran, or was first seen

	// pressable is how long a message's buttons lead on.
	pressable = 24 * time.Hour
	// breath is how many blocks run in a row before the app gets a turn, and
	// long how many until the log says that nobody was waited for: a flow may
	// go around for good, and the window mustn't stand still for it.
	breath = 50
	long   = 1000
	// lateClock is how late an At a time may still run, when the app was
	// closed at its time.
	lateClock = 10 * time.Minute
	// maxWeb is how much of a page is read, and webTime how long it may take.
	maxWeb  = 256 << 20
	webTime = 2 * time.Minute
)

// asked is what a run waits for.
type asked string

const (
	forAnswer asked = "answer" // to an Ask and wait
	forPress  asked = "press"  // of a button, a list's row, or a location
	forTime   asked = "time"
)

// said is a message a run is about, as it's kept.
type said struct {
	ID       string    `json:"id"`
	Chat     string    `json:"chat,omitempty"` // where it is, "" for the run's chat
	Sender   string    `json:"sender,omitempty"`
	SenderID string    `json:"senderId,omitempty"`
	FromMe   bool      `json:"fromMe,omitempty"`
	Text     string    `json:"text,omitempty"`
	Time     time.Time `json:"time"`
}

// flowRun is a flow running, from a start on.
type flowRun struct {
	b *Backend

	Flow string `json:"flow"`
	At   int    `json:"at"` // the block it's at
	Chat string `json:"chat"`
	// Who it's about, "" when nobody is (an At a time): anyone may answer
	// then. "me" is you.
	Who   string            `json:"who,omitempty"`
	Said  *said             `json:"said,omitempty"`
	Vars  map[string]string `json:"vars"`
	Turns map[int]int       `json:"turns,omitempty"`

	For     asked            `json:"for,omitempty"`
	Until   time.Time        `json:"until,omitzero"`
	Sent    string           `json:"sent,omitempty"` // the message with the buttons
	Answers []model.IxAnswer `json:"answers,omitempty"`
	Pressed bool             `json:"pressed,omitempty"`
	Tries   int              `json:"tries,omitempty"`

	m      *model.Message // Said, whole when it's still there
	steps  int            // blocks run since it last waited
	edited bool           // stopped, as the flow was saved anew
	slot   int            // its number in the preferences, 0 until it's kept
	dirty  bool           // it changed since
}

// memory is what a flow's values are kept in (its folder's values.json).
type memory struct {
	All    map[string]string            `json:"all,omitempty"`
	Person map[string]map[string]string `json:"person,omitempty"`
	Chat   map[string]map[string]string `json:"chat,omitempty"`
	dirty  bool
}

// flows is what the running flows share.
type flows struct {
	waits   []*flowRun
	parked  []*flowRun // waiting for the web, code or a group, in memory only
	mem     map[string]*memory
	clocks  map[string]int64
	slots   map[int]*flowRun // the waits as they're kept, by number; nil for a free one
	dirty   bool             // waits are to be kept
	timer   *time.Timer
	timerAt time.Time
}

// loadFlows reads what waited when the app closed.
func (b *Backend) loadFlows() {
	b.flows.mem, b.flows.clocks, b.flows.slots = map[string]*memory{}, map[string]int64{}, map[int]*flowRun{}
	_ = json.Unmarshal([]byte(b.Pref(prefClocks)), &b.flows.clocks)
	if b.flows.clocks == nil {
		b.flows.clocks = map[string]int64{}
	}
	var slots []int
	var waits []*flowRun
	kept := []byte(b.Pref(prefWaits))
	if json.Unmarshal(kept, &slots) != nil {
		slots = nil
		_ = json.Unmarshal(kept, &waits) // they used to be kept together
		b.flows.dirty = len(waits) > 0
	}
	for _, n := range slots {
		for i := len(b.flows.slots) + 1; i <= n; i++ {
			b.flows.slots[i] = nil // so the numbers have no gaps
		}
	}
	for _, n := range slots {
		r := &flowRun{}
		if n < 1 || json.Unmarshal([]byte(b.Pref(prefWait+strconv.Itoa(n))), r) != nil {
			b.flows.dirty = true
			continue
		}
		r.slot, b.flows.slots[n] = n, r
		waits = append(waits, r)
	}
	for _, r := range waits {
		x := b.Find(r.Flow)
		if x == nil || x.Flow == nil || x.Flow.Block(r.At) == nil {
			b.flows.dirty = true
			continue
		}
		r.b = b
		if r.Vars == nil {
			r.Vars = map[string]string{}
		}
		if r.Turns == nil {
			r.Turns = map[int]int{}
		}
		if s := r.Said; s != nil {
			r.m = &model.Message{ID: s.ID, ChatID: cmp.Or(s.Chat, r.Chat), Sender: s.Sender, SenderID: s.SenderID, FromMe: s.FromMe, Text: s.Text, Time: s.Time}
		}
		b.flows.waits = append(b.flows.waits, r)
	}
}

// keepFlows writes down what changed, once for all that a Poll did.
func (b *Backend) keepFlows() {
	if b.flows.dirty {
		b.flows.dirty = false
		b.keepWaits()
	}
	for id, m := range b.flows.mem {
		if !m.dirty {
			continue
		}
		m.dirty = false
		s, _ := json.Marshal(m)
		dir, err := b.Folder(id)
		if err == nil {
			file := filepath.Join(dir, "values.json")
			if err = os.WriteFile(file+".new", s, 0o600); err == nil {
				err = os.Rename(file+".new", file)
			}
		}
		if err != nil {
			b.say(id, "What it remembers wasn't saved: "+err.Error(), true)
		}
	}
}

// keepWaits writes down the runs that wait. Each has a preference of its
// own, so only those that changed are written, however many wait; the number
// of one that's gone is used again.
func (b *Backend) keepWaits() {
	f := &b.flows
	here := make(map[*flowRun]bool, len(f.waits))
	for _, r := range f.waits {
		here[r] = true
	}
	var free []int
	changed := false
	for n, r := range f.slots {
		if r != nil && !here[r] {
			b.SetPref(prefWait+strconv.Itoa(n), "")
			f.slots[n], r.slot, changed = nil, 0, true
		}
		if f.slots[n] == nil {
			free = append(free, n)
		}
	}
	slots := make([]int, 0, len(f.waits))
	for _, r := range f.waits {
		if r.slot == 0 {
			r.slot = len(f.slots) + 1
			if n := len(free); n > 0 {
				r.slot, free = free[n-1], free[:n-1]
			}
			f.slots[r.slot], r.dirty, changed = r, true, true
		}
		if r.dirty {
			r.dirty = false
			s, _ := json.Marshal(r)
			b.SetPref(prefWait+strconv.Itoa(r.slot), string(s))
		}
		slots = append(slots, r.slot)
	}
	if !changed {
		return
	}
	s := []byte(nil)
	if len(slots) > 0 {
		s, _ = json.Marshal(slots)
	}
	b.SetPref(prefWaits, string(s))
}

// memory is what a flow remembers.
func (b *Backend) memory(id string) *memory {
	m := b.flows.mem[id]
	if m == nil {
		m = &memory{}
		if s, err := os.ReadFile(filepath.Join(b.folder(id), "values.json")); err == nil {
			_ = json.Unmarshal(s, m)
		}
		if m.All == nil {
			m.All = map[string]string{}
		}
		if m.Person == nil {
			m.Person = map[string]map[string]string{}
		}
		if m.Chat == nil {
			m.Chat = map[string]map[string]string{}
		}
		b.flows.mem[id] = m
	}
	return m
}

// recall adds to a run's values those the flow remembers: the bot's own, the
// chat's, then the person's.
func (r *flowRun) recall() {
	m := r.b.memory(r.Flow)
	maps.Copy(r.Vars, m.All)
	maps.Copy(r.Vars, m.Chat[r.Chat])
	maps.Copy(r.Vars, m.Person[r.Who])
}

// remember keeps a value a Set a value set.
func (r *flowRun) remember(b *Block) error {
	if b.Keep == KeepNow {
		return nil
	}
	m, k := r.b.memory(r.Flow), b.Saves()
	of := func(all map[string]map[string]string, id string) {
		if all[id] == nil {
			all[id] = map[string]string{}
		}
		all[id][k] = r.Vars[k]
	}
	m.dirty = true
	switch {
	case b.Keep == KeepAll:
		m.All[k] = r.Vars[k]
	case b.Keep == KeepChat:
		of(m.Chat, r.Chat)
	case r.Who == "":
		return errors.New("there's no person here to remember it for")
	default:
		of(m.Person, r.Who)
	}
	return nil
}

// dropRuns forgets the runs of a flow that was changed or removed.
func (b *Backend) dropRuns(id string) {
	for _, l := range [][]*flowRun{b.flows.waits, b.flows.parked} {
		for _, r := range l {
			r.edited = r.edited || r.Flow == id
		}
	}
	is := func(r *flowRun) bool { return r.Flow == id }
	n := len(b.flows.waits)
	b.flows.waits = slices.DeleteFunc(b.flows.waits, is)
	b.flows.parked = slices.DeleteFunc(b.flows.parked, is)
	b.flows.dirty = b.flows.dirty || n != len(b.flows.waits)
}

// dropClocks forgets when a flow's times last came, so one that runs once
// runs again.
func (b *Backend) dropClocks(id string) {
	n := len(b.flows.clocks)
	maps.DeleteFunc(b.flows.clocks, func(k string, _ int64) bool { return strings.HasPrefix(k, id+":") })
	if n != len(b.flows.clocks) {
		b.keepClocks()
	}
}

func (b *Backend) keepClocks() {
	s, _ := json.Marshal(b.flows.clocks)
	b.SetPref(prefClocks, string(s))
}

// who is who wrote a message, as runs name them.
func (b *Backend) who(m *model.Message) string {
	if m.FromMe {
		return "me"
	}
	return b.sender(m)
}

// begin runs a flow from one of its starts.
func (b *Backend) begin(x *Bot, start *Block, r *flowRun, about string) {
	if !b.mayRun(x.ID, r.Chat, start.Cooldown) {
		return
	}
	name, _ := b.chatOf(r.Chat)
	b.say(x.ID, about+" in "+name, false)
	r.b, r.Flow, r.Turns = b, x.ID, map[int]int{}
	r.recall()
	// What it asked them before is over.
	b.flows.waits = slices.DeleteFunc(b.flows.waits, func(o *flowRun) bool {
		old := o.For == forAnswer && o.Flow == r.Flow && o.Chat == r.Chat && o.Who == r.Who
		b.flows.dirty = b.flows.dirty || old
		return old
	})
	r.At = start.ID
	b.post(func() { r.follow(0) })
}

// flowsHear gives a message to the flows' starts.
func (b *Backend) flowsHear(x *Bot, m *model.Message) {
	_, group := b.chatOf(m.ChatID)
	for i := range x.Flow.Blocks {
		s := &x.Flow.Blocks[i]
		if s.Kind != OnMessage || s.Missing() != "" || x.Flow.Next(s.ID, 0) == nil || s.ForMe && !m.ForMe("") {
			continue
		}
		if s.Rule().skips(m, group) {
			continue
		}
		hit := s.Rule().Matches(usercmd.PlainText(m))
		if hit == nil {
			continue
		}
		b.begin(x, s, &flowRun{Chat: m.ChatID, Who: b.who(m), m: m, Vars: hit.Values(b.sample(m, b.now()))},
			"Ran for “"+cut(usercmd.PlainText(m))+"”")
		return // the first that fits
	}
}

// eachStart runs f for the starts of a kind, of the flows that are on.
func (b *Backend) eachStart(k BlockKind, f func(x *Bot, s *Block)) {
	if !b.on || b.closed || b.Backend.Ghost() {
		return
	}
	for _, x := range b.bots {
		if !x.On || x.Flow == nil {
			continue
		}
		for i := range x.Flow.Blocks {
			if s := &x.Flow.Blocks[i]; s.Kind == k && s.Missing() == "" && x.Flow.Next(s.ID, 0) != nil {
				f(x, s)
			}
		}
	}
}

// moved runs what starts when people join a group or leave it.
func (b *Backend) moved(m *model.Message) {
	k, what := OnJoin, " joined"
	if m.Moved.Left {
		k, what = OnLeave, " left"
	}
	if b.now().Sub(m.Time) > fresh || !m.Time.After(b.started.Add(-time.Second)) || !b.see(m.ID) {
		return
	}
	b.eachStart(k, func(x *Bot, s *Block) {
		if s.Admin && !b.admin(m.ChatID) {
			return
		}
		for i, id := range m.Moved.IDs {
			of := &model.Message{ChatID: m.ChatID, Sender: m.Moved.Names[i], SenderID: id, Time: m.Time}
			v := (&Hit{}).Values(b.sample(of, b.now()))
			b.begin(x, s, &flowRun{Chat: m.ChatID, Who: id, Vars: v}, m.Moved.Names[i]+what)
		}
	})
}

// admin reports whether you administer a group.
func (b *Backend) admin(chat string) bool {
	in := b.Info(chat)
	return in != nil && slices.ContainsFunc(in.Members, func(m model.Member) bool { return m.Me && m.Admin })
}

// reacted runs what starts when someone reacts to a message of yours.
func (b *Backend) reacted(e model.ReactionNoticeEvent) {
	if e.Status || e.Emoji == "" || e.Msg == nil || b.now().Sub(e.Time) > fresh {
		return
	}
	b.eachStart(OnReact, func(x *Bot, s *Block) {
		if want := strings.TrimSpace(s.Text); want != "" && !sameEmoji(want, e.Emoji) {
			return
		}
		who := ""
		name, group := b.chatOf(e.ChatID)
		if !group {
			who = e.ChatID
		}
		of := &model.Message{ChatID: e.ChatID, Sender: e.From, SenderID: who, Text: e.Msg.Text}
		v := (&Hit{}).Values(b.sample(of, b.now()))
		v["emoji"], v["name"] = e.Emoji, cmp.Or(v["name"], name)
		b.begin(x, s, &flowRun{Chat: e.ChatID, Who: who, m: e.Msg, Vars: v}, e.From+" reacted "+e.Emoji)
	})
}

// sameEmoji compares emojis without how they're to be drawn.
func sameEmoji(a, b string) bool {
	f := func(s string) string { return strings.ReplaceAll(s, "\ufe0f", "") }
	return f(a) == f(b)
}

// Times.

func clockKey(x *Bot, s *Block) string {
	return fmt.Sprintf("%s:%d:%s:%d:%d", x.ID, s.ID, strings.TrimSpace(s.Clock), s.Every, s.Day)
}

// clockNext is when an At a time runs next, zero for never.
func (b *Backend) clockNext(x *Bot, s *Block) time.Time {
	now, key := b.now(), clockKey(x, s)
	last, seen := b.flows.clocks[key]
	if !seen {
		b.flows.clocks[key] = now.Unix()
		b.keepClocks()
		last = now.Unix()
	}
	if last < 0 {
		return time.Time{} // it ran, and does so once
	}
	at := s.nextTime(time.Unix(last, 0).In(now.Location()))
	if !at.IsZero() && now.Sub(at) > lateClock {
		at = s.nextTime(now)
	}
	return at
}

// nextTime is when the first of the bots' times comes, zero for none.
func (b *Backend) nextTime() time.Time {
	var first time.Time
	sooner := func(t time.Time) {
		if !t.IsZero() && (first.IsZero() || t.Before(first)) {
			first = t
		}
	}
	if b.on && !b.Backend.Ghost() {
		for _, r := range b.flows.waits {
			sooner(r.Until)
		}
	}
	b.eachStart(OnClock, func(x *Bot, s *Block) { sooner(b.clockNext(x, s)) })
	return first
}

// Next is when this account has something to do by itself: as auto's, or a
// flow's time.
func (b *Backend) Next() time.Time {
	at, mine := b.Backend.Next(), b.nextTime()
	if at.IsZero() || !mine.IsZero() && mine.Before(at) {
		return mine
	}
	return at
}

// arm has the next time come, once connected. A timer stands still while the computer
// sleeps, so it looks at the clock every half minute.
func (b *Backend) arm() {
	if b.notify == nil || b.closed {
		return
	}
	var at time.Time
	if b.online { // what it sends goes out then
		at = b.nextTime()
	}
	if at.Equal(b.flows.timerAt) && b.flows.timer != nil {
		return
	}
	if b.flows.timer != nil {
		b.flows.timer.Stop()
		b.flows.timer = nil
	}
	b.flows.timerAt = at
	if at.IsZero() {
		return
	}
	now := b.now
	wait := func() time.Duration { return min(max(at.Sub(now()), time.Millisecond), 30*time.Second) }
	var t *time.Timer
	ready := make(chan struct{})
	t = time.AfterFunc(wait(), func() {
		<-ready
		if now().Before(at) {
			t.Reset(wait())
			return
		}
		b.post(func() {
			b.flows.timerAt = time.Time{}
			b.flows.timer = nil
			b.due()
		})
	})
	b.flows.timer = t
	close(ready)
}

// due runs what waited for a time that has come.
func (b *Backend) due() {
	now := b.now()
	var ready []*flowRun
	b.flows.waits = slices.DeleteFunc(b.flows.waits, func(r *flowRun) bool {
		if r.Until.After(now) {
			return false
		}
		ready = append(ready, r)
		return true
	})
	b.flows.dirty = b.flows.dirty || len(ready) > 0
	for _, r := range ready {
		x := b.Find(r.Flow)
		if x == nil || x.Flow == nil {
			continue
		}
		s := x.Flow.Block(r.At)
		switch {
		case s == nil:
		case r.For == forTime:
			b.Backend.ReportTyping("")
			r.resume(0)
		case r.For == forPress && (r.Pressed || s.Kind == DoButtons):
		default:
			r.resume(len(s.Paths()) - 1) // No answer
		}
	}
	b.eachStart(OnClock, func(x *Bot, s *Block) {
		at := b.clockNext(x, s)
		if at.IsZero() || at.After(now) {
			return
		}
		b.flows.clocks[clockKey(x, s)] = now.Unix()
		if s.Every == Once {
			b.flows.clocks[clockKey(x, s)] = -1
		}
		b.keepClocks()
		name, _ := b.chatOf(s.Chat)
		v := (&Hit{}).Values(Sample{Chat: name, Now: now, Me: b.me()})
		v["mention"] = ""
		b.begin(x, s, &flowRun{Chat: s.Chat, Vars: v}, "It's "+strings.TrimSpace(s.Clock)+",")
	})
}

func (b *Backend) me() string {
	if a := b.Account(); a != nil {
		return a.Name
	}
	return ""
}

// Answers.

// answered gives a message to the run that waits for it, and reports whether
// one did: it's no news to the others then.
func (b *Backend) answered(m *model.Message) bool {
	if len(b.flows.waits) == 0 || !b.on {
		return false
	}
	who, text := b.who(m), strings.TrimSpace(usercmd.PlainText(m))
	_, group := b.chatOf(m.ChatID)
	theirs := func(r *flowRun) bool {
		return r.Who == who || r.Who == "" && !m.FromMe && r.Chat == m.ChatID
	}
	id, read := "", false
	var form map[string][]string // the answers to a form
	var shared *flowRun          // waits for them too, from someone else in the group
	var asked *flowRun           // an Ask and wait they'd answer, if no form waits for them
	know := func() {
		if !read {
			id, form = b.pressed(m)
			read = true
		}
	}
	for i := len(b.flows.waits) - 1; i >= 0; i-- {
		r := b.flows.waits[i]
		x := b.Find(r.Flow)
		if x == nil || !x.On {
			continue
		}
		asks := slices.IndexFunc(r.Answers, isForm)
		// Phones send the answers to a group's form to its sender, in private.
		if r.Chat != m.ChatID && (r.For != forPress || asks < 0 || group) {
			continue
		}
		switch r.For {
		case forAnswer:
			if !theirs(r) {
				continue
			}
			if know(); form != nil {
				if asked == nil {
					asked = r
				}
				continue
			}
			r.answer(m, text)
			return true
		case forPress:
			quoted := m.Quote != nil && m.Quote.ID == r.Sent
			// In another chat only the quote says it's this form's: the answers
			// to one in private aren't for the group.
			if r.Chat != m.ChatID && !quoted {
				continue
			}
			if m.FromMe && r.Who != "me" || asks < 0 && !quoted && (!theirs(r) || r.Pressed) {
				continue
			}
			if quoted || asks >= 0 {
				know()
			}
			if asks >= 0 {
				switch {
				case form == nil:
				case quoted:
					r.press(m, asks, form)
					return true
				// WhatsApp Web doesn't quote the form it answers.
				case m.Quote != nil || !answersForm(r.Answers[asks].Form, form):
				case theirs(r):
					r.press(m, asks, form)
					return true
				case shared == nil && r.Chat == m.ChatID && len(form) > 0:
					shared = r
				}
				continue
			}
			if form != nil {
				continue
			}
			// The IDs a flow gives are the same in every message, so one counts
			// only for the message it's quoted from.
			own := ""
			if quoted {
				own = id
			}
			if port := Pressed(r.Answers, own, text, m.Media == model.MediaLocation); port >= 0 {
				r.press(m, port, nil)
				return true
			}
		}
	}
	if shared != nil {
		shared.press(m, slices.IndexFunc(shared.Answers, isForm), form)
		return true
	}
	if asked != nil {
		asked.answer(m, text)
		return true
	}
	return false
}

func isForm(a model.IxAnswer) bool { return a.Form != nil }

// answersForm reports whether answers are to these questions: one is, or
// there are none at all.
func answersForm(asked []model.IxQuestion, answers map[string][]string) bool {
	return len(answers) == 0 || slices.ContainsFunc(asked, func(q model.IxQuestion) bool { return answers[q.ID] != nil })
}

// Pressed is which answer to an interactive message a message is, by its ID
// or what it says, -1 for none. place is set for a location. Nothing written
// answers a form.
func Pressed(answers []model.IxAnswer, id, text string, place bool) int {
	if place {
		return slices.IndexFunc(answers, func(a model.IxAnswer) bool { return a.Place })
	}
	if id != "" {
		if i := slices.IndexFunc(answers, func(a model.IxAnswer) bool { return a.ID == id }); i >= 0 {
			return i
		}
	}
	if text == "" {
		return -1
	}
	return slices.IndexFunc(answers, func(a model.IxAnswer) bool { return !a.Place && a.Form == nil && strings.EqualFold(a.Label, text) })
}

// pressed is the ID in the answer to a button or a list, "" for a message
// that was typed, or what the answer to a form says, nil for anything else.
func (b *Backend) pressed(m *model.Message) (id string, form map[string][]string) {
	s, err := b.MessagePayload(m.ChatID, m.ID)
	var v any
	if err != nil || json.Unmarshal([]byte(s), &v) != nil {
		return "", nil
	}
	if form = findForm(v); form != nil {
		return "", form
	}
	return findID(v), nil
}

// findForm is a form's answers in a message, nil when it's none.
func findForm(v any) map[string][]string {
	o, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	name, params := "", ""
	for k, x := range o {
		s, _ := x.(string)
		switch strings.ToLower(k) {
		case "name":
			name = s
		case "paramsjson":
			params = s
		case "contextinfo", "messagecontextinfo": // the message it answers
		default:
			if f := findForm(x); f != nil {
				return f
			}
		}
	}
	if name != "form_message" || params == "" {
		return nil
	}
	if f := model.FormAnswers(params); f != nil {
		return f
	}
	return map[string][]string{}
}

func findID(v any) string {
	o, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	for k, x := range o {
		switch strings.ToLower(k) {
		case "selectedbuttonid", "selectedid", "selectedrowid":
			if s, ok := x.(string); ok {
				return s
			}
		case "paramsjson":
			var p struct {
				ID string `json:"id"`
			}
			if s, ok := x.(string); ok && json.Unmarshal([]byte(s), &p) == nil && p.ID != "" {
				return p.ID
			}
		case "contextinfo", "messagecontextinfo": // the message it answers
		default:
			if s := findID(x); s != "" {
				return s
			}
		}
	}
	return ""
}

// about makes m the message the run is about from here on.
func (r *flowRun) about(m *model.Message) {
	v := (&Hit{}).Values(r.b.sample(m, r.b.now()))
	for _, k := range []string{"text", "name", "first", "sender", "mention"} {
		r.Vars[k] = v[k]
	}
	r.m, r.Said, r.steps = m, nil, 0
}

func (r *flowRun) answer(m *model.Message, text string) {
	b := r.b
	if !b.mayRun(r.Flow, "answer:"+r.Chat, 0) {
		return
	}
	s := b.Find(r.Flow).Flow.Block(r.At)
	r.about(m)
	if !s.Accepts(text) {
		if r.Tries++; r.Tries < MaxTries {
			if t := s.Wrong(r.Vars); t != "" {
				b.post(func() {
					if _, err := r.live(); err != nil {
						return
					}
					if err := r.text(r.Chat, t, nil); err != nil {
						b.say(r.Flow, err.Error(), true)
					}
				})
			}
			r.Until = b.now().Add(s.patience())
			r.dirty, b.flows.dirty = true, true
			return
		}
		r.unwait()
		b.post(func() { r.resume(1) })
		return
	}
	r.unwait()
	if k := s.Saves(); k != "" {
		r.Vars[k] = text
	}
	b.post(func() { r.resume(0) })
}

// press goes on along a button's path, or a form's, whose answers form has.
// The message stays there to press another.
func (r *flowRun) press(m *model.Message, port int, form map[string][]string) {
	b := r.b
	if !b.mayRun(r.Flow, "answer:"+r.Chat, 0) {
		return
	}
	r.Pressed, r.dirty, b.flows.dirty = true, true, true
	r.Until = b.now().Add(pressable)
	n := *r
	n.slot, n.dirty = 0, false
	n.Vars, n.Turns = maps.Clone(r.Vars), maps.Clone(r.Turns)
	n.For, n.Sent, n.Answers, n.Pressed, n.Until, n.Tries = "", "", nil, false, time.Time{}, 0
	n.about(m)
	// What's remembered may have changed since the message went, and it may be
	// someone else who presses.
	for k := range b.memory(r.Flow).Person[r.Who] {
		delete(n.Vars, k)
	}
	n.Who = b.who(m)
	n.recall()
	a := r.Answers[port]
	if a.Form == nil {
		n.Vars["button"], n.Vars["button_id"] = a.Label, a.ID
	}
	for _, q := range a.Form {
		n.Vars[q.ID] = q.Says(form[q.ID])
	}
	if s := model.FormText(a.Form, form); s != "" {
		n.Vars["text"] = s
	}
	if l := m.Location; l != nil && a.Place {
		n.Vars["lat"], n.Vars["lng"] = strconv.FormatFloat(l.Lat, 'f', -1, 64), strconv.FormatFloat(l.Lng, 'f', -1, 64)
		n.Vars["place"], n.Vars["map"] = cmp.Or(l.Name, l.Address), l.MapURL()
	}
	b.post(func() { n.resume(port) })
}

func (s *Block) patience() time.Duration { return Patience[min(max(s.Unit, 0), len(Patience)-1)] }

// wait keeps the run until something comes, or a time does.
func (r *flowRun) wait(what asked, d time.Duration) {
	b := r.b
	r.For, r.Until, r.Pressed, r.Tries = what, b.now().Add(d), false, 0
	if r.m != nil && r.Said == nil {
		m := r.m
		r.Said = &said{ID: m.ID, Sender: m.Sender, SenderID: m.SenderID, FromMe: m.FromMe, Text: cutTo(usercmd.PlainText(m), 500), Time: m.Time}
		if m.ChatID != r.Chat {
			r.Said.Chat = m.ChatID
		}
	}
	r.steps = 0
	b.flows.waits = append(b.flows.waits, r)
	r.dirty, b.flows.dirty = true, true
}

func cutTo(s string, n int) string {
	if rs := []rune(s); len(rs) > n {
		return string(rs[:n])
	}
	return s
}

func (r *flowRun) unwait() {
	r.b.flows.waits = slices.DeleteFunc(r.b.flows.waits, func(o *flowRun) bool { return o == r })
	r.b.flows.dirty = true
}

// park has the run wait for something that's being done. back is for the UI
// goroutine, once it is.
func (r *flowRun) park() (back func(f func())) {
	b := r.b
	b.flows.parked = append(b.flows.parked, r)
	return func(f func()) {
		b.flows.parked = slices.DeleteFunc(b.flows.parked, func(o *flowRun) bool { return o == r })
		if _, err := r.live(); err == nil {
			f()
		}
	}
}

// live is the flow while it may run.
func (r *flowRun) live() (*Flow, error) {
	b := r.b
	x := b.Find(r.Flow)
	if r.edited || x == nil || x.Flow == nil || !x.On || !b.on || b.closed || b.Backend.Ghost() {
		return nil, errStop
	}
	return x.Flow, nil
}

var errStop = errors.New("stopped")

// resume goes on along a path of the block the run waited at.
func (r *flowRun) resume(port int) {
	r.For, r.Until = "", time.Time{}
	r.follow(port)
}

// follow leads from the block the run is at along a path, and runs what
// comes, up to a block that takes time.
func (r *flowRun) follow(port int) {
	b := r.b
	for n := 0; ; n++ {
		if n == breath {
			back := r.park()
			time.AfterFunc(10*time.Millisecond, func() { b.post(func() { back(func() { r.follow(port) }) }) })
			return
		}
		f, err := r.live()
		if err != nil {
			return
		}
		s := f.Next(r.At, port)
		if s == nil {
			if old := f.Block(r.At); old != nil && len(old.Paths()) > port && old.Paths()[port] != "" {
				b.say(r.Flow, "It ends at “"+old.Paths()[port]+"”: nothing is connected to it.", false)
			}
			return
		}
		r.At = s.ID
		if r.steps++; r.steps == long {
			b.say(r.Flow, "It went through "+strconv.Itoa(long)+" blocks without waiting for anyone, and goes on. Turn it off if it isn't meant to.", true)
		}
		if miss := s.Missing(); miss != "" { // Save lets none through
			b.say(r.Flow, BlockName(s.Kind)+": "+miss, true)
			return
		}
		next, on, err := r.do(s)
		if err != nil {
			b.say(r.Flow, BlockName(s.Kind)+": "+err.Error(), true)
		}
		if !on {
			return
		}
		port = next
	}
}

// do does what a block does, and says along which path to go on. on is false
// when the run waits, or ends.
func (r *flowRun) do(s *Block) (port int, on bool, err error) {
	b := r.b
	if none := b.Find(r.Flow).Flow.Blanks(s, r.Vars); len(none) > 0 {
		b.say(r.Flow, BlockName(s.Kind)+": "+NoValues(none), true)
	}
	if port, _, ok := s.Decide(r.Vars, r.Turns, b.now()); ok {
		if s.Kind == DoSet {
			err = r.remember(s)
		}
		return port, true, err
	}
	fill := func(t string) string { return strings.TrimSpace(model.ExpandSnippet(t, r.Vars)) }
	noMessage := errors.New("there's no message to do it to here")
	switch s.Kind {
	case DoSend:
		to := r.Chat
		switch s.To {
		case ToSender:
			if r.Who == "" || r.Who == "me" {
				return 0, true, errors.New("there's nobody to write to in private here")
			}
			to = b.ChatID(r.Who)
		case ToChosen:
			to = s.Chat
		}
		var reply *model.Message
		if s.Quote && r.m != nil && to == cmp.Or(r.m.ChatID, r.Chat) {
			reply = r.m // never a private answer in the group
		}
		return 0, true, r.text(to, s.Text, reply)
	case DoButtons, DoInteractive:
		d, answers := s.Draft(r.Vars)
		m := b.Backend.SendInteractive(r.Chat, *d)
		if m == nil {
			why := "the message wasn't sent."
			if ps := d.Problems(); len(ps) > 0 && ps[0].Blocking {
				why = "the message wasn't sent. " + ps[0].Text // with its values filled in
			}
			return 0, false, errors.New(why)
		}
		b.sent(m)
		if len(answers) == 0 {
			return 0, true, nil
		}
		r.Sent, r.Answers = m.ID, answers
		wait := pressable
		if s.Kind == DoInteractive {
			wait = s.patience()
		}
		r.wait(forPress, wait)
		return 0, false, nil
	case DoAsk:
		if err := r.text(r.Chat, s.Text, nil); err != nil {
			return 0, false, err
		}
		r.wait(forAnswer, s.patience())
		return 0, false, nil
	case DoFile:
		if _, err := os.Stat(s.Path); err != nil {
			return 0, true, errors.New("the file isn't at " + s.Path + " any more.")
		}
		return 0, true, r.shown(b.Backend.SendFile(r.Chat, model.Attachment{Path: s.Path, Media: Media(s.Path)}, r.draft(s.Text)))
	case DoSnippet:
		m, err := b.Backend.SendSnippet(r.Chat, s.Snippet, nil, r.Vars)
		if err != nil {
			return 0, true, err
		}
		return 0, true, r.shown(m)
	case DoPoll:
		p := model.Poll{Question: fill(s.Text), Multiple: s.Multi}
		for _, o := range s.Lines {
			p.Options = append(p.Options, fill(o))
		}
		return 0, true, r.shown(b.Backend.SendPoll(r.Chat, p))
	case DoForward, DoReact, DoDelete:
		if r.m == nil || r.m.ID == "" {
			return 0, true, noMessage
		}
		switch s.Kind {
		case DoForward:
			b.Backend.Forward([]*model.Message{r.m}, []string{s.Chat})
		case DoReact:
			b.Backend.React(r.m, fill(s.Text))
		default:
			b.Backend.Delete(r.m, true)
		}
	case DoRead:
		b.Backend.MarkRead([]string{r.Chat})
	case DoWait:
		d := time.Duration(s.Num) * [...]time.Duration{time.Second, time.Minute, time.Hour}[min(max(s.Unit, 0), 2)]
		if d <= 30*time.Second {
			b.Backend.ReportTyping(r.Chat)
		}
		r.wait(forTime, d)
		return 0, false, nil
	case DoGroup:
		return r.group(s)
	case DoWeb:
		r.web(s)
		return 0, false, nil
	case DoCode:
		return 0, false, r.code(s)
	}
	return 0, true, nil
}

// draft is a text with its variables filled in, and whom it mentions.
func (r *flowRun) draft(text string) model.Draft {
	d := model.Draft{Text: strings.TrimSpace(model.ExpandSnippet(text, r.Vars))}
	if model.SnippetUses(text, "mention") && len(r.Vars["mention"]) > 1 {
		id := r.Who
		if r.m != nil && (id == "" || id == "me") {
			id = r.b.sender(r.m)
		}
		if id != "" && id != "me" {
			d.Mentions = []string{id}
		}
	}
	return d
}

func (r *flowRun) text(chat, text string, reply *model.Message) error {
	d := r.draft(text)
	if d.Text == "" {
		return errors.New("there was nothing to send.")
	}
	d.Reply = reply
	return r.shown(r.b.Backend.Send(chat, d))
}

func (r *flowRun) shown(m *model.Message) error {
	if m == nil {
		return errors.New("the message wasn't sent.")
	}
	r.b.sent(m)
	return nil
}

// group does a Manage the group, and goes on once WhatsApp answered.
func (r *flowRun) group(s *Block) (int, bool, error) {
	b := r.b
	if _, group := b.chatOf(r.Chat); !group {
		return 0, true, errors.New("this isn't a group")
	}
	q := model.GroupRequest{ChatID: r.Chat}
	switch s.How {
	case GroupClose, GroupOpen:
		q.Action, q.On = model.GroupAnnounce, s.How == GroupClose
	default:
		if r.Who == "" || r.Who == "me" {
			return 0, true, errors.New("there's no member to do it to here")
		}
		q.Members = []string{r.Who}
		q.Action = [...]model.GroupAction{GroupKick: model.GroupRemove, GroupAdmin: model.GroupPromote, GroupNoAdmin: model.GroupDemote}[s.How]
	}
	back := r.park()
	host{b: b, id: r.Flow}.Group(q, func(e model.GroupEvent) {
		back(func() {
			bad := e.Err
			for _, m := range e.Members {
				bad = cmp.Or(bad, m.Err)
			}
			if bad != "" {
				b.say(r.Flow, BlockName(s.Kind)+": "+bad, true)
			}
			b.post(func() { r.resume(0) })
		})
	})
	return 0, false, nil
}

// webClient reads pages for flows (tests replace it).
var webClient = &http.Client{Timeout: webTime}

// web reads a page, and goes on along Worked or Didn't work.
func (r *flowRun) web(s *Block) {
	b := r.b
	at, body := s.page(r.Vars)
	back := r.park()
	name := BlockName(s.Kind)
	go func() {
		text, err := s.read(at, body)
		b.post(func() {
			back(func() {
				if err != nil {
					b.say(r.Flow, name+": "+err.Error(), true)
					r.resume(1)
					return
				}
				if save := s.Saves(); save != "" {
					r.Vars[save] = text
				}
				r.resume(0)
			})
		})
	}()
}

// page is a Get from the web's address, and what it sends there.
func (s *Block) page(vars map[string]string) (at, body string) {
	// What people wrote can't change the address around it.
	safe := make(map[string]string, len(vars))
	for k, v := range vars {
		safe[k] = url.QueryEscape(v)
	}
	at = strings.TrimSpace(model.ExpandSnippet(s.Text, safe))
	if s.Post {
		quoted := make(map[string]string, len(vars)) // inside a JSON text
		for k, v := range vars {
			q, _ := json.Marshal(v)
			quoted[k] = string(q[1 : len(q)-1])
		}
		if !strings.HasPrefix(strings.TrimSpace(s.Body), "{") && !strings.HasPrefix(strings.TrimSpace(s.Body), "[") {
			quoted = vars
		}
		body = model.ExpandSnippet(s.Body, quoted)
	}
	return at, body
}

// read opens it, and takes the part of it that's kept. On any goroutine.
func (s *Block) read(at, body string) (string, error) {
	text, err := fetch(at, s.Post, body)
	if err == nil {
		text, err = Take(text, s.Part)
	}
	return text, err
}

func fetch(at string, post bool, body string) (string, error) {
	method, in := http.MethodGet, io.Reader(nil)
	if post {
		method, in = http.MethodPost, strings.NewReader(body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), webTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, at, in)
	if err != nil {
		return "", errors.New("the address isn't one")
	}
	req.Header.Set("User-Agent", usercmd.UserAgent)
	if post {
		req.Header.Set("Content-Type", "text/plain; charset=utf-8")
		if json.Valid([]byte(body)) {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	res, err := webClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the address, which can hold what they wrote
		}
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return "", errors.New("the site answered " + res.Status)
	}
	d, err := io.ReadAll(io.LimitReader(res.Body, maxWeb+1))
	switch {
	case err != nil:
		return "", err
	case len(d) > maxWeb:
		return "", fmt.Errorf("the page is over %d MB", maxWeb>>20)
	}
	return strings.ToValidUTF8(string(d), ""), nil
}

// code runs a Run JavaScript, and goes on once it's done.
func (r *flowRun) code(s *Block) error {
	b := r.b
	x := b.Find(r.Flow)
	o, err := b.options(x)
	if err != nil {
		return err
	}
	m := r.m
	if m == nil { // nobody wrote: ctx still knows the chat
		m = &model.Message{ChatID: r.Chat, SenderID: strings.TrimPrefix(r.Who, "me"), Time: b.now()}
	}
	o.Source, o.Given, o.Args, o.Vars = s.Text, m, strings.Fields(r.Vars["args"]), r.Vars
	back := r.park()
	var run *usercmd.Bot
	o.Ended = func(err error) {
		delete(b.steps, run)
		back(func() {
			if err != nil {
				b.say(r.Flow, BlockName(s.Kind)+": "+err.Error(), true)
				return // what follows may need what it did
			}
			if s.keep(r.Vars, run) {
				b.say(r.Flow, BlockName(s.Kind)+": "+s.keptNothing(), true)
			}
			b.post(func() { r.resume(0) })
		})
	}
	run = usercmd.StartBot(o)
	b.steps[run] = step{bot: r.Flow, drop: func() {
		b.flows.parked = slices.DeleteFunc(b.flows.parked, func(o *flowRun) bool { return o == r })
	}}
	return nil
}
