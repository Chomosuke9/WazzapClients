package ui

import (
	"cmp"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// The Bot builder's dialog. A rule is a form on the left (when, where, who
// and what it does) beside a chat to try it in, where nothing is sent. A
// JavaScript bot is its code beside what it logs.

// stepNames are the steps as the builder calls them.
var stepNames = map[bot.StepKind]string{bot.Reply: "Reply", bot.Send: "Send a message", bot.React: "React", bot.File: "Send a file",
	bot.Snippet: "Send a snippet", bot.Wait: "Wait", bot.MarkRead: "Mark as read", bot.Code: "Run JavaScript"}

var stepIcons = map[bot.StepKind]*icon.Icon{bot.Reply: icReply, bot.Send: icSend, bot.React: icReact, bot.File: icDocument,
	bot.Snippet: icEditNote, bot.Wait: icClock, bot.MarkRead: icTicks, bot.Code: icTerminal}

// botMatches are the ways to match, with how each is explained.
var botMatches = []struct {
	m           bot.Match
	label, hint string
	word        string // the hint in an empty line
}{
	{bot.Contains, "Contains", "The words can be anywhere in the message.", "Words, like price"},
	{bot.Exact, "Is exactly", "The message is these words and nothing else.", "The whole message, like hello"},
	{bot.Starts, "Starts with", "What follows the words is in {args}.", "Its start, like order"},
	{bot.Command, "Is a command", "The first word, like !menu. The words after it are {arg1}, {arg2}…", "Command, like !menu"},
	{bot.Regex, "Fits a pattern", "A regular expression. Its groups are {arg1}, {arg2}…", `Pattern, like ^order (\d+)$`},
	{bot.Any, "Any message", "Every message runs it, so keep an eye on where and how often.", ""},
}

var (
	botWheres = []bot.Where{bot.Everywhere, bot.Private, bot.Groups, bot.Chosen}
	botFroms  = []bot.From{bot.Others, bot.Me, bot.Everyone}
	botRests  = []struct {
		label string
		secs  int
	}{{"No rest", 0}, {"10 seconds", 10}, {"1 minute", 60}, {"10 minutes", 600}, {"1 hour", 3600}, {"1 day", 86400}}
	botEmojis = []string{"👍", "❤️", "😂", "🙏", "👋", "✅", "👀", "🔥"}
)

// maxBotWords is how many lines of words a rule may have, and maxBotSteps
// how many steps.
const (
	maxBotWords = 20
	maxBotSteps = 20
)

// botForm is a bot being made or changed.
type botForm struct {
	was  bot.Bot // as it was saved, or as the form opened
	key  string  // its place in UI.botDrafts
	id   string
	on   bool
	path string
	// origin is the file of this computer it was imported from.
	origin string
	name   widget.Editor

	// A rule's. rule is nil for a JavaScript bot.
	rule       *bot.Rule // the choices; words and steps are in the editors
	words      []*widget.Editor
	chatSearch widget.Editor
	steps      []*botStep
	try        widget.Editor
	me         string
	snippets   []model.Snippet

	// A JavaScript bot's.
	code    widget.Editor
	source  string // the code when it's too long to edit here
	demoLog []bot.Line

	form, side widget.List
	checked    string // the code last checked, and what's wrong with it
	checkErr   error
}

type botStep struct {
	kind       bot.StepKind
	text, secs widget.Editor
	path       string
	id         int64
}

func newBotStep(s bot.Step) *botStep {
	st := &botStep{kind: s.Kind, path: s.Path, id: s.ID}
	st.text.SetText(s.Text)
	oneLine(&st.secs)
	st.secs.Filter = "0123456789"
	st.secs.SetText(itoa(max(s.Seconds, 1)))
	return st
}

func newWord(s string) *widget.Editor {
	ed := &widget.Editor{}
	oneLine(ed)
	ed.SetText(s)
	return ed
}

// openBot opens the builder with a bot: one of the user's, or a new one
// (without an ID) to start from. What was changed and not saved is there
// again.
func (u *UI) openBot(x bot.Bot) {
	if x.Flow != nil {
		u.openBotFlow(x)
		return
	}
	key := x.ID
	if key == "" {
		key = "new:" + x.Name
	}
	f := u.botDrafts[key]
	if f == nil {
		f = &botForm{was: x, key: key, id: x.ID, on: x.On, path: x.Path}
		oneLine(&f.name, &f.chatSearch, &f.try)
		f.name.SetText(x.Name)
		if x.Rule != nil {
			r := *x.Rule
			r.Chats = slices.Clone(r.Chats)
			f.rule = &r
			for _, w := range r.Words {
				f.words = append(f.words, newWord(w))
			}
			for _, s := range r.Steps {
				f.steps = append(f.steps, newBotStep(s))
			}
		} else {
			f.setCode(x.Source)
		}
		f.was = f.bot() // as the form writes it
	}
	if f.origin == "" && f.rule == nil && f.id != "" {
		f.origin = u.bots.Origin(f.id)
	}
	delete(u.botDrafts, key)
	f.form.Axis, f.side.Axis = layout.Vertical, layout.Vertical
	f.side.ScrollToEnd = f.rule == nil
	if a := u.backend.Account(); a != nil {
		f.me = a.Name
	}
	u.dialog = dialogState{kind: dialogBot, bot: f}
	switch {
	case x.Name == "":
		u.requestFocus(&f.name)
	case f.rule == nil && f.source == "":
		u.requestFocus(&f.code)
	}
	if f.rule != nil {
		b := u.backend
		u.slashDo(func() func() {
			list, _ := b.Snippets()
			return func() { f.snippets = list }
		})
	}
}

func (f *botForm) setCode(src string) {
	if f.source = ""; len(src) > maxBotEdit {
		f.source = src
		return
	}
	f.code.SetText(src)
}

// bot is what the form holds.
func (f *botForm) bot() bot.Bot {
	x := bot.Bot{ID: f.id, Name: trimSpace(f.name.Text()), On: f.on, Path: f.path}
	if f.rule == nil {
		if x.Source = f.source; x.Source == "" {
			x.Source = f.code.Text()
		}
		return x
	}
	r := *f.rule
	r.Words, r.Steps = nil, nil
	for _, w := range f.words {
		if s := trimSpace(w.Text()); s != "" && r.Match != bot.Any {
			r.Words = append(r.Words, s)
		}
	}
	if r.Where != bot.Chosen || len(r.Chats) == 0 {
		r.Chats = nil
	}
	for _, st := range f.steps {
		s := bot.Step{Kind: st.kind}
		switch st.kind {
		case bot.Reply, bot.Send, bot.React, bot.Code:
			s.Text = st.text.Text()
		case bot.File:
			s.Path, s.Text = st.path, st.text.Text()
		case bot.Snippet:
			s.ID = st.id
		case bot.Wait:
			s.Seconds, _ = strconv.Atoi(st.secs.Text())
		}
		r.Steps = append(r.Steps, s)
	}
	x.Rule = &r
	return x
}

// check is what's wrong with the bot. Code is only read again once it
// changed.
func (f *botForm) check(x *bot.Bot) error {
	if x.Rule != nil && !slices.ContainsFunc(x.Rule.Steps, func(s bot.Step) bool { return s.Kind == bot.Code }) || x.Name == "" {
		return x.Check()
	}
	key := x.Source
	if x.Rule != nil {
		key = botKey(x)
	}
	if key != f.checked || f.checked == "" {
		f.checked, f.checkErr = key, x.Check()
	}
	return f.checkErr
}

func botKey(x *bot.Bot) string {
	r := x.Rule
	key := string(r.Match) + string(r.Where) + strings.Join(r.Words, "\n") + "\x00" + strings.Join(r.Chats, "\n")
	for _, s := range r.Steps {
		key += "\x00" + string(s.Kind) + s.Text + s.Path + itoa(s.Seconds) + itoa(int(s.ID))
	}
	return key
}

// keepBotDraft keeps a form closed with changes in it, so nothing written
// is lost by a click beside the dialog.
func (u *UI) keepBotDraft(f *botForm) {
	if reflect.DeepEqual(f.bot(), f.was) {
		return
	}
	if u.botDrafts == nil {
		u.botDrafts = map[string]*botForm{}
	}
	u.botDrafts[f.key] = f
	u.toast("Not saved. Your changes are there when you open it again.")
}

// botPanel is the dialog.
func (u *UI) botPanel(gtx C) D {
	f := u.dialog.bot
	p := u.pal
	open := u.dialog.isOpen()
	if u.btn("bot:close").Clicked(gtx) {
		u.closeDialog()
	}
	if u.btn("bot:active").Clicked(gtx) {
		f.on = !f.on
	}
	if f.rule != nil && open {
		u.ruleClicks(gtx, f)
	}
	x := f.bot()
	problem := f.check(&x)
	dirty := !reflect.DeepEqual(x, f.was)
	if u.btn("bot:save").Clicked(gtx) && open {
		if x.Name == "" {
			problem = x.Check()
		}
		if problem != nil && (x.On || x.Name == "") {
			u.toast(problem.Error())
		} else if id, err := u.saveBot(x); err != nil {
			u.toast(err.Error())
		} else {
			x.ID = id
			f.id, f.key, f.was = id, id, x
			dirty = false
			if f.rule != nil {
				u.closeDialog()
			}
		}
	}
	if u.btn("bot:discard").Clicked(gtx) && open && dirty {
		u.openBot(f.was)
		u.dialog.anim.snap(true)
		return u.botPanel(gtx)
	}
	if u.btn("bot:delete").Clicked(gtx) && open && f.id != "" {
		id := f.id
		u.keepBotDraft(f) // for when it's kept after all
		u.toastMsg.until = time.Time{}
		u.confirm("Delete "+cmp.Or(f.was.Name, "this bot")+"?", "The bot goes, and what it kept in its folder. This can't be undone.",
			dialogButton{label: "Delete", danger: true, run: func() {
				u.bots.Remove(id)
				delete(u.botDrafts, id)
				u.settings.stale = true
			}})
		return D{}
	}
	if u.btn("bot:reload").Clicked(gtx) && open && f.origin != "" {
		u.reloadBot(f)
	}
	if u.btn("bot:folder").Clicked(gtx) && open && f.id != "" {
		u.botFolder(f)
	}
	if u.btn("bot:clear").Clicked(gtx) && f.id != "" {
		u.bots.ClearLog(f.id)
	}

	w := min(gtx.Dp(1120), gtx.Constraints.Max.X-gtx.Dp(32))
	h := min(gtx.Dp(840), gtx.Constraints.Max.Y-gtx.Dp(48))
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	defer clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(16)).Push(gtx.Ops).Pop()
	left := w * 11 / 20
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.botHeader(gtx, f) }),
		layout.Rigid(func(gtx C) D { return u.botLine(gtx) }),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints = layout.Exact(image.Pt(left, gtx.Constraints.Max.Y))
					if f.rule == nil {
						return u.botCode(gtx, f)
					}
					rows := u.ruleRows(f, &x)
					return u.scrollList(gtx, &f.form, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
				}),
				layout.Rigid(func(gtx C) D {
					sz := image.Pt(max(1, gtx.Dp(1)), gtx.Constraints.Max.Y)
					fillRect(gtx, image.Rectangle{Max: sz}, p.Divider)
					return D{Size: sz}
				}),
				layout.Flexed(1, func(gtx C) D {
					if f.rule == nil {
						return u.botLog(gtx, f)
					}
					return u.ruleTry(gtx, f, &x)
				}),
			)
		}),
		layout.Rigid(func(gtx C) D { return u.botLine(gtx) }),
		layout.Rigid(func(gtx C) D { return u.botFooter(gtx, f, problem, dirty) }),
	)
}

