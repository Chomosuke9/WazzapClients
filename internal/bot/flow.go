package bot

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/usercmd"
)

// A flow is a bot made by connecting blocks (the UI's flowcanvas.go): it
// starts at one, and each block's paths lead to the next. This file has what
// a flow is; flowrun.go runs it.

// Flow is a bot of blocks and the wires between them.
type Flow struct {
	Blocks []Block `json:"blocks"`
	Links  []Link  `json:"links"`
}

// Link is a wire, from a block's Port-th path to another block.
type Link struct {
	From int `json:"from"`
	Port int `json:"port,omitempty"`
	To   int `json:"to"`
}

// BlockKind is what a block does.
type BlockKind string

const (
	OnMessage BlockKind = "message"
	OnJoin    BlockKind = "joins"
	OnLeave   BlockKind = "leaves"
	OnReact   BlockKind = "reacted"
	OnClock   BlockKind = "clock"

	DoSend        BlockKind = "send"
	DoButtons     BlockKind = "buttons"
	DoInteractive BlockKind = "interactive"
	DoFile        BlockKind = "file"
	DoPoll        BlockKind = "poll"
	DoSnippet     BlockKind = "snippet"
	DoForward     BlockKind = "forward"
	DoReact       BlockKind = "react"

	DoAsk    BlockKind = "ask"
	DoIf     BlockKind = "if"
	DoChoose BlockKind = "choose"
	DoHours  BlockKind = "hours"
	DoRepeat BlockKind = "repeat"
	DoRandom BlockKind = "random"
	DoWait   BlockKind = "wait"

	DoSet  BlockKind = "set"
	DoWeb  BlockKind = "web"
	DoCode BlockKind = "code"

	DoRead   BlockKind = "read"
	DoDelete BlockKind = "delete"
	DoGroup  BlockKind = "group"
)

// More ways an If / Otherwise compares, besides a rule's.
const (
	Greater Match = "more"
	Less    Match = "less"
	Empty   Match = "empty"
)

// Block.To: whom a Send message writes to.
const (
	ToChat   = iota // where it happened
	ToSender        // who wrote, in private
	ToChosen        // Block.Chat
)

// Block.How of a Set a value.
const (
	SetTo = iota
	SetAdd
	SetSubtract
	SetAppend
	SetPick   // one of Text's lines, at random
	SetNumber // a random number, between Text's two
)

// Block.Keep: how long a value set is there, and for whom.
const (
	KeepNow    = iota // this run of the flow
	KeepPerson        // for good, one for each person
	KeepChat          // one for each chat
	KeepAll           // one for the bot
)

// Block.Want: what an Ask and wait takes for an answer.
const (
	WantAny = iota
	WantNumber
	WantEmail
	WantPhone
	WantLink
)

// Block.How of a Manage the group.
const (
	GroupKick = iota
	GroupAdmin
	GroupNoAdmin
	GroupClose
	GroupOpen
)

// Block.Every of an At a time.
const (
	Once = iota
	Daily
	Weekdays
	Weekly
)

// Patience is how long Block.Unit has a question wait for its answer.
var Patience = [...]time.Duration{time.Minute, 10 * time.Minute, time.Hour, 24 * time.Hour}

const (
	// MaxTries is how often a question is asked again when the answer isn't
	// what it wants.
	MaxTries = 3
)

