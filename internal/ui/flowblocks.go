package ui

import (
	"image"
	"image/color"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// The flow editor makes a bot by dragging blocks onto a canvas and pulling
// wires between them, as n8n does. Package bot keeps and runs what it makes
// (bot.Flow), and says what each block does and still needs. This file has
// how blocks look and are filled in (the form on the right); flowmessage.go
// has the interactive messages they send. flowcanvas.go places and connects
// them, and flowpanel.go is the window around it, with the chat to try a
// flow in.

// flowKind is what a block does.
type flowKind uint8

const (
	flowMessage flowKind = iota
	flowJoins
	flowLeaves
	flowReacted
	flowClock
	flowSend
	flowButtons
	flowInteractive
	flowFile
	flowReact
	flowPoll
	flowSnippet
	flowForward
	flowAsk
	flowIf
	flowChoose
	flowWait
	flowHours
	flowRepeat
	flowRandom
	flowSet
	flowWeb
	flowCode
	flowRead
	flowDelete
	flowManage
)

// flowGroup is where the list of blocks shows a kind.
type flowGroup uint8

const (
	flowStarts flowGroup = iota // a flow starts at one, so nothing leads to it
	flowSends
	flowDecides
	flowValues
	flowChats
)

var flowGroups = [...]struct {
	name, more string // more has those of the menu of blocks that it doesn't show at first
}{flowStarts: {"START", "Start"}, flowSends: {"SEND", "More to send"}, flowDecides: {"DECIDE", "More ways on"},
	flowValues: {"VALUES AND CODE", "Values and code"}, flowChats: {"THE CHAT", "The chat"}}

// hue is the color of a group's icons.
func (g flowGroup) hue(p *Palette) color.NRGBA {
	switch g {
	case flowStarts:
		return p.Green
	case flowSends:
		return p.BubbleButton
	case flowDecides:
		return p.AdminBadge
	case flowChats:
		return p.Danger
	}
	return p.Senders[3]
}

// flowSpecs are the kinds, in the order they're offered.
var flowSpecs = [...]struct {
	id        bot.BlockKind
	name, doc string
	ic        *icon.Icon
	group     flowGroup
	rare      bool // under More in the menu of blocks
}{
	flowMessage: {bot.OnMessage, "Message", "Starts when a message says something", icBubble, flowStarts, true},
	flowJoins:   {bot.OnJoin, "Someone joins", "Starts when someone joins a group", icPersonAdd, flowStarts, true},
	flowLeaves:  {bot.OnLeave, "Someone leaves", "Starts when someone leaves a group, or is removed", icLogout, flowStarts, true},
	flowReacted: {bot.OnReact, "Someone reacts", "Starts when someone reacts to a message of yours", icHeart, flowStarts, true},
	flowClock:   {bot.OnClock, "At a time", "Starts at the time you choose", icClock, flowStarts, true},

	flowSend:        {bot.DoSend, "Send message", "Sends a text", icSend, flowSends, false},
	flowButtons:     {bot.DoButtons, "Send buttons", "Sends a text with buttons, each leading its own way", icList, flowSends, false},
	flowInteractive: {bot.DoInteractive, "Interactive message", "Buttons, lists, carousels, offers, forms, payments", icOffer, flowSends, false},
	flowFile:        {bot.DoFile, "Send file", "Sends a picture, a video or a document", icDocument, flowSends, false},
	flowReact:       {bot.DoReact, "React", "Puts an emoji on their message", icReact, flowSends, false},
	flowPoll:        {bot.DoPoll, "Send poll", "Asks something everyone can vote on", icSort, flowSends, true},
	flowSnippet:     {bot.DoSnippet, "Send snippet", "Sends a saved message of any kind", icExtension, flowSends, true},
	flowForward:     {bot.DoForward, "Forward", "Forwards their message to a chat you choose", icForward, flowSends, true},

	flowAsk:    {bot.DoAsk, "Ask and wait", "Asks something and waits for the answer", icHelp, flowDecides, false},
	flowIf:     {bot.DoIf, "If / Otherwise", "Goes one way or the other", icFork, flowDecides, false},
	flowChoose: {bot.DoChoose, "Choose a way", "Goes the first of several ways that fits", icTune, flowDecides, false},
	flowWait:   {bot.DoWait, "Wait", "Waits before it goes on", icPauseFill, flowDecides, false},
	flowHours:  {bot.DoHours, "Check the time", "Goes one way in your hours, and the other outside them", icSchedule, flowDecides, true},
	flowRepeat: {bot.DoRepeat, "Repeat", "Goes one way a number of times, then the other", icRepeat, flowDecides, true},
	flowRandom: {bot.DoRandom, "Pick at random", "Goes any one of several ways", icCasino, flowDecides, true},

	flowSet:  {bot.DoSet, "Set a value", "Keeps something, or counts, to use later", icEditNote, flowValues, true},
	flowWeb:  {bot.DoWeb, "Get from the web", "Reads something from a web address, or sends to it", icPublic, flowValues, true},
	flowCode: {bot.DoCode, "Run JavaScript", "Runs code of your own", icTerminal, flowValues, true},

	flowRead:   {bot.DoRead, "Mark as read", "Marks the chat as read", icTicks, flowChats, true},
	flowDelete: {bot.DoDelete, "Delete their message", "Deletes it for everyone, where you're an admin", icDelete, flowChats, true},
	flowManage: {bot.DoGroup, "Manage the group", "Removes them, makes them an admin, or closes the group", icGroupAdmins, flowChats, true},
}

// flowKindOf is the kind with an ID.
func flowKindOf(id bot.BlockKind) (flowKind, bool) {
	for i := range flowSpecs {
		if flowSpecs[i].id == id {
			return flowKind(i), true
		}
	}
	return 0, false
}

func init() {
	bot.BlockName = func(id bot.BlockKind) string {
		if k, ok := flowKindOf(id); ok {
			return flowSpecs[k].name
		}
		return "A block"
	}
}

// The choices of the forms.
var (
	flowWheres    = []bot.Where{bot.Everywhere, bot.Private, bot.Groups, bot.Chosen}
	flowEvery     = []string{"Once", "Every day", "Weekdays", "Every week"}
	flowPatience  = []string{"1 minute", "10 minutes", "1 hour", "1 day"}
	flowUnits     = []string{"seconds", "minutes", "hours"}
	flowIfMatches = []bot.Match{bot.Contains, bot.Exact, bot.Starts, bot.Regex, bot.Greater, bot.Less, bot.Empty}
	flowDays      = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	flowRests     = []struct {
		label string
		secs  int
	}{{"No rest", 0}, {"1 minute", 60}, {"10 minutes", 600}, {"1 hour", 3600}, {"1 day", 86400}}
	flowWants  = []string{"Anything", "A number", "An email", "A phone number", "A link"}
	flowHows   = []string{"Set it to", "Add", "Subtract", "Write after it", "Pick at random", "Random number"}
	flowKeeps  = []string{"This time only", "Each person", "Each chat", "The whole bot"}
	flowTos    = []string{"This chat", "Them, in private", "Another chat"}
	flowGroupD = []string{"Remove them", "Make them an admin", "Dismiss them as admin", "Only admins can send", "Everyone can send"}
)

const (
	// maxFlowButtons is how many quick replies WhatsApp Web takes in a
	// message, and maxFlowWords how many words a block looks for.
	maxFlowButtons = 3
	maxFlowWords   = 8
	maxFlowWays    = 10
	maxFlowRandom  = 6
)

// flowBlock is a block on the canvas. One struct holds what every kind
// needs, so that undo keeps it as it is.
type flowBlock struct {
	id   int
	kind flowKind
	at   image.Point // its top left, in dp on the canvas

	text  string   // the message, question, caption, emoji, address or code
	lines []string // the words it looks for, or its buttons
	match bot.Match
	where bot.Where
	from  bot.From
	admin bool   // Someone joins: only in groups you administer
	what  string // If / Otherwise: the variable it looks at
	save  string // the name an answer, or what came from the web, is kept as
	part  string // Get from the web: what to take of it
	path  string // a file's
	clock string // At a time: "09:00"
	every int    // At a time: which of flowEvery
	chat  string // At a time: where it writes
	num   int    // Wait: how many
	unit  int    // Wait: of flowUnits; Ask and wait: which of flowPatience
	quote bool   // Send message: quotes theirs

	// The rest are as bot.Block has them.
	chats               []string
	forMe, multi, post  bool
	cooldown, day, days int
	to, how, keep, want int
	until, other, body  string
	snippet             int64
	msg                 *bot.Interactive
	msgPic              int // counts msg's changes, for the pictures cached

	tall bool // what it does takes two lines on the canvas (flowMeasure)
}

func newFlowBlock(k flowKind) *flowBlock {
	b := &flowBlock{kind: k, match: bot.Contains, what: "text", num: 2, unit: 1}
	switch k {
	case flowMessage, flowIf:
		b.lines = []string{""}
	case flowClock:
		b.clock, b.every, b.day = "09:00", 1, 1
	case flowHours:
		b.clock, b.until = "09:00", "17:00"
	case flowButtons:
		b.lines = []string{"Yes", "No"}
	case flowPoll, flowChoose:
		b.lines = []string{"", ""}
	case flowReact:
		b.text = botEmojis[0]
	case flowAsk:
		b.save = "answer"
	case flowInteractive:
		b.unit = 3
	case flowWait:
		b.unit = 0
	case flowRepeat:
		b.num = 3
	case flowSet:
		b.save, b.text, b.how, b.keep = "count", "1", bot.SetAdd, bot.KeepPerson
	case flowWeb:
		b.save = "result"
	case flowCode:
		b.text = "await ctx.reply(\"You wrote: \" + ctx.text);"
	}
	return b
}

// data is b as package bot has it.
func (b *flowBlock) data() *bot.Block {
	return &bot.Block{ID: b.id, Kind: flowSpecs[b.kind].id, X: b.at.X, Y: b.at.Y, Text: b.text, Lines: b.lines, Match: b.match,
		Where: b.where, Chats: b.chats, From: b.from, ForMe: b.forMe, Cooldown: b.cooldown, Admin: b.admin, What: b.what, Save: b.save,
		Part: b.part, Path: b.path, Clock: b.clock, Until: b.until, Every: b.every, Day: b.day, Days: b.days, Chat: b.chat,
		Num: b.num, Unit: b.unit, Quote: b.quote, Multi: b.multi, To: b.to, How: b.how, Keep: b.keep, Want: b.want, Else: b.other,
		Post: b.post, Body: b.body, Snippet: b.snippet, Message: b.msg}
}

// flowBlockOf is a block kept by package bot. ok is false for a kind this
// version doesn't know.
func flowBlockOf(d *bot.Block) (b *flowBlock, ok bool) {
	k, ok := flowKindOf(d.Kind)
	in := func(v, n int) int { return min(max(v, 0), n-1) } // the forms' choices
	return &flowBlock{id: d.ID, kind: k, at: image.Pt(d.X, d.Y), text: d.Text, lines: slices.Clone(d.Lines), match: d.Match,
		where: d.Where, chats: slices.Clone(d.Chats), from: d.From, forMe: d.ForMe, cooldown: d.Cooldown, admin: d.Admin, what: d.What, save: d.Save,
		part: d.Part, path: d.Path, clock: d.Clock, until: d.Until, every: in(d.Every, len(flowEvery)), day: in(d.Day, 7), days: d.Days & 127, chat: d.Chat,
		num: in(d.Num, 1000), unit: in(d.Unit, len(flowPatience)), quote: d.Quote, multi: d.Multi, to: in(d.To, len(flowTos)), how: in(d.How, max(len(flowGroupD), len(flowHows))),
		keep: in(d.Keep, len(flowKeeps)), want: in(d.Want, len(flowWants)), other: d.Else, post: d.Post, body: d.Body, snippet: d.Snippet, msg: d.Message}, ok
}

func (b *flowBlock) clone() *flowBlock {
	c := *b
	c.lines, c.chats = slices.Clone(b.lines), slices.Clone(b.chats)
	return &c
}

// starts reports whether a flow begins at b.
func (b *flowBlock) starts() bool { return flowSpecs[b.kind].group == flowStarts }

// forks reports whether b's paths are named, each with a row of its own.
func (b *flowBlock) forks() bool {
	switch b.kind {
	case flowButtons, flowAsk, flowIf, flowChoose, flowHours, flowRepeat, flowRandom, flowWeb:
		return true
	case flowInteractive:
		return len(b.msg.Answers()) > 0
	}
	return false
}

// title is b's name on the canvas: an interactive message goes by its type.
func (b *flowBlock) title() string {
	if b.msg != nil {
		return b.msg.Draft.Type.Label()
	}
	return flowSpecs[b.kind].name
}

// paths are the ways on from b: a button's name each, or one without a
// name.
func (b *flowBlock) paths() []string { return b.data().Paths() }

// words are what b looks for, without the lines left empty.
func (b *flowBlock) words() []string { return b.data().Words() }

// rule is b's words as a rule reads them.
func (b *flowBlock) rule() *bot.Rule { return b.data().Rule() }

// saves is the variable b's answer or result is kept in, "" for none.
func (b *flowBlock) saves() string { return b.data().Saves() }

// keeps are all the variables b keeps something in: a form's answers too.
func (b *flowBlock) keeps() []string { return b.data().Keeps() }

// missing is what b still needs, "" when nothing.
func (b *flowBlock) missing() string { return b.data().Missing() }

// about says on the canvas what b does.
func (b *flowBlock) about(u *UI) string {
	s := b.missing()
	if s == "" {
		s = b.does(u)
	}
	// Two lines hold less than this, and only what's shown is shaped.
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160])
	}
	return s
}