func (u *UI) botLine(gtx C) D {
	sz := image.Pt(gtx.Constraints.Max.X, max(1, gtx.Dp(1)))
	fillRect(gtx, image.Rectangle{Max: sz}, u.pal.Divider)
	return D{Size: sz}
}

// botHeader has the bot's name, to write in, and its switch.
func (u *UI) botHeader(gtx C, f *botForm) D {
	p := u.pal
	hint := "Name this bot"
	return vcenter(gtx, gtx.Dp(68), func(gtx C) D {
		return layout.Inset{Left: 12, Right: 24}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("bot:close"), icClose, 40, 24, p.IconStrong) }),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Flexed(1, func(gtx C) D {
					e := u.editor(&f.name, hint)
					e.TextSize, e.Color, e.HintColor, e.Font.Weight = 18, p.Text, p.TextSecondary, font.Medium
					d := e.Layout(gtx)
					d.Size.X = gtx.Constraints.Max.X
					return d
				}),
				layout.Rigid(layout.Spacer{Width: 16}.Layout),
				layout.Rigid(func(gtx C) D {
					return clickable(gtx, u.btn("bot:active"), func(gtx C) D {
						return layout.UniformInset(6).Layout(gtx, func(gtx C) D {
							txt := "Off"
							if f.on {
								txt = "On"
							}
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(u.label(14, txt, p.TextSecondary, labelOpts{weight: font.Medium}).Layout),
								layout.Rigid(layout.Spacer{Width: 10}.Layout),
								layout.Rigid(func(gtx C) D { return u.themeSwitch(gtx, "bot:active", f.on) }),
							)
						})
					})
				}),
			)
		})
	})
}