// Block is a block of a flow. One struct has what every kind needs.
type Block struct {
	ID   int       `json:"id"`
	Kind BlockKind `json:"kind"`
	X    int       `json:"x"`
	Y    int       `json:"y"`

	// Text is what it says: a message, question, caption, poll, emoji,
	// address, value or code.
	Text  string   `json:"text,omitempty"`
	Lines []string `json:"lines,omitempty"` // words, buttons, options or cases
	Match Match    `json:"match,omitempty"`

	Where    Where    `json:"where,omitempty"` // OnMessage: as a Rule's, and so to Cooldown
	Chats    []string `json:"chats,omitempty"`
	From     From     `json:"from,omitempty"`
	ForMe    bool     `json:"forMe,omitempty"` // only what mentions you or answers you
	Cooldown int      `json:"cooldown,omitempty"`

	Admin bool   `json:"admin,omitempty"` // OnJoin, OnLeave: only where you're an admin
	What  string `json:"what,omitempty"`  // the variable it looks at
	Save  string `json:"save,omitempty"`  // the name it keeps something as
	Part  string `json:"part,omitempty"`  // DoWeb: what to take, like today.price
	Path  string `json:"path,omitempty"`  // a file's
	Clock string `json:"clock,omitempty"` // "09:00", and with DoHours also Until
	Until string `json:"until,omitempty"`
	Every int    `json:"every,omitempty"`
	Day   int    `json:"day,omitempty"`  // Weekly: 0 is Sunday
	Days  int    `json:"days,omitempty"` // DoHours: a bit for each weekday, 0 for all
	Chat  string `json:"chat,omitempty"` // the chat it writes in or forwards to
	Num   int    `json:"num,omitempty"`
	Unit  int    `json:"unit,omitempty"` // DoWait: seconds, minutes, hours; else of Patience
	Quote bool   `json:"quote,omitempty"`
	Multi bool   `json:"multi,omitempty"` // DoPoll: several answers
	To    int    `json:"to,omitempty"`
	How   int    `json:"how,omitempty"`
	Keep  int    `json:"keep,omitempty"`
	Want  int    `json:"want,omitempty"`
	Else  string `json:"else,omitempty"` // DoAsk: said when the answer isn't what it wants
	Post  bool   `json:"post,omitempty"` // DoWeb: sends Body
	Body  string `json:"body,omitempty"`
	// Snippet is the saved message's ID.
	Snippet int64 `json:"snippet,omitempty"`
	// Message is a DoInteractive's.
	Message *Interactive `json:"message,omitempty"`
}

// Interactive is a block's interactive message. It isn't changed: an edit
// makes another.
type Interactive struct {
	Draft   model.InteractiveDraft
	read    bool
	answers []model.IxAnswer
	problem string
}

// NewInteractive is a block's message as the builder made it.
func NewInteractive(d *model.InteractiveDraft) *Interactive { return &Interactive{Draft: *d.Clone()} }

// MarshalJSON leaves out the pictures' previews, which are made again.
func (m *Interactive) MarshalJSON() ([]byte, error) {
	d := m.Draft.Clone()
	d.Header.Thumb = nil
	for i := range d.Cards {
		d.Cards[i].Header.Thumb = nil
	}
	return json.Marshal(d)
}

// UnmarshalJSON reads what MarshalJSON wrote.
func (m *Interactive) UnmarshalJSON(b []byte) error {
	*m = Interactive{}
	return json.Unmarshal(b, &m.Draft)
}

func (m *Interactive) look() {
	if m.read {
		return
	}
	m.read = true
	d := m.Draft.Clone()
	m.answers = d.Answers()
	if ps := d.FlowProblems(); len(ps) > 0 && ps[0].Blocking {
		m.problem = strings.TrimSuffix(ps[0].Text, ".")
	}
}

// Answers are the ways to answer it.
func (m *Interactive) Answers() []model.IxAnswer {
	if m == nil {
		return nil
	}
	m.look()
	return m.answers
}

// Problem is what keeps it from being sent, or "".
func (m *Interactive) Problem() string {
	if m == nil {
		return "Write the message"
	}
	m.look()
	return m.problem
}

// Starts reports whether a flow begins at b.
func (b *Block) Starts() bool {
	switch b.Kind {
	case OnMessage, OnJoin, OnLeave, OnReact, OnClock:
		return true
	}
	return false
}

// Paths are the ways on from b: their names, or one without a name.
func (b *Block) Paths() []string {
	named := func(what string) []string {
		out := make([]string, len(b.Lines), len(b.Lines)+1)
		for i, s := range b.Lines {
			if out[i] = strings.TrimSpace(s); out[i] == "" {
				out[i] = what + " " + strconv.Itoa(i+1)
			}
		}
		return out
	}
	switch b.Kind {
	case DoButtons:
		return named("Button")
	case DoInteractive:
		as := b.Message.Answers()
		if len(as) == 0 {
			break // nothing to wait for
		}
		out := make([]string, len(as), len(as)+1)
		for i, a := range as {
			if out[i] = a.Label; out[i] == "" {
				out[i] = "Choice " + strconv.Itoa(i+1)
			}
		}
		return append(out, "No answer")
	case DoAsk:
		return []string{"Answered", "No answer"}
	case DoIf, DoHours:
		return []string{"Yes", "No"}
	case DoChoose:
		return append(named("Way"), "Otherwise")
	case DoRepeat:
		return []string{"Each time", "Done"}
	case DoRandom:
		out := make([]string, max(b.Num, 2))
		for i := range out {
			out[i] = "Way " + strconv.Itoa(i+1)
		}
		return out
	case DoWeb:
		return []string{"Worked", "Didn't work"}
	}
	return []string{""}
}