func (b *flowBlock) does(u *UI) string {
	quoted := func(match string) string {
		s := ""
		for i, w := range b.words() {
			if i > 0 {
				s += " or "
			}
			s += "“" + w + "”"
		}
		return match + s
	}
	verb := map[bot.Match]string{bot.Exact: "is exactly ", bot.Starts: "starts with ", bot.Regex: "fits ", bot.Command: "is the command ",
		bot.Greater: "is more than ", bot.Less: "is less than "}[b.match]
	chat := func(id string) string {
		if c := u.chatByID(id); c != nil {
			return c.Name
		}
		return "a chat"
	}
	switch b.kind {
	case flowMessage:
		s := "Any message"
		if b.match != bot.Any {
			s = quoted(capital(verb))
		}
		switch b.where {
		case bot.Private:
			s += " in a private chat"
		case bot.Groups:
			s += " in a group"
		case bot.Chosen:
			s += " in " + chat(b.chats[0])
			if n := len(b.chats) - 1; n > 0 {
				s += " or " + itoa(n) + " more"
			}
		}
		if b.forMe {
			s += ", for you"
		}
		switch b.from {
		case bot.Me:
			s += ", from you"
		case bot.Everyone:
			s += ", from anyone"
		}
		return s
	case flowJoins, flowLeaves:
		if b.admin {
			return "A group you administer"
		}
		return "Any group"
	case flowClock:
		s := trimSpace(b.clock) + ", " + strings.ToLower(flowEvery[b.every])
		if b.every == bot.Weekly {
			s = trimSpace(b.clock) + ", every " + flowDays[b.day]
		}
		if c := u.chatByID(b.chat); c != nil {
			s += ", in " + c.Name
		}
		return s
	case flowReacted:
		if e := trimSpace(b.text); e != "" {
			return "With " + e
		}
		return "With any emoji"
	case flowSend:
		s := trimSpace(b.text)
		switch b.to {
		case bot.ToSender:
			s = "In private: " + s
		case bot.ToChosen:
			s = "To " + chat(b.chat) + ": " + s
		}
		return s
	case flowInteractive:
		return flowMessageAbout(&b.msg.Draft)
	case flowForward:
		return "To " + chat(b.chat)
	case flowSnippet:
		for _, sn := range u.flowSnippets() {
			if sn.ID == b.snippet {
				return sn.Name
			}
		}
		return "A saved message"
	case flowChoose:
		return "By " + strings.ToLower(flowSubject(b.what)[:1]) + flowSubject(b.what)[1:]
	case flowHours:
		s := trimSpace(b.clock) + " to " + trimSpace(b.until)
		for d, name := range flowDays {
			if b.days&(1<<d) != 0 {
				s += ", " + name
			}
		}
		return s
	case flowRepeat:
		return itoa(b.num) + " time" + plural(b.num)
	case flowRandom:
		return "Any of " + itoa(max(b.num, 2)) + " ways"
	case flowSet:
		s := "{" + b.saves() + "}"
		switch b.how {
		case bot.SetAdd:
			return s + " + " + trimSpace(b.text)
		case bot.SetSubtract:
			return s + " − " + trimSpace(b.text)
		case bot.SetAppend:
			return s + ", then " + trimSpace(b.text)
		case bot.SetPick:
			return s + " = one of " + itoa(len(bot.Choices(b.text))) + " at random"
		case bot.SetNumber:
			return s + " = a random number, " + trimSpace(b.text)
		}
		return s + " = " + trimSpace(b.text)
	case flowRead, flowDelete:
		return flowSpecs[b.kind].doc
	case flowManage:
		return flowGroupD[min(b.how, len(flowGroupD)-1)]
	case flowFile:
		return filepath.Base(b.path)
	case flowIf:
		if b.match == bot.Empty {
			return flowSubject(b.what) + " is empty"
		}
		if verb == "" {
			verb = "contains "
		}
		return flowSubject(b.what) + " " + quoted(verb)
	case flowWait:
		return itoa(b.num) + " " + strings.TrimSuffix(flowUnits[b.unit], "s") + plural(b.num)
	case flowWeb:
		_, s, _ := strings.Cut(trimSpace(b.text), "://")
		return s
	}
	return trimSpace(b.text)
}