// botFooter says what's missing, beside the buttons.
func (u *UI) botFooter(gtx C, f *botForm, problem error, dirty bool) D {
	p := u.pal
	text, col := "", p.TextSecondary
	switch {
	case problem != nil:
		text = problem.Error()
		if f.rule == nil {
			col = p.Danger
		}
	case dirty:
		text = "Not saved yet"
	case f.id != "":
		if b := u.bots.Find(f.id); b != nil {
			text, col = u.botStatus(b)
		}
	}
	var btns []layout.FlexChild
	add := func(key string, b dialogButton) {
		btns = append(btns, layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(func(gtx C) D { return u.dialogButton(gtx, key, b) }))
	}
	if f.id != "" {
		add("bot:delete", dialogButton{label: "Delete", flat: true})
	}
	if dirty && f.id != "" {
		add("bot:discard", dialogButton{label: "Undo changes"})
	}
	if f.origin != "" {
		add("bot:reload", dialogButton{label: "Reload file"})
	}
	label := "Save"
	if f.rule == nil {
		label = "Save and run"
		if !f.on {
			label = "Save"
		}
	}
	add("bot:save", dialogButton{label: label, primary: true, disabled: problem != nil && f.on || !dirty && f.id != ""})
	return vcenter(gtx, gtx.Dp(72), func(gtx C) D {
		return layout.Inset{Left: 24, Right: 20}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, append([]layout.FlexChild{
				layout.Flexed(1, func(gtx C) D {
					d := u.label(14, text, col, labelOpts{maxLines: 2}).Layout(gtx)
					d.Size.X = gtx.Constraints.Max.X
					return d
				}),
			}, btns...)...)
		})
	})
}