// Words are b's lines without the empty ones.
func (b *Block) Words() []string { return b.Rule().words() }

// Rule is b's words as a rule reads them.
func (b *Block) Rule() *Rule {
	return &Rule{Match: b.Match, Words: b.Lines, Where: b.Where, Chats: b.Chats, From: b.From}
}

// Saves is the variable b keeps something in, "" for none.
func (b *Block) Saves() string {
	switch b.Kind {
	case DoAsk, DoWeb, DoSet, DoCode:
		return strings.ReplaceAll(strings.ToLower(strings.Trim(b.Save, "{} \t\n")), " ", "_")
	case DoRepeat:
		return "turn"
	}
	return ""
}

// Keeps are all the variables b keeps something in: a form's answers have
// one each.
func (b *Block) Keeps() []string {
	var out []string
	if s := b.Saves(); s != "" {
		out = append(out, s)
	}
	if b.Kind == DoInteractive {
		for _, a := range b.Message.Answers() {
			for _, q := range a.Form {
				out = append(out, q.ID)
			}
		}
	}
	return out
}

// Missing is what b still needs, "" when nothing.
func (b *Block) Missing() string {
	empty := strings.TrimSpace(b.Text) == ""
	switch b.Kind {
	case OnMessage, DoIf:
		if b.Kind == OnMessage && b.Where == Chosen && len(b.Chats) == 0 {
			return "Choose a chat"
		}
		if b.Match == Any || b.Match == Empty {
			return ""
		}
		ws := b.Words()
		if len(ws) == 0 {
			if b.Kind == DoIf {
				return "Write what to look for"
			}
			return "Write what the message says"
		}
		if b.Match == Regex {
			for _, w := range ws {
				if _, err := regexp.Compile(w); err != nil {
					return "That pattern doesn't work"
				}
			}
		}
	case OnClock:
		if _, _, ok := ClockTime(b.Clock); !ok {
			return "Write a time, like 09:00"
		}
		if b.Chat == "" {
			return "Choose a chat"
		}
	case DoSend:
		if empty {
			return "Write the message"
		}
		if b.To == ToChosen && b.Chat == "" {
			return "Choose a chat"
		}
	case DoForward:
		if b.Chat == "" {
			return "Choose a chat"
		}
	case DoButtons, DoChoose, DoPoll:
		one, two := "Name every button", "Two buttons have the same name"
		switch b.Kind {
		case DoChoose:
			one, two = "Write what each way is for", "Two ways are the same"
		case DoPoll:
			one, two = "Write every option", "Two options are the same"
		}
		seen := map[string]bool{}
		for _, s := range b.Lines {
			s = strings.TrimSpace(s)
			if s == "" {
				return one
			}
			if seen[s] {
				return two
			}
			seen[s] = true
		}
		switch {
		case b.Kind == DoButtons && empty:
			return "Write the text over the buttons"
		case b.Kind == DoPoll && empty:
			return "Write the question"
		case b.Kind == DoPoll && len(b.Lines) < 2:
			return "A poll needs two options"
		}
	case DoInteractive:
		return b.Message.Problem()
	case DoFile:
		if b.Path == "" {
			return "Choose a file"
		}
	case DoSnippet:
		if b.Snippet == 0 {
			return "Choose a snippet"
		}
	case DoReact:
		if empty {
			return "Choose an emoji"
		}
	case DoAsk:
		if empty {
			return "Write the question"
		}
	case DoHours:
		_, _, ok1 := ClockTime(b.Clock)
		if _, _, ok2 := ClockTime(b.Until); !ok1 || !ok2 {
			return "Write both times, like 09:00"
		}
	case DoWait:
		if b.Num < 1 {
			return "Write how long"
		}
	case DoRepeat:
		if b.Num < 1 {
			return "Write how many times"
		}
	case DoSet:
		if b.Saves() == "" {
			return "Name the value"
		}
		if b.How == SetPick && empty {
			return "Write what to pick from, one a line"
		}
		if b.How == SetNumber && !strings.ContainsAny(b.Text, "0123456789{") {
			return "Write two numbers, like 1 to 100"
		}
	case DoWeb:
		if empty {
			return "Write the address"
		}
		if w, err := url.Parse(strings.TrimSpace(plainVars(b.Text))); err != nil || w.Host == "" || w.Scheme != "https" && w.Scheme != "http" {
			return "The address starts with https://"
		}
	case DoCode:
		if empty {
			return "Write the code"
		}
	}
	return ""
}