func capital(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// flowSubject names a variable an If / Otherwise looks at.
func flowSubject(name string) string {
	switch name {
	case "text":
		return "Their message"
	case "name":
		return "Their name"
	case "button":
		return "The button pressed"
	case "chat":
		return "The chat"
	}
	return "{" + name + "}"
}

// Sizes of a block on the canvas, in dp. A path without a name leaves from
// the middle of its title, where a wire also comes in, so blocks side by
// side are joined by a straight one.
const (
	flowW    = 200
	flowHead = 44 // the title
	flowRow  = 17 // a line of what it does
	flowPath = 26 // a named path
	flowFoot = 11
)

// flowMeasure works out which blocks take two lines, at the size of the
// window: at another zoom the same text takes the same lines.
func (u *UI) flowMeasure(gtx C, f *flowForm) {
	gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(flowW-24), 1<<20)}
	for _, b := range f.blocks {
		k := flowLineKey{b.about(u), gtx.Metric.PxPerSp}
		b.tall = f.lines.get(k, func() bool {
			one := record(gtx, u.flowAbout("A", u.pal.Text, true).Layout).size.Y
			return record(gtx, u.flowAbout(k.text, u.pal.Text, true).Layout).size.Y > one*3/2
		})
	}
}

type flowLineKey struct {
	text string
	px   float32
}