// ruleClicks handles the form's buttons.
func (u *UI) ruleClicks(gtx C, f *botForm) {
	r := f.rule
	for i, m := range botMatches {
		if u.btn("bot:m:" + itoa(i)).Clicked(gtx) {
			r.Match = m.m
			if m.m != bot.Any && len(f.words) == 0 {
				f.words = []*widget.Editor{newWord("")}
			}
		}
	}
	for i := range botWheres {
		if u.btn("bot:w:" + itoa(i)).Clicked(gtx) {
			r.Where = botWheres[i]
		}
	}
	for i := range botFroms {
		if u.btn("bot:f:" + itoa(i)).Clicked(gtx) {
			r.From = botFroms[i]
		}
	}
	for i := range botRests {
		if u.btn("bot:r:" + itoa(i)).Clicked(gtx) {
			r.Cooldown = botRests[i].secs
		}
	}
	if u.btn("bot:case").Clicked(gtx) {
		r.Case = !r.Case
	}
	if u.btn("bot:addword").Clicked(gtx) && len(f.words) < maxBotWords {
		f.words = append(f.words, newWord(""))
		u.requestFocus(f.words[len(f.words)-1])
	}
	for i := 0; i < len(f.words); i++ {
		if u.btn("bot:word:"+itoa(i)).Clicked(gtx) && len(f.words) > 1 {
			f.words = slices.Delete(f.words, i, i+1)
			i--
		}
	}
	for _, id := range slices.Clone(r.Chats) {
		if u.btn("bot:unchat:" + id).Clicked(gtx) {
			r.Chats = slices.DeleteFunc(r.Chats, func(c string) bool { return c == id })
		}
	}
	for _, c := range u.botChats(f) {
		if u.btn("bot:chat:" + c.ID).Clicked(gtx) {
			r.Chats = append(r.Chats, c.ID)
			f.chatSearch.SetText("")
		}
	}
	for i, k := range bot.Kinds {
		if u.btn("bot:add:"+itoa(i)).Clicked(gtx) && len(f.steps) < maxBotSteps {
			s := bot.Step{Kind: k, Seconds: 2}
			switch k {
			case bot.React:
				s.Text = botEmojis[0]
			case bot.Code:
				s.Text = "await ctx.reply(\"You wrote: \" + ctx.text);"
			}
			st := newBotStep(s)
			f.steps = append(f.steps, st)
			if k == bot.Reply || k == bot.Send {
				u.requestFocus(&st.text)
			}
		}
	}
	for i := 0; i < len(f.steps); i++ {
		st, key := f.steps[i], "bot:s:"+itoa(i)+":"
		if u.btn(key+"up").Clicked(gtx) && i > 0 {
			f.steps[i-1], f.steps[i] = f.steps[i], f.steps[i-1]
		}
		if u.btn(key+"down").Clicked(gtx) && i+1 < len(f.steps) {
			f.steps[i+1], f.steps[i] = f.steps[i], f.steps[i+1]
		}
		for j, v := range bot.Variables {
			if u.btn(key + "v:" + itoa(j)).Clicked(gtx) {
				st.text.Insert("{" + v.Name + "}")
				u.requestFocus(&st.text)
			}
		}
		for j, e := range botEmojis {
			if u.btn(key + "e:" + itoa(j)).Clicked(gtx) {
				st.text.SetText(e)
			}
		}
		for _, s := range f.snippets {
			if u.btn(key + "n:" + strconv.FormatInt(s.ID, 10)).Clicked(gtx) {
				st.id = s.ID
			}
		}
		if u.btn(key + "file").Clicked(gtx) {
			u.slashDo(func() func() {
				paths, err := openFiles("Choose the file it sends", false)
				return func() {
					if err == nil && len(paths) > 0 {
						st.path = paths[0]
					}
				}
			})
		}
		if u.btn(key + "del").Clicked(gtx) {
			f.steps = slices.Delete(f.steps, i, i+1)
			i--
		}
	}
}

// botChats are the chats that fit what's typed under Chosen chats.
func (u *UI) botChats(f *botForm) []*model.Chat {
	q := strings.ToLower(trimSpace(f.chatSearch.Text()))
	if q == "" || f.rule.Where != bot.Chosen {
		return nil
	}
	var out []*model.Chat
	for _, c := range u.chats {
		if !c.Locked && strings.Contains(strings.ToLower(c.Name), q) && !slices.Contains(f.rule.Chats, c.ID) {
			if out = append(out, c); len(out) == 5 {
				break
			}
		}
	}
	return out
}