// A {variable}'s letters are any language's: a form's answers go by their
// questions' words.
var varRe = regexp.MustCompile(`\{[\p{L}\p{M}\p{Nd}_]+\}`)

// plainVars is an address with its {variables} as letters, which it's
// checked with.
func plainVars(s string) string { return varRe.ReplaceAllString(s, "x") }

var nameRe = regexp.MustCompile(`\\?\{([\p{L}\p{M}\p{Nd}_]+)\}`)

// Names are the {values} a text asks for, in lower case.
func Names(text string) []string {
	var out []string
	for _, m := range nameRe.FindAllStringSubmatch(text, -1) {
		if n := strings.ToLower(m[1]); m[0][0] != '\\' && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// eventNames are the values only some starts and answers give.
var eventNames = []string{"button", "button_id", "emoji", "turn", "lat", "lng", "place", "map"}

// Known reports whether a value is there in every flow, or comes with some
// starts and answers.
func Known(name string) bool {
	_, ok := (&Hit{}).Values(Sample{})[name]
	return ok || slices.Contains(eventNames, name)
}

// SetsVar reports whether a block's code looks like it sets a value.
func (b *Block) SetsVar(name string) bool {
	return b.Kind == DoCode && regexp.MustCompile(`(?i)\bvars(\.|\[["'`+"`"+`])`+regexp.QuoteMeta(name)+`(?:$|[^\p{L}\p{M}\p{Nd}_])`).MatchString(b.Text)
}

// Blanks empties the values b asks for that something in the flow gives, but
// nothing gave on the way here: their names would be sent as they are. It
// returns those. Other names, which may just be text in braces, stay.
func (f *Flow) Blanks(b *Block, vars map[string]string) []string {
	var out []string
	see := func(s string) string {
		for _, n := range Names(s) {
			if _, ok := vars[n]; ok || n == b.Saves() {
				continue
			}
			if slices.Contains(eventNames, n) || slices.ContainsFunc(f.Blocks, func(o Block) bool { return slices.Contains(o.Keeps(), n) || o.SetsVar(n) }) {
				vars[n] = ""
				out = append(out, n)
			}
		}
		return s
	}
	if b.Kind != DoCode {
		see(b.Text)
	}
	see(b.Body)
	see(b.Else)
	for _, l := range b.Lines {
		see(l)
	}
	if b.Message != nil {
		b.Message.Draft.Map(see)
	}
	return out
}

// NoValues says so.
func NoValues(names []string) string {
	return "nothing gave {" + strings.Join(names, "}, {") + "} a value on the way here, so it's empty."
}

// ClockTime reads a time of day like 09:00.
func ClockTime(s string) (hour, minute int, ok bool) {
	h, m, found := strings.Cut(strings.TrimSpace(s), ":")
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	return hh, mm, found && err1 == nil && err2 == nil && len(m) == 2 && hh >= 0 && hh < 24 && mm >= 0 && mm < 60
}

// Block is the block with an ID, or nil.
func (f *Flow) Block(id int) *Block {
	for i := range f.Blocks {
		if f.Blocks[i].ID == id {
			return &f.Blocks[i]
		}
	}
	return nil
}

// Next is the block a path leads to, or nil.
func (f *Flow) Next(id, port int) *Block {
	for _, l := range f.Links {
		if l.From == id && l.Port == port {
			return f.Block(l.To)
		}
	}
	return nil
}

// check says why a flow can't run. Blocks nothing leads to don't matter.
func (f *Flow) check(name func(BlockKind) string) error {
	seen := map[int]bool{}
	var todo []*Block
	for i := range f.Blocks {
		if b := &f.Blocks[i]; b.Starts() && f.Next(b.ID, 0) != nil {
			todo = append(todo, b)
			seen[b.ID] = true
		}
	}
	if len(todo) == 0 {
		return errors.New("Connect a start, such as Message, to what it does.")
	}
	for ; len(todo) > 0; todo = todo[1:] {
		b := todo[0]
		if s := b.Missing(); s != "" {
			return fmt.Errorf("%s: %s.", name(b.Kind), strings.ToLower(s[:1])+s[1:])
		}
		if b.Kind == DoCode {
			if err := usercmd.CheckBot(b.Text); err != nil {
				return fmt.Errorf("%s: %w", name(b.Kind), err)
			}
		}
		for i := range b.Paths() {
			if n := f.Next(b.ID, i); n != nil && !seen[n.ID] {
				seen[n.ID] = true
				todo = append(todo, n)
			}
		}
	}
	return nil
}

// BlockName is a kind's name, for what goes wrong (the UI sets it).
var BlockName = func(k BlockKind) string { return string(k) }

// Decide runs a block that only thinks: it picks a path, and sets what it
// keeps in vars. turns are the Repeats' counts. ok is false for a block that
// does something else, and note says what it found.
func (b *Block) Decide(vars map[string]string, turns map[int]int, now time.Time) (port int, note string, ok bool) {
	yes := func(is bool) (int, string, bool) {
		if is {
			return 0, "Yes", true
		}
		return 1, "No", true
	}
	switch b.Kind {
	case DoIf:
		return yes(b.fits(vars[b.What], vars))
	case DoChoose:
		for i, s := range b.Lines {
			c := *b
			c.Lines = []string{s}
			if c.fits(vars[b.What], vars) {
				return i, b.Paths()[i], true
			}
		}
		return len(b.Lines), "Otherwise", true
	case DoHours:
		return yes(b.within(now))
	case DoRepeat:
		if turns[b.ID] >= b.Num {
			delete(turns, b.ID)
			return 1, "Done", true
		}
		turns[b.ID]++
		vars["turn"] = strconv.Itoa(turns[b.ID])
		return 0, strconv.Itoa(turns[b.ID]) + " of " + strconv.Itoa(b.Num), true
	case DoRandom:
		i := rand.IntN(max(b.Num, 2))
		return i, b.Paths()[i], true
	case DoSet:
		k := b.Saves()
		text := b.Text
		if b.How == SetPick {
			text = pick(text)
		}
		vars[k] = b.value(vars[k], model.ExpandSnippet(text, vars))
		return 0, "{" + k + "} is " + vars[k], true
	}
	return 0, "", false
}

// fits compares a value with b's words, any of them.
func (b *Block) fits(v string, vars map[string]string) bool {
	v = strings.TrimSpace(v)
	if b.Match == Empty {
		return v == ""
	}
	r := b.Rule()
	r.Words = nil
	for _, w := range b.Lines {
		if b.Match != Regex { // whose braces count
			w = model.ExpandSnippet(w, vars)
		}
		r.Words = append(r.Words, w)
	}
	if b.Match != Greater && b.Match != Less {
		return r.Matches(v) != nil
	}
	n, ok := number(v)
	return ok && slices.ContainsFunc(r.Words, func(w string) bool {
		m, ok := number(w)
		return ok && (b.Match == Greater && n > m || b.Match == Less && n < m)
	})
}

func number(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, ".") {
		s = strings.Replace(s, ",", ".", 1)
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && v == v && v < 1e300 && v > -1e300
}

// value is what a Set a value makes of what was there.
func (b *Block) value(was, v string) string {
	switch b.How {
	case SetAdd, SetSubtract:
		n, _ := number(was)
		by, _ := number(v)
		if b.How == SetSubtract {
			by = -by
		}
		v = strconv.FormatFloat(n+by, 'f', -1, 64)
		if i := strings.IndexByte(v, '.'); i >= 0 && len(v)-i > 10 { // 0.1 + 0.2
			v = strings.TrimRight(strings.TrimRight(strconv.FormatFloat(n+by, 'f', 9, 64), "0"), ".")
		}
	case SetAppend:
		v = was + v
	case SetNumber:
		v = strconv.Itoa(between(v))
	}
	return v
}

// Choices are the lines a SetPick picks from.
func Choices(text string) []string {
	var out []string
	for l := range strings.Lines(text) {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// pick is one of them, where \n begins a new line.
func pick(text string) string {
	ls := Choices(text)
	if len(ls) == 0 {
		return ""
	}
	return strings.ReplaceAll(ls[rand.IntN(len(ls))], `\n`, "\n")
}

var wholeRe = regexp.MustCompile(`\d{1,9}`)

// between is a random number between the two in a text, like 1 to 100, both
// counted. One alone is the highest, from 1.
func between(text string) int {
	lo, hi := 1, 1
	for i, s := range wholeRe.FindAllString(text, 2) {
		n, _ := strconv.Atoi(s)
		if i == 1 {
			lo = hi
		}
		hi = n
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	return lo + rand.IntN(hi-lo+1)
}

// within reports whether now is between the block's times, on its days. A
// time over midnight belongs to the day it began.
func (b *Block) within(now time.Time) bool {
	h1, m1, _ := ClockTime(b.Clock)
	h2, m2, _ := ClockTime(b.Until)
	from, to, at := h1*60+m1, h2*60+m2, now.Hour()*60+now.Minute()
	on := func(d time.Weekday) bool { return b.Days == 0 || b.Days&(1<<d) != 0 }
	if from < to {
		return at >= from && at < to && on(now.Weekday())
	}
	return at >= from && on(now.Weekday()) || at < to && on((now.Weekday()+6)%7)
}

// nextTime is when an At a time comes next, after a time.
func (b *Block) nextTime(after time.Time) time.Time {
	h, m, ok := ClockTime(b.Clock)
	if !ok {
		return time.Time{}
	}
	for i := range 9 {
		t := time.Date(after.Year(), after.Month(), after.Day()+i, h, m, 0, 0, after.Location())
		switch {
		case !t.After(after),
			b.Every == Weekdays && (t.Weekday() == time.Saturday || t.Weekday() == time.Sunday),
			b.Every == Weekly && int(t.Weekday()) != b.Day:
			continue
		}
		return t
	}
	return time.Time{}
}

var (
	emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	phoneRe = regexp.MustCompile(`^\+?[\d\s().-]{6,24}$`)
)

// Accepts reports whether an answer is what an Ask and wait wants.
func (b *Block) Accepts(text string) bool {
	text = strings.TrimSpace(text)
	switch b.Want {
	case WantNumber:
		_, ok := number(text)
		return ok
	case WantEmail:
		return emailRe.MatchString(text)
	case WantPhone:
		return phoneRe.MatchString(text)
	case WantLink:
		w, err := url.Parse(text)
		return err == nil && w.Host != "" && (w.Scheme == "http" || w.Scheme == "https")
	}
	return true
}

// Wrong is what an Ask and wait says to an answer it doesn't take.
func (b *Block) Wrong(vars map[string]string) string {
	s := b.Else
	if strings.TrimSpace(s) == "" {
		s = [...]string{WantAny: "", WantNumber: "Please answer with a number.", WantEmail: "Please answer with an email address.",
			WantPhone: "Please answer with a phone number.", WantLink: "Please answer with a link."}[b.Want]
	}
	return strings.TrimSpace(model.ExpandSnippet(s, vars))
}

// Draft is the interactive message a DoButtons or DoInteractive sends, and
// the ways to answer it.
func (b *Block) Draft(vars map[string]string) (*model.InteractiveDraft, []model.IxAnswer) {
	fill := func(s string) string { return model.ExpandSnippet(s, vars) }
	if b.Kind == DoButtons {
		d := &model.InteractiveDraft{Body: strings.TrimSpace(fill(b.Text))}
		for _, s := range b.Lines {
			d.Buttons = append(d.Buttons, model.IxButton{Kind: model.IxQuickReply, Label: strings.TrimSpace(fill(s))})
		}
		return d, d.Answers()
	}
	c := b.Message.Draft.Clone()
	if c.Type == model.IxTypeForm {
		c.Form.Name() // its answers go by the names they have here, whatever {values} are in its questions
	}
	d := c.Map(fill)
	return &d, d.Answers()
}

// Take is the part of a page's text that path names: today.price, or
// items.0.name, of its JSON. All of it when path is "".
func Take(text, path string) (string, error) {
	if path = strings.TrimSpace(path); path == "" {
		return strings.TrimSpace(text), nil
	}
	var v any
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return "", errors.New("the answer isn't JSON, so there's no “" + path + "” in it")
	}
	for _, k := range strings.FieldsFunc(path, func(r rune) bool { return r == '.' || r == '[' || r == ']' }) {
		var ok bool
		switch x := v.(type) {
		case map[string]any:
			v, ok = x[k]
		case []any:
			var i int
			if n, err := strconv.Atoi(k); err == nil {
				if i = n; i < 0 {
					i += len(x)
				}
				if ok = i >= 0 && i < len(x); ok {
					v = x[i]
				}
			}
		}
		if !ok {
			return "", errors.New("there's no “" + path + "” in the answer")
		}
	}
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case json.Number:
		return x.String(), nil
	}
	s, err := json.Marshal(v)
	return string(s), err
}