func (u *UI) flowAbout(s string, col color.NRGBA, tall bool) labelStyle {
	lines := 1
	if tall {
		lines = 2
	}
	return u.label(12.5, s, col, labelOpts{maxLines: lines})
}

// height is how tall b is, in dp.
func (b *flowBlock) height() int {
	h := b.pathsTop() + flowFoot - 5
	if b.forks() {
		h += len(b.paths())*flowPath + 2
	}
	return h
}

// pathsTop is where b's named paths start, under what it does.
func (b *flowBlock) pathsTop() int {
	h := flowHead + flowRow + 5
	if b.tall {
		h += flowRow
	}
	return h
}

// size is b's size in dp.
func (b *flowBlock) size() image.Point { return image.Pt(flowW, b.height()) }

// in is where a wire comes into b, from its top left, and out where its
// i-th path leaves.
func (b *flowBlock) in() image.Point { return image.Pt(0, flowHead/2) }

func (b *flowBlock) out(i int) image.Point {
	if !b.forks() {
		return image.Pt(flowW, flowHead/2)
	}
	return image.Pt(flowW, b.pathsTop()+i*flowPath+flowPath/2)
}

// flowLook is how a block is drawn.
type flowLook struct {
	on   bool // selected, or where the wire being pulled would lead
	lit  bool // running in the chat to try it in
	lift bool // being dragged
	mark bool // it needs something
	over bool // under the pointer
}

// flowTile is a kind's icon on a tile of its group's color.
func (u *UI) flowTile(gtx C, k flowKind, size unit.Dp) D {
	sp := &flowSpecs[k]
	px, hue := gtx.Dp(size), sp.group.hue(u.pal)
	fillRRect(gtx, image.Rect(0, 0, px, px), px*2/7, mix(u.pal.Menu, hue, 0.18))
	centerIn(gtx, px, iconW(sp.ic, size*0.62, hue))
	return D{Size: image.Pt(px, px)}
}