// ruleRows are the form's rows, top to bottom.
func (u *UI) ruleRows(f *botForm, x *bot.Bot) []layout.Widget {
	p, r := u.pal, f.rule
	inset := func(top, bottom int, w layout.Widget) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: unit.Dp(top), Bottom: unit.Dp(bottom)}.Layout(gtx, w)
		}
	}
	heading := func(s, aside string) layout.Widget {
		return inset(20, 8, func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Flexed(1, u.label(16, s, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
				layout.Rigid(u.label(13, aside, p.TextSecondary, labelOpts{maxLines: 1}).Layout))
		})
	}
	pills := func(prefix string, labels []string, on int) layout.Widget {
		return inset(0, 4, func(gtx C) D { return u.ixPills(gtx, prefix, labels, on) })
	}
	note := func(s string) layout.Widget {
		return inset(4, 2, u.label(13, s, p.TextSecondary, labelOpts{maxLines: 3}).Layout)
	}

	at := 0
	var labels []string
	for i, m := range botMatches {
		labels = append(labels, m.label)
		if m.m == r.Match {
			at = i
		}
	}
	rows := []layout.Widget{heading("When a message", ""), pills("bot:m:", labels, at), note(botMatches[at].hint)}
	if r.Match != bot.Any {
		for i, w := range f.words {
			rows = append(rows, inset(0, 0, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						hint := botMatches[at].word
						if i > 0 {
							hint = "or…"
						}
						return u.pollLine(gtx, w, hint, false)
					}),
					layout.Rigid(func(gtx C) D {
						if len(f.words) < 2 {
							return D{}
						}
						return u.iconButton(gtx, u.btn("bot:word:"+itoa(i)), icClose, 30, 18, p.TextSecondary)
					}))
			}))
		}
		rows = append(rows, inset(4, 0, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.ixLink(gtx, "bot:addword", "Or something else") }),
				layout.Rigid(func(gtx C) D {
					return clickable(gtx, u.btn("bot:case"), func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(u.label(13.5, "Match capitals", p.TextSecondary, labelOpts{}).Layout),
							layout.Rigid(layout.Spacer{Width: 8}.Layout),
							layout.Rigid(func(gtx C) D { return u.themeSwitch(gtx, "bot:case", r.Case) }))
					})
				}))
		}))
	}

	rows = append(rows, heading("Where", ""), pills("bot:w:", []string{"Every chat", "Private chats", "Groups", "Chosen chats"}, slices.Index(botWheres, r.Where)))
	if r.Where == bot.Chosen {
		for _, id := range r.Chats {
			rows = append(rows, func(gtx C) D { return u.botChatRow(gtx, "bot:unchat:"+id, id, icClose) })
		}
		rows = append(rows, inset(0, 0, func(gtx C) D { return u.pollLine(gtx, &f.chatSearch, "Search a chat to add", false) }))
		for _, c := range u.botChats(f) {
			rows = append(rows, func(gtx C) D { return u.botChatRow(gtx, "bot:chat:"+c.ID, c.ID, icAdd) })
		}
	}
	rows = append(rows, heading("Who writes it", ""), pills("bot:f:", []string{"Others", "Only me", "Everyone"}, slices.Index(botFroms, r.From)))
	rests, on := []string{}, -1
	for i, c := range botRests {
		rests = append(rests, c.label)
		if c.secs == r.Cooldown {
			on = i
		}
	}
	rows = append(rows, heading("Then rest in that chat for", ""), pills("bot:r:", rests, on),
		heading("Do this", itoa(len(f.steps))+" step"+plural(len(f.steps))))
	for i, st := range f.steps {
		rows = append(rows, func(gtx C) D { return u.botStepCard(gtx, f, st, i) })
	}
	var kinds []string
	for _, k := range bot.Kinds {
		kinds = append(kinds, "+ "+stepNames[k])
	}
	return append(rows, inset(10, 24, func(gtx C) D { return u.ixPills(gtx, "bot:add:", kinds, -1) }))
}

// botChatRow is a chat to add to the chosen ones, or take out.
func (u *UI) botChatRow(gtx C, key, id string, ic *icon.Icon) D {
	p := u.pal
	name, group := id, false
	if c := u.chatByID(id); c != nil {
		name, group = c.Name, c.IsGroup
	}
	c := u.btn(key)
	return clickable(gtx, c, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return background(gtx, mix(p.Dialog, p.Hover, u.hover(gtx, c)), 0, func(gtx C) D {
			return vcenter(gtx, gtx.Dp(46), func(gtx C) D {
				return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.avatar(gtx, id, name, group, 30) }),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(1, func(gtx C) D {
							d := u.label(15, name, p.Text, labelOpts{maxLines: 1}).Layout(gtx)
							d.Size.X = gtx.Constraints.Max.X
							return d
						}),
						layout.Rigid(iconW(ic, 20, p.TextSecondary)))
				})
			})
		})
	})
}

// botStepCard is a step: what it is, and what it needs.
func (u *UI) botStepCard(gtx C, f *botForm, st *botStep, i int) D {
	p := u.pal
	key := "bot:s:" + itoa(i) + ":"
	parts := []layout.Widget{func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(iconW(stepIcons[st.kind], 19, p.Green)),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Flexed(1, func(gtx C) D {
				d := u.label(14.5, stepNames[st.kind], p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout(gtx)
				d.Size.X = gtx.Constraints.Max.X
				return d
			}),
			layout.Rigid(func(gtx C) D {
				if i == 0 {
					return D{}
				}
				sz := gtx.Dp(30) // the chevron turned over points up
				c := f32.Pt(float32(sz)/2, float32(sz)/2)
				defer op.Affine(f32.Affine2D{}.Rotate(c, math.Pi)).Push(gtx.Ops).Pop()
				return u.iconButton(gtx, u.btn(key+"up"), icChevron, 30, 20, p.TextSecondary)
			}),
			layout.Rigid(func(gtx C) D {
				if i == len(f.steps)-1 {
					return D{}
				}
				return u.iconButton(gtx, u.btn(key+"down"), icChevron, 30, 20, p.TextSecondary)
			}),
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn(key+"del"), icClose, 30, 18, p.TextSecondary) }))
	}}
	variables := func(gtx C) D {
		var names []string
		for _, v := range bot.Variables {
			names = append(names, "{"+v.Name+"}")
		}
		return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
			return u.ixPillsBy(gtx, func(j int) string { return key + "v:" + itoa(j) }, names, -1, 11.5)
		})
	}
	small := func(s string) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Top: 6}.Layout(gtx, u.label(12.5, s, p.TextSecondary, labelOpts{maxLines: 4}).Layout)
		}
	}
	switch st.kind {
	case bot.Reply, bot.Send:
		parts = append(parts, func(gtx C) D { return u.pollLine(gtx, &st.text, "Message (*bold*, _italic_ work)", false) }, variables)
	case bot.React:
		parts = append(parts, func(gtx C) D {
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
				return u.ixPills(gtx, key+"e:", botEmojis, slices.Index(botEmojis, trimSpace(st.text.Text())))
			})
		}, func(gtx C) D { return u.pollLine(gtx, &st.text, "or another emoji", false) })
	case bot.File:
		name := "Choose a file…"
		if st.path != "" {
			name = bot.Base(st.path)
		}
		parts = append(parts, func(gtx C) D {
			return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D { return u.ixLink(gtx, key+"file", name) })
		}, func(gtx C) D { return u.pollLine(gtx, &st.text, "Caption (optional)", false) })
	case bot.Snippet:
		if len(f.snippets) == 0 {
			parts = append(parts, small("You have no snippets yet. Save messages of any kind in Extra features > Snippets."))
			break
		}
		var names []string
		on := -1
		for j, s := range f.snippets {
			names = append(names, s.Name)
			if s.ID == st.id {
				on = j
			}
		}
		parts = append(parts, func(gtx C) D {
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
				return u.ixPillsBy(gtx, func(j int) string { return key + "n:" + strconv.FormatInt(f.snippets[j].ID, 10) }, names, on, 13)
			})
		})
	case bot.Wait:
		parts = append(parts, func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Max.X = gtx.Dp(70)
					return u.pollLine(gtx, &st.secs, "2", false)
				}),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Rigid(u.label(14, "seconds, showing “typing…”", p.TextSecondary, labelOpts{maxLines: 1}).Layout))
		})
	case bot.Code:
		parts = append(parts, func(gtx C) D {
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
				return background(gtx, codeBox(p), 8, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.UniformInset(10).Layout(gtx, func(gtx C) D { return u.codeEditor(gtx, &st.text) })
				})
			})
		}, small("ctx has text, args, sender, chat, reply(), send(), react() and sock. fetch, require and files work too."))
	}
	return layout.Inset{Left: 16, Right: 16, Top: 5, Bottom: 5}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		m := op.Record(gtx.Ops)
		dims := layout.UniformInset(12).Layout(gtx, func(gtx C) D {
			children := make([]layout.FlexChild, len(parts))
			for j, w := range parts {
				children[j] = layout.Rigid(w)
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
		call := m.Stop()
		fillRRect(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(10), mix(p.Dialog, p.Hover, 0.55))
		call.Add(gtx.Ops)
		return dims
	})
}

// codeBox is what code is written on: a shade off the dialog.
func codeBox(p *Palette) color.NRGBA { return mix(p.Dialog, p.Search, 0.6) }

// codeEditor is a box of code, as tall as the code in a list's row: only the
// lines that can show are drawn then. All of 30 KB of it took 100 ms a frame.
func (u *UI) codeEditor(gtx C, ed *widget.Editor) D {
	if ed.Shown = nil; u.row.on {
		ed.Shown = u.row.part
	}
	e := u.editor(ed, "// JavaScript")
	e.TextSize, e.Color, e.HintColor, e.Font.Typeface = 13, u.pal.Text, u.pal.TextSecondary, monoTypeface
	return e.Layout(gtx)
}

// trySample is a message the rule would read, to start trying it with.
func trySample(r *bot.Rule) string {
	if r.Match == bot.Any || r.Match == bot.Regex || len(r.Words) == 0 {
		return ""
	}
	switch w := r.Words[0]; r.Match {
	case bot.Contains:
		return "Hi, " + w + "?"
	case bot.Command, bot.Starts:
		return w + " one two"
	default:
		return w
	}
}

// ruleTry is a chat where the rule can be tried: a message typed under it
// shows what the rule would do. Nothing is sent, and no code runs.
func (u *UI) ruleTry(gtx C, f *botForm, x *bot.Bot) D {
	p := u.pal
	size := gtx.Constraints.Max
	wgtx := gtx
	wgtx.Constraints = layout.Exact(size)
	u.layoutWallpaper(wgtx)
	gtx.Constraints.Min = image.Point{}
	sample := trySample(x.Rule)
	hint := "Type a message to try it"
	if sample != "" {
		hint = sample
	}
	bar := record(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return background(gtx, p.Dialog, 0, func(gtx C) D {
			return layout.Inset{Left: 20, Right: 20, Top: 10, Bottom: 14}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(u.label(12.5, "Pretend someone writes", p.TextSecondary, labelOpts{weight: font.Medium}).Layout),
					layout.Rigid(func(gtx C) D { return u.pollLine(gtx, &f.try, hint, false) }))
			})
		})
	})
	bar.at(gtx, 0, size.Y-bar.size.Y)
	text := f.try.Text()
	if trimSpace(text) == "" {
		text = sample
	}
	gtx.Constraints = layout.Exact(image.Pt(size.X, max(0, size.Y-bar.size.Y)))
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	u.scrollList(gtx, &f.side, 1, func(gtx C, _ int) D { return u.ruleTryBody(gtx, f, x, text) })
	return D{Size: size}
}