// flowCard draws a block, but for its dots. gtx has the canvas's zoom.
func (u *UI) flowCard(gtx C, b *flowBlock, look flowLook) {
	p := u.pal
	size := image.Pt(gtx.Dp(flowW), gtx.Dp(unit.Dp(b.height())))
	r := gtx.Dp(10)
	// A start is rounder on the left, where nothing comes in.
	left := r
	if b.starts() {
		left = gtx.Dp(20)
	}
	card := func(grow int, col color.NRGBA) {
		rr := clip.RRect{Rect: image.Rectangle{Max: size}.Inset(-grow), NW: left + grow, SW: left + grow, NE: r + grow, SE: r + grow}
		paintRRect(gtx, rr, col)
	}
	hair := max(1, gtx.Dp(1))
	edge, line := mix(p.Menu, p.Text, 0.16), hair
	switch {
	case look.lit:
		card(gtx.Dp(5), faded(p.Green, 0.28))
		edge, line = p.Green, max(1, gtx.Dp(2))
	case look.on:
		edge, line = p.Green, max(1, gtx.Dp(2))
	case look.over:
		edge = mix(p.Menu, p.Text, 0.34)
	}
	if look.lift {
		// What it's held over shows through it.
		defer paint.PushOpacity(gtx.Ops, 0.84).Pop()
		t := op.Offset(image.Pt(0, gtx.Dp(6))).Push(gtx.Ops)
		card(gtx.Dp(4), p.Shadow)
		t.Pop()
	}
	card(0, edge)
	card(-line, p.Menu)

	at := func(x, y int, w layout.Widget) D {
		defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
		return w(gtx)
	}
	gtx.Constraints = layout.Constraints{Max: size}
	pad, tile := gtx.Dp(12), gtx.Dp(26)
	head := gtx.Dp(flowHead)
	at(gtx.Dp(10), (head-tile)/2, func(gtx C) D { return u.flowTile(gtx, b.kind, 26) })
	title := record(narrow(gtx, size.X-gtx.Dp(46)-gtx.Dp(32)), u.label(14, b.title(), p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
	title.at(gtx, gtx.Dp(46), (head-title.size.Y)/2)
	if look.mark {
		m := gtx.Dp(18)
		at(size.X-pad-m, (head-m)/2, iconW(icInfo, 18, p.AdminBadge))
	}
	col := p.TextSecondary
	if b.missing() != "" {
		col = p.AdminBadge
	}
	// A line's place is fixed, so the paths under it are where out says.
	at(pad, head-gtx.Dp(3), func(gtx C) D { return u.flowAbout(b.about(u), col, b.tall).Layout(narrow(gtx, size.X-2*pad)) })
	if !b.forks() {
		return
	}
	top := gtx.Dp(unit.Dp(b.pathsTop()))
	fillRect(gtx, image.Rect(pad, top-hair, size.X-pad, top), mix(p.Menu, p.Text, 0.09))
	for i, s := range b.paths() {
		l := record(narrow(gtx, size.X-2*pad-gtx.Dp(6)), u.label(12.5, s, p.Text, labelOpts{maxLines: 1}).Layout)
		l.at(gtx, size.X-pad-gtx.Dp(4)-l.size.X, gtx.Dp(unit.Dp(b.out(i).Y))-l.size.Y/2)
	}
}

// narrow is gtx for something at most w px wide.
func narrow(gtx C, w int) C {
	gtx.Constraints = layout.Constraints{Max: image.Pt(max(0, w), gtx.Constraints.Max.Y)}
	return gtx
}

// flowFields are the text fields of the selected block's form. What's
// written in them goes into the block every frame (flowBlockForm).
type flowFields struct {
	id                             int // the block they're filled from
	text, save, part, clock, count widget.Editor
	until, other, body             widget.Editor
	chats                          widget.Editor // the search for a chat
	lines                          []*widget.Editor
}

// load fills the fields from b. A field that says it already keeps its
// caret.
func (e *flowFields) load(b *flowBlock) {
	set := func(ed *widget.Editor, s string) {
		if ed.Text() != s {
			ed.SetText(s)
			ed.SetCaret(ed.Len(), ed.Len())
		}
	}
	if e.id != b.id {
		e.chats.SetText("")
	}
	e.id = b.id
	oneLine(&e.save, &e.part, &e.clock, &e.count, &e.chats, &e.until)
	set(&e.until, b.until)
	set(&e.other, b.other)
	set(&e.body, b.body)
	e.count.Filter = "0123456789"
	set(&e.text, b.text)
	set(&e.save, b.save)
	set(&e.part, b.part)
	set(&e.clock, b.clock)
	n := ""
	if b.num > 0 {
		n = itoa(b.num)
	}
	set(&e.count, n)
	e.lines = e.lines[:min(len(e.lines), len(b.lines))]
	for i, s := range b.lines {
		if i == len(e.lines) {
			e.lines = append(e.lines, newWord(s))
		}
		set(e.lines[i], s)
	}
}

// store puts what the fields say into b.
func (e *flowFields) store(b *flowBlock) {
	b.text, b.save, b.part, b.clock = e.text.Text(), e.save.Text(), e.part.Text(), e.clock.Text()
	b.until, b.other, b.body = e.until.Text(), e.other.Text(), e.body.Text()
	b.num, _ = strconv.Atoi(e.count.Text())
	b.num = min(b.num, 999)
	if len(e.lines) > 0 || len(b.lines) > 0 {
		b.lines = make([]string, len(e.lines))
		for i, ed := range e.lines {
			b.lines[i] = ed.Text()
		}
	}
}

// read takes over what was typed in the selected block's fields. focus is
// the one with the caret.
func (f *flowForm) read(focus event.Tag) {
	b := f.block(f.sel)
	if b == nil || f.fields.id != b.id {
		return
	}
	n := b.clone()
	f.fields.store(n)
	if reflect.DeepEqual(n, b) {
		return
	}
	f.step(focus)
	*b = *n
	f.trim(b)
}

// kept adds to the names in out those that the blocks before b keep: every
// block's while nothing leads to b, as it isn't known yet what will.
func (f *flowForm) kept(b *flowBlock, out ...string) []string {
	before := f.before(b)
	// By age: the blocks change places as they're clicked.
	blocks := slices.Clone(f.blocks)
	slices.SortFunc(blocks, func(a, b *flowBlock) int { return a.id - b.id })
	for _, o := range blocks {
		if len(before) > 0 && !slices.Contains(before, o.id) {
			continue
		}
		for _, s := range o.keeps() {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// before are the blocks that lead to b.
func (f *flowForm) before(b *flowBlock) []int {
	var before []int
	for next := []int{b.id}; len(next) > 0; next = next[1:] {
		for _, l := range f.links {
			if l.to == next[0] && !slices.Contains(before, l.from) {
				before, next = append(before, l.from), append(next, l.from)
			}
		}
	}
	return before
}

// flowBlockForm are the rows of a block's form: what it needs, top to
// bottom. Clicks on its choices are read as the rows are made.
func (u *UI) flowBlockForm(gtx C, f *flowForm, b *flowBlock) []layout.Widget {
	p, e := u.pal, &f.fields
	if e.id != b.id {
		e.load(b)
	}
	var rows []layout.Widget
	add := func(top, bottom unit.Dp, w layout.Widget) {
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Left: 20, Right: 20, Top: top, Bottom: bottom}.Layout(gtx, w)
		})
	}
	title := func(s string) {
		add(18, 0, u.label(13, s, p.TextSecondary, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
	}
	note := func(s string) { add(8, 0, u.label(12.5, s, p.TextSecondary, labelOpts{maxLines: 6}).Layout) }
	line := func(ed *widget.Editor, hint string) {
		add(0, 0, func(gtx C) D { return u.pollLine(gtx, ed, hint, false) })
	}
	choose := func(key string, labels []string, on int, set func(i int)) {
		key = "flow:" + key + ":"
		for i := range labels {
			if u.btn(key+itoa(i)).Clicked(gtx) && i != on {
				f.push()
				set(i)
				on = i
			}
		}
		add(8, 0, func(gtx C) D { return u.ixPills(gtx, key, labels, on) })
	}
	into := func(ed *widget.Editor) {
		vars := f.vars(b)
		for i, v := range vars {
			if u.btn("flow:var:" + itoa(i)).Clicked(gtx) {
				ed.Insert("{" + v + "}")
				u.requestFocus(ed)
			}
			vars[i] = "{" + v + "}"
		}
		add(8, 0, func(gtx C) D {
			return u.ixPillsBy(gtx, func(i int) string { return "flow:var:" + itoa(i) }, vars, -1, 11.5)
		})
	}
	variables := func() {
		into(&e.text)
		if odd := f.unknown(b); len(odd) > 0 {
			add(8, 0, func(gtx C) D {
				return u.flowNote(gtx, icInfo, p.AdminBadge, "No block before this one gives {"+strings.Join(odd, "}, {")+"}.")
			})
		}
	}
	// lines are the block's words or buttons, each to change or take out.
	lines := func(hint, next, more string, most int) {
		for i := range b.lines {
			if u.btn("flow:line:"+itoa(i)).Clicked(gtx) && len(b.lines) > 1 {
				f.dropLine(b, i)
				break
			}
		}
		if u.btn("flow:line+").Clicked(gtx) && len(b.lines) < most {
			f.addLine(b)
			u.requestFocus(e.lines[len(e.lines)-1])
		}
		for i, ed := range e.lines {
			add(0, 0, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						if i > 0 {
							hint = next
						}
						return u.pollLine(gtx, ed, hint, false)
					}),
					layout.Rigid(func(gtx C) D {
						if len(e.lines) < 2 {
							return D{}
						}
						return u.iconButton(gtx, u.btn("flow:line:"+itoa(i)), icClose, 30, 18, p.TextSecondary)
					}))
			})
		}
		if len(b.lines) < most {
			add(0, 0, func(gtx C) D { return u.ixLink(gtx, "flow:line+", more) })
		}
	}
	toggle := func(key, label string, on bool, set func(on bool)) {
		key = "flow:" + key
		if u.btn(key).Clicked(gtx) {
			f.push()
			set(!on)
			on = !on
		}
		add(14, 0, func(gtx C) D {
			return clickable(gtx, u.btn(key), func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						d := u.label(14, label, p.Text, labelOpts{maxLines: 1}).Layout(gtx)
						d.Size.X = gtx.Constraints.Max.X
						return d
					}),
					layout.Rigid(func(gtx C) D { return u.themeSwitch(gtx, key, on) }))
			})
		})
	}
	matches := func(ms []bot.Match) {
		var labels []string
		hint, at := "", 0
		for i, m := range ms {
			for _, bm := range slices.Concat(botMatches, flowMatches) {
				if bm.m == m {
					labels = append(labels, bm.label)
					if m == b.match {
						at, hint = i, bm.word
					}
				}
			}
		}
		choose("match", labels, at, func(i int) { b.match = ms[i] })
		if b.match != bot.Any && b.match != bot.Empty {
			lines(hint, "or…", "Or something else", maxFlowWords)
		}
	}

	oneChat := func(name string) {
		title(name)
		u.flowChatPick(gtx, f, b, &rows, []string{b.chat}, func(ids []string) { b.chat = append(ids, "")[0] })
	}
	look := func() { // the value it goes by
		whats := f.kept(b, "text", "name")
		for _, v := range []string{"button", "chat"} {
			if f.gives(b, v) {
				whats = append(whats, v)
			}
		}
		if !slices.Contains(whats, b.what) {
			whats = append(whats, b.what)
		}
		var labels []string
		for _, w := range whats {
			labels = append(labels, flowSubject(w))
		}
		choose("what", labels, slices.Index(whats, b.what), func(i int) { b.what = whats[i] })
	}
	keepAs := func(name, hint string) {
		title(name)
		line(&e.save, hint)
		if s := b.saves(); s != "" {
			note("Write {" + s + "} in the blocks after this one to use it.")
		}
	}

	add(16, 0, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return u.flowTile(gtx, b.kind, 36) }),
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Flexed(1, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(u.label(16, flowSpecs[b.kind].name, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
					layout.Rigid(u.label(12.5, flowSpecs[b.kind].doc, p.TextSecondary, labelOpts{maxLines: 2}).Layout))
			}))
	})
	if s := f.problem(b); s != "" {
		add(12, 0, func(gtx C) D { return u.flowNote(gtx, icInfo, p.AdminBadge, s) })
	}

	const textHint = "Message (*bold*, _italic_ work)"
	switch b.kind {
	case flowMessage:
		title("When a message")
		var ms []bot.Match
		for _, m := range botMatches {
			ms = append(ms, m.m)
		}
		matches(ms)
		title("Where")
		choose("where", []string{"Every chat", "Private chats", "Groups", "Chosen chats"}, slices.Index(flowWheres, b.where), func(i int) { b.where = flowWheres[i] })
		if b.where == bot.Chosen {
			u.flowChatPick(gtx, f, b, &rows, b.chats, func(ids []string) { b.chats = ids })
		}
		title("Who writes it")
		choose("from", []string{"Others", "Only me", "Everyone"}, slices.Index(botFroms, b.from), func(i int) { b.from = botFroms[i] })
		toggle("forme", "Only what mentions or answers me", b.forMe, func(on bool) { b.forMe = on })
		title("Then rest in that chat for")
		at, labels := -1, []string{}
		for i, r := range flowRests {
			labels = append(labels, r.label)
			if r.secs == b.cooldown {
				at = i
			}
		}
		choose("rest", labels, at, func(i int) { b.cooldown = flowRests[i].secs })
	case flowReacted:
		title("With this emoji")
		line(&e.text, "Any emoji")
		note("In the blocks after this one, {emoji} is what they reacted with, {name} who did, and {text} your message.")
	case flowJoins, flowLeaves:
		title("Which groups")
		on := 0
		if b.admin {
			on = 1
		}
		choose("admin", []string{"Every group", "Groups I administer"}, on, func(i int) { b.admin = i == 1 })
		note("In the blocks after this one, {name} is who it was, {mention} mentions them, and {chat} is the group.")
	case flowClock:
		title("At")
		line(&e.clock, "09:00")
		title("How often")
		choose("every", flowEvery, b.every, func(i int) { b.every = i })
		if b.every == bot.Weekly {
			choose("day", flowDays, b.day, func(i int) { b.day = i })
		}
		oneChat("In this chat")
	case flowSend:
		title("Text")
		line(&e.text, textHint)
		variables()
		title("To")
		choose("to", flowTos, b.to, func(i int) { b.to = i })
		if b.to == bot.ToChosen {
			u.flowChatPick(gtx, f, b, &rows, []string{b.chat}, func(ids []string) { b.chat = append(ids, "")[0] })
		}
		if b.to == bot.ToChat {
			toggle("quote", "Quote their message", b.quote, func(on bool) { b.quote = on })
		}
	case flowInteractive:
		u.flowMessageRows(gtx, f, b, add, title, note)
		if b.forks() {
			title("Stop waiting after")
			choose("patience", flowPatience, b.unit, func(i int) { b.unit = i })
		}
	case flowPoll:
		title("Question")
		line(&e.text, "Ask something")
		variables()
		title("Options")
		lines("Option", "Option", "Add an option", model.PollMaxOptions)
		toggle("multi", "Allow several answers", b.multi, func(on bool) { b.multi = on })
	case flowSnippet:
		title("Snippet")
		var names []string
		at, list := -1, u.flowSnippets()
		for i, sn := range list {
			names = append(names, sn.Name)
			if sn.ID == b.snippet {
				at = i
			}
		}
		if len(list) == 0 {
			note("You have no snippets yet. Save messages of any kind in Extra features > Snippets.")
		} else {
			choose("snippet", names, at, func(i int) { b.snippet = list[i].ID })
		}
	case flowForward:
		oneChat("To this chat")
	case flowButtons:
		title("Text")
		line(&e.text, textHint)
		variables()
		title("Buttons")
		lines("Button", "Button", "Add a button", maxFlowButtons)
		if len(b.lines) >= maxFlowButtons {
			note("WhatsApp Web takes " + itoa(maxFlowButtons) + " buttons at most.")
		}
		ic, col, s := icTick, p.Green, "Shows in every WhatsApp app"
		if !flowButtonsReach(b) {
			ic, col, s = icInfo, p.AdminBadge, "Some WhatsApp apps don't show it"
		}
		add(16, 0, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(iconW(ic, 18, col)),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Flexed(1, u.label(13, s, p.Text, labelOpts{maxLines: 2}).Layout))
		})
	case flowFile:
		title("File")
		name := "Choose a file…"
		if b.path != "" {
			name = filepath.Base(b.path)
		}
		if u.btn("flow:file").Clicked(gtx) {
			u.flowPickFile(f, b.id)
		}
		add(2, 0, func(gtx C) D { return u.ixLink(gtx, "flow:file", name) })
		title("Caption")
		line(&e.text, "Optional")
		variables()
	case flowReact:
		title("Emoji")
		choose("emoji", botEmojis, slices.Index(botEmojis, trimSpace(b.text)), func(i int) {
			b.text = botEmojis[i]
			e.load(b)
		})
		line(&e.text, "or another emoji")
	case flowAsk:
		title("Question")
		line(&e.text, "What you ask")
		variables()
		keepAs("Keep the answer as", "answer")
		title("The answer should be")
		choose("want", flowWants, b.want, func(i int) { b.want = i })
		if b.want != bot.WantAny {
			line(&e.other, b.data().Wrong(nil))
			note("It says this to any other answer, and asks at most " + itoa(bot.MaxTries) + " times. Then it goes on along No answer.")
		}
		title("Stop waiting after")
		choose("patience", flowPatience, b.unit, func(i int) { b.unit = i })
	case flowIf:
		title("Look at")
		look()
		title("Yes when it")
		matches(flowIfMatches)
	case flowWait:
		title("How long")
		line(&e.count, "2")
		choose("unit", flowUnits, b.unit, func(i int) { b.unit = i })
	case flowChoose:
		title("Look at")
		look()
		title("It goes the first way that it")
		ms, labels, at := []bot.Match{bot.Exact, bot.Contains, bot.Starts}, []string{"Is exactly", "Contains", "Starts with"}, 0
		for i, m := range ms {
			if m == b.match {
				at = i
			}
		}
		choose("match", labels, at, func(i int) { b.match = ms[i] })
		lines("Like small", "Like large", "Add a way", maxFlowWays)
	case flowHours:
		title("From")
		line(&e.clock, "09:00")
		title("Until")
		line(&e.until, "17:00")
		title("On")
		for d := range flowDays {
			if u.btn("flow:days:" + itoa(d)).Clicked(gtx) {
				f.push()
				if b.days ^= 1 << d; b.days == 127 {
					b.days = 0
				}
			}
		}
		add(8, 0, func(gtx C) D { return u.flowDayPills(gtx, b.days) })
		if b.days == 0 {
			note("Every day. Click days to choose only some.")
		}
	case flowRepeat:
		title("How many times")
		line(&e.count, "3")
		note("Lead the last block of “Each time” back to this one. {turn} says which time it is.")
	case flowRandom:
		title("Among")
		var labels []string
		for i := 2; i <= maxFlowRandom; i++ {
			labels = append(labels, itoa(i)+" ways")
		}
		choose("ways", labels, max(b.num, 2)-2, func(i int) {
			b.num = i + 2
			f.trim(b)
			e.load(b)
		})
	case flowSet:
		keepAs("Name", "count")
		title("Change")
		choose("how", flowHows, min(b.how, len(flowHows)-1), func(i int) { b.how = i })
		switch b.how {
		case bot.SetPick:
			line(&e.text, "What to pick from, one a line")
			note("Write \\n where one of them goes on in a new line.")
		case bot.SetNumber:
			line(&e.text, "1 to 100")
		default:
			line(&e.text, "Value")
		}
		variables()
		title("Remember it for")
		choose("keep", flowKeeps, b.keep, func(i int) { b.keep = i })
		if b.keep != bot.KeepNow {
			note("It's there the next time the flow runs, too.")
		}
	case flowRead, flowDelete:
	case flowManage:
		title("What to do")
		choose("group", flowGroupD, b.how, func(i int) { b.how = i })
		note("You have to be an admin of the group.")
	case flowWeb:
		title("Address")
		line(&e.text, "https://example.com/menu.json")
		variables()
		on := 0
		if b.post {
			on = 1
		}
		choose("post", []string{"Read it", "Send to it"}, on, func(i int) { b.post = i == 1 })
		if b.post {
			line(&e.body, `What it sends, like {"name": "{name}"}`)
		}
		title("Take only")
		line(&e.part, "today.price (optional)")
		keepAs("Keep it as", "result")
	case flowCode:
		title("Code")
		add(8, 0, func(gtx C) D {
			return background(gtx, codeBox(p), 8, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.UniformInset(10).Layout(gtx, func(gtx C) D { return u.codeEditor(gtx, &e.text) })
			})
		})
		note("ctx has text, args, sender, chat, reply(), send(), react() and sock. ctx.vars has this flow's values, which it can change.")
		keepAs("Keep what it returns as", "Optional")
		if k := b.saves(); k != "" && !flowReturns(b.text, k) {
			add(10, 0, func(gtx C) D {
				return u.flowNote(gtx, icInfo, p.AdminBadge, "The code returns nothing, so {"+k+"} stays empty. Write return before what it should keep.")
			})
		}
	}

	if u.btn("flow:delete").Clicked(gtx) {
		f.push()
		f.remove(b.id)
	}
	add(22, 24, func(gtx C) D {
		c := u.btn("flow:delete")
		return clickable(gtx, c, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(iconW(icDelete, 18, p.Danger)),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(u.label(13.5, "Delete this block", mix(p.Danger, p.Text, 0.25*u.hover(gtx, c)), labelOpts{weight: font.Medium}).Layout))
		})
	})
	return rows
}