// ruleTryBody is the chat: the message, and what the rule does.
func (u *UI) ruleTryBody(gtx C, f *botForm, x *bot.Bot, text string) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	gtx.Constraints.Min = image.Point{}
	pad, y := gtx.Dp(20), 0
	place := func(gtx C, right bool, l layout.Widget) {
		c := record(gtx, l)
		left := pad
		if right {
			left = w - pad - c.size.X
		}
		c.at(gtx, left, y)
		y += c.size.Y + gtx.Dp(8)
	}
	note := func(ic *icon.Icon, col color.NRGBA, s string) {
		ngtx := gtx
		ngtx.Constraints.Max.X = w - 2*pad
		place(ngtx, false, func(gtx C) D { return u.ixNote(gtx, ic, col, s) })
	}
	y = gtx.Dp(14)
	place(gtx, false, u.label(13, "TRY IT", p.TextSecondary, labelOpts{weight: font.Medium}).Layout)
	if trimSpace(text) == "" {
		note(icInfo, p.TextSecondary, "Type a message below to see what the bot would do with it. Nothing is sent.")
		return D{Size: image.Pt(w, y)}
	}
	r, now := x.Rule, u.now()
	chat := &model.Chat{ID: "botpreview", Name: "Rina Kartika", IsGroup: r.Where == bot.Groups}
	mine := r.From == bot.Me
	in := &model.Message{ID: "botpreview-in", ChatID: chat.ID, Text: text, Time: now, FromMe: mine, Receipt: model.Read}
	who := "Rina Kartika"
	if mine {
		who = f.me
	} else if chat.IsGroup {
		in.Sender, in.SenderID = who, "botpreview@lid"
		chat.Name = "Your group"
	}
	hit := r.Matches(text)
	var vars map[string]string
	if hit != nil {
		first, _, _ := strings.Cut(who, " ")
		vars = hit.Values(bot.Sample{Text: text, Sender: who, SenderUser: first, Chat: chat.Name, Me: f.me, Now: now})
	}
	maxW := min(w-2*pad, gtx.Dp(380))
	bubble := func(m *model.Message) {
		bgtx := gtx.Disabled()
		bgtx.Constraints = layout.Constraints{Max: image.Pt(maxW, gtx.Dp(3000))}
		place(bgtx, m.FromMe, func(gtx C) D { return u.layoutBubble(gtx, chat, m, true, maxW) })
	}
	bubble(in)
	if hit == nil {
		note(icClose, p.TextSecondary, "Nothing happens: this message doesn't fit.")
		return D{Size: image.Pt(w, y)}
	}
	for i, s := range r.Steps {
		out := &model.Message{ID: "botpreview-" + itoa(i), ChatID: chat.ID, FromMe: true, Time: now, Receipt: model.Read,
			Text: trimSpace(model.ExpandSnippet(s.Text, vars))}
		switch s.Kind {
		case bot.Reply, bot.Send:
			if out.Text == "" {
				note(icInfo, p.TextSecondary, "Step "+itoa(i+1)+" has nothing to send yet.")
				continue
			}
			if s.Kind == bot.Reply {
				out.Quote = &model.Quote{ID: in.ID, Sender: who, SenderID: in.SenderID, Text: text}
				if mine {
					out.Quote.Sender = ""
				}
			}
			bubble(out)
		case bot.React:
			if e := trimSpace(s.Text); e != "" {
				note(icReact, p.Text, "Reacts with "+e)
			}
		case bot.File:
			name := "a file"
			if s.Path != "" {
				name = bot.Base(s.Path)
			}
			if out.Text != "" {
				name += ", with “" + out.Text + "”"
			}
			note(icDocument, p.Text, "Sends "+name)
		case bot.Snippet:
			name := "a snippet"
			for _, sn := range f.snippets {
				if sn.ID == s.ID {
					name = "the snippet " + sn.Name
				}
			}
			note(icEditNote, p.Text, "Sends "+name)
		case bot.Wait:
			note(icClock, p.TextSecondary, "Types for "+itoa(s.Seconds)+" second"+plural(s.Seconds))
		case bot.MarkRead:
			note(icTicks, p.TextSecondary, "Marks the chat as read")
		case bot.Code:
			note(icTerminal, p.Text, "Runs your JavaScript. It isn't run here.")
		}
	}
	return D{Size: image.Pt(w, y+gtx.Dp(8))}
}