// flowNote is a line of advice on a tint of its color.
func (u *UI) flowNote(gtx C, ic *icon.Icon, col color.NRGBA, s string) D {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return background(gtx, mix(u.pal.Dialog, col, 0.12), 8, func(gtx C) D {
		return layout.Inset{Left: 10, Right: 10, Top: 7, Bottom: 7}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(iconW(ic, 17, col)),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Flexed(1, u.label(13, s, u.pal.Text, labelOpts{maxLines: 3}).Layout))
		})
	})
}

// flowChatPick are the chats picked, each to take out, or a search for one.
// More than one may be picked where set takes them.
func (u *UI) flowChatPick(gtx C, f *flowForm, b *flowBlock, rows *[]layout.Widget, picked []string, set func([]string)) {
	one := b.kind != flowMessage
	put := func(ids []string) {
		f.push()
		set(ids)
		f.fields.chats.SetText("")
	}
	picked = slices.DeleteFunc(slices.Clone(picked), func(s string) bool { return s == "" })
	for i := range picked {
		key := "flow:unchat:" + itoa(i)
		if u.btn(key).Clicked(gtx) {
			picked = slices.Delete(slices.Clone(picked), i, i+1)
			put(picked)
			break
		}
	}
	for i, id := range picked {
		*rows = append(*rows, func(gtx C) D { return u.botChatRow(gtx, "flow:unchat:"+itoa(i), id, icClose) })
	}
	if one && len(picked) > 0 {
		return
	}
	*rows = append(*rows, func(gtx C) D {
		return layout.Inset{Left: 20, Right: 20}.Layout(gtx, func(gtx C) D {
			return u.pollLine(gtx, &f.fields.chats, "Search a chat", false)
		})
	})
	q, n := strings.ToLower(trimSpace(f.fields.chats.Text())), 0
	for _, c := range u.chats {
		if q == "" || n == 5 {
			break
		}
		if c.Locked || slices.Contains(picked, c.ID) || !strings.Contains(strings.ToLower(c.Name), q) {
			continue
		}
		n++
		key := "flow:chat:" + c.ID
		if u.btn(key).Clicked(gtx) {
			put(append(picked, c.ID))
			break
		}
		*rows = append(*rows, func(gtx C) D { return u.botChatRow(gtx, key, c.ID, icAdd) })
	}
}

// flowDayPills are the weekdays, those picked green. None is every day.
func (u *UI) flowDayPills(gtx C, days int) D {
	p := u.pal
	n := len(flowDays)
	w, gap := gtx.Constraints.Max.X, gtx.Dp(4)
	each, h := (w-gap*(n-1))/n, gtx.Dp(30)
	for d, name := range flowDays {
		c := u.btn("flow:days:" + itoa(d))
		bg, fg := mix(p.Dialog, p.Hover, 1), p.TextSecondary
		if days&(1<<d) != 0 {
			bg, fg = mix(p.Dialog, p.Green, 0.22), p.Green
		}
		t := op.Offset(image.Pt(d*(each+gap), 0)).Push(gtx.Ops)
		clickable(narrow(gtx, each), c, func(gtx C) D {
			fillRRect(gtx, image.Rect(0, 0, each, h), h/2, mix(bg, p.Text, 0.06*u.hover(gtx, c)))
			l := record(gtx, u.label(11.5, name, fg, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
			l.at(gtx, (each-l.size.X)/2, (h-l.size.Y)/2)
			return D{Size: image.Pt(each, h)}
		})
		t.Pop()
	}
	return D{Size: image.Pt(w, h)}
}

// flowReturned finds a return with something after it on its line:
// JavaScript ends a bare one there.
var flowReturned = regexp.MustCompile(`\breturn\b[ \t]*[^\s;}]`)

// flowReturns reports whether code looks like it gives k a value.
func flowReturns(code, k string) bool {
	return flowReturned.MatchString(code) || strings.Contains(code, "vars."+k) || strings.Contains(code, "vars[")
}

// flowMatches are the ways an If / Otherwise compares that a rule has not.
var flowMatches = []struct {
	m           bot.Match
	label, hint string
	word        string
}{
	{bot.Greater, "Is more than", "", "A number"},
	{bot.Less, "Is less than", "", "A number"},
	{bot.Empty, "Is empty", "", ""},
}

// vars are the variables a text of b can have.
func (f *flowForm) vars(b *flowBlock) []string {
	out := []string{"name", "first", "text", "args"}
	for _, v := range []string{"button", "emoji", "place", "map"} {
		if f.gives(b, v) {
			out = append(out, v)
		}
	}
	return f.kept(b, append(out, "mention", "chat", "time", "date", "greeting")...)
}

// unknown are the values b's text asks for that nothing before it gives:
// mistyped, most often.
func (f *flowForm) unknown(b *flowBlock) []string {
	names := slices.DeleteFunc(bot.Names(b.text), bot.Known)
	if len(names) == 0 {
		return nil
	}
	have, before := f.kept(b), f.before(b)
	return slices.DeleteFunc(names, func(n string) bool {
		return slices.Contains(have, n) || slices.ContainsFunc(before, func(id int) bool {
			o := f.block(id)
			return o != nil && o.data().SetsVar(n)
		})
	})
}

// gives reports whether something before b gives a variable of its own: a
// button pressed, a place sent or a reaction.
func (f *flowForm) gives(b *flowBlock, v string) bool {
	for _, id := range f.before(b) {
		o := f.block(id)
		switch {
		case o == nil:
		case v == "button" && (o.kind == flowButtons || o.kind == flowInteractive &&
			slices.ContainsFunc(o.msg.Answers(), func(a model.IxAnswer) bool { return a.Form == nil })),
			v == "emoji" && o.kind == flowReacted,
			(v == "place" || v == "map") && o.kind == flowInteractive &&
				slices.ContainsFunc(o.msg.Answers(), func(a model.IxAnswer) bool { return a.Place }):
			return true
		}
	}
	return false
}

// flowSnippets are the saved messages, read once the editor needs them.
func (u *UI) flowSnippets() []model.Snippet {
	f := u.dialog.flow
	if f == nil {
		return nil
	}
	if !f.asked {
		f.asked = true
		b := u.backend
		u.slashDo(func() func() {
			list, _ := b.Snippets()
			return func() { f.snippets = list }
		})
	}
	return f.snippets
}

// flowPickFile asks for the file a Send file sends.
func (u *UI) flowPickFile(f *flowForm, id int) {
	u.slashDo(func() func() {
		paths, err := openFiles("Choose the file it sends", false)
		return func() {
			if b := f.block(id); b != nil && err == nil && len(paths) > 0 {
				f.push()
				b.path = paths[0]
			}
		}
	})
}

// flowButtonsReach reports whether every WhatsApp app shows b's buttons.
func flowButtonsReach(b *flowBlock) bool {
	d := model.InteractiveDraft{Type: model.IxTypeButtons, Body: b.text}
	for i, s := range b.lines {
		d.Buttons = append(d.Buttons, model.IxButton{Kind: model.IxQuickReply, Label: s, ID: itoa(i + 1)})
	}
	r, g := d.Reach(false), d.Reach(true)
	return r.Full() && g.Full()
}