// botCode is a JavaScript bot's code.
func (u *UI) botCode(gtx C, f *botForm) D {
	p := u.pal
	size := gtx.Constraints.Max
	fillRect(gtx, image.Rectangle{Max: size}, codeBox(p))
	return layout.Inset{Left: 20, Right: 14, Top: 14, Bottom: 10}.Layout(gtx, func(gtx C) D {
		if f.source != "" {
			return u.label(14, "This code is "+itoa(len(f.source)>>10)+" KB, too long to edit here. Change its file and click Reload file.",
				p.TextSecondary, labelOpts{maxLines: 4}).Layout(gtx)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Min = gtx.Constraints.Max
				return u.codeEditor(gtx, &f.code)
			}),
			layout.Rigid(func(gtx C) D {
				at, _ := f.code.Selection()
				line := 1 + strings.Count(string([]rune(f.code.Text())[:min(at, f.code.Len())]), "\n")
				return layout.Inset{Top: 8}.Layout(gtx, u.label(12, "Line "+itoa(line), p.TextSecondary, labelOpts{}).Layout)
			}))
	})
}

// botLog is what a JavaScript bot printed, and its errors.
func (u *UI) botLog(gtx C, f *botForm) D {
	p := u.pal
	size := gtx.Constraints.Max
	lines := f.demoLog
	if f.id != "" && lines == nil {
		lines = u.bots.Log(f.id)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return vcenter(gtx, gtx.Dp(46), func(gtx C) D {
				return layout.Inset{Left: 20, Right: 14}.Layout(gtx, func(gtx C) D {
					link := func(key, s string) layout.FlexChild {
						return layout.Rigid(func(gtx C) D {
							if f.id == "" {
								return D{}
							}
							c := u.btn(key)
							return clickable(gtx, c, func(gtx C) D {
								return layout.UniformInset(8).Layout(gtx, u.label(13, s, mix(p.Green, p.Text, 0.2*u.hover(gtx, c)), labelOpts{weight: font.Medium}).Layout)
							})
						})
					}
					folder := "Open its folder"
					if u.elsewhere() != "" {
						folder = "Download its files"
					}
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx C) D {
							d := u.label(14, "Console", p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout(gtx)
							d.Size.X = gtx.Constraints.Max.X
							return d
						}),
						link("bot:folder", folder), link("bot:clear", "Clear"))
				})
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			gtx.Constraints = layout.Exact(image.Pt(size.X, gtx.Constraints.Max.Y))
			if len(lines) == 0 {
				return layout.Inset{Left: 20, Right: 20, Top: 6}.Layout(gtx, u.label(13.5,
					"What the bot prints with console.log shows here, and its errors with the line they're on.\n\n"+
						"• sock is Baileys' socket, with sock.ev.on(\"messages.upsert\", …)\n"+
						"• bot.command, bot.hears and bot.on are a shorter way\n"+
						"• require and import find Node's common modules, your own files and node_modules\n"+
						"• fetch, fs, child_process, Buffer and timers work\n"+
						"• db.set and db.get remember things between runs", p.TextSecondary, labelOpts{maxLines: 30}).Layout)
			}
			return u.scrollList(gtx, &f.side, len(lines), func(gtx C, i int) D {
				l := lines[i]
				col := p.Text
				if l.Bad {
					col = p.Danger
				}
				return layout.Inset{Left: 20, Right: 20, Bottom: 5}.Layout(gtx, func(gtx C) D {
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(u.monoLabel(12, l.At.In(time.Local).Format("15:04:05"), p.TextSecondary, 1)),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, u.monoLabel(12.5, l.Text, col, 40)))
				})
			})
		}))
}

func (u *UI) monoLabel(size unit.Sp, s string, col color.NRGBA, lines int) layout.Widget {
	l := u.label(size, s, col, labelOpts{maxLines: lines})
	l.Font.Typeface = monoTypeface
	return l.Layout
}

// botFolder opens the folder a bot keeps its files in. One on another
// computer comes here as a zip.
func (u *UI) botFolder(f *botForm) {
	switch x := u.bots.(type) {
	case *bot.Backend:
		if dir, err := x.Folder(f.id); err == nil {
			openTarget(dir)
		}
	case *client.Bots:
		id, name := f.id, strings.TrimSuffix(bot.FlowFile(f.was.Name), bot.FlowExt)+".zip"
		u.toast("Getting its files from " + u.elsewhere() + "…")
		u.slashDo(func() func() {
			path, err := x.Folder(id, name)
			return func() {
				if err != nil {
					u.toast("Its files couldn't be downloaded. " + err.Error())
					return
				}
				u.toast("Saved " + filepath.Base(path) + " to Downloads.")
			}
		})
	}
}

// reloadBot reads an imported bot's file again, and runs what's in it now.
func (u *UI) reloadBot(f *botForm) {
	u.slashDo(func() func() {
		src, err := readBot(f.origin)
		return func() {
			if err != nil {
				u.toast("Not reloaded. " + err.Error())
				return
			}
			f.setCode(src)
			f.path = f.origin
			x := f.bot()
			id, err := u.saveBot(x)
			if err != nil {
				u.toast(err.Error())
				return
			}
			x.ID = id
			f.id, f.key, f.was = id, id, x
			u.toast("Reloaded " + bot.Base(f.path))
		}
	})
}
