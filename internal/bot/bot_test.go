package bot

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/auto"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// fake is a backend that keeps what's done to it.
type fake struct {
	model.Backend
	prefs map[string]string
	evs   []model.Event
	sent  []model.Draft
	to    []string // the chats sent went to
	liked string   // the chat of the last message reacted to
	files []model.Attachment
	did   []string
	n     int
	ix    []model.InteractiveDraft
	info  *model.ChatInfo
	// payload is what MessagePayload gives, {} when empty, but for the
	// messages payloads names.
	payload  string
	payloads map[string]string
	lids     map[string]string // by phone number's JID
	photo    []byte            // what MediaData gives
}

func (f *fake) Start(func())                                           {}
func (f *fake) Close()                                                 {}
func (f *fake) Poll() []model.Event                                    { evs := f.evs; f.evs = nil; return evs }
func (f *fake) Pref(k string) string                                   { return f.prefs[k] }
func (f *fake) SetPref(k, v string)                                    { f.prefs[k] = v }
func (f *fake) Account() *model.Account                                { return &model.Account{ID: "me@lid", Name: "Me Myself"} }
func (f *fake) Chats() []*model.Chat                                   { return []*model.Chat{{ID: "rina", Name: "Rina K"}} }
func (f *fake) ScriptCall(context.Context, string, []any) (any, error) { return nil, nil }
func (f *fake) AltID(string) string                                    { return "" }
func (f *fake) ChatID(id string) string                                { return cmp.Or(f.lids[id], id) }
func (f *fake) React(m *model.Message, e string) {
	f.did, f.liked = append(f.did, "react "+e), m.ChatID
}
func (f *fake) MarkRead(c []string)                               { f.did = append(f.did, "read "+c[0]) }
func (f *fake) ReportTyping(c string)                             { f.did = append(f.did, "typing "+c) }
func (f *fake) MessagesFrom(string, string, int) []*model.Message { return nil }
func (f *fake) WhenSent(_, _ string, done func(error))            { done(nil) }
func (f *fake) MessagePayload(_, id string) (string, error) {
	return cmp.Or(f.payloads[id], f.payload, "{}"), nil
}
func (f *fake) Messages(chat string, _ int) []*model.Message {
	return []*model.Message{{ID: "old", ChatID: chat}}
}
func (f *fake) Send(chat string, d model.Draft) *model.Message {
	f.sent, f.to = append(f.sent, d), append(f.to, chat)
	f.n++
	return &model.Message{ID: "sent" + string(rune('a'+f.n)), ChatID: chat, FromMe: true, Text: d.Text, Time: time.Now()}
}
func (f *fake) SendFile(chat string, a model.Attachment, d model.Draft) *model.Message {
	f.files = append(f.files, a)
	return f.Send(chat, d)
}

type rig struct {
	t *testing.T
	f *fake
	b *Backend
	n int

	patience time.Duration // what wait waits, when it isn't 2.5 s
}

func start(t *testing.T, bots ...Bot) *rig {
	t.Helper()
	r := &rig{t: t, f: &fake{prefs: map[string]string{}}}
	r.b = Wrap(auto.Wrap(r.f, time.Now), t.TempDir(), time.Now)
	r.b.SetEnabled(true)
	r.b.Start(func() {})
	t.Cleanup(r.b.Close)
	for _, x := range bots {
		x.On = true
		if x.Name == "" {
			x.Name = "Bot"
		}
		if _, err := r.b.Save(x); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *rig) says(chat, text string) {
	r.n++
	r.gets(&model.Message{ID: "in" + string(rune('A'+r.n)), ChatID: chat, Text: text, Time: time.Now(), Sender: "Budi Santoso", SenderID: "22@lid"})
}

func (r *rig) gets(m *model.Message) {
	r.f.evs = append(r.f.evs, model.MessageEvent{Msg: m, New: !m.FromMe})
	r.settle()
}

func (r *rig) settle() {
	for range 5 {
		r.b.Poll()
	}
}

func (r *rig) wait(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(cmp.Or(r.patience, 2500*time.Millisecond)); time.Now().Before(end); {
		if r.b.Poll(); ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatalf("no %s: sent %v, log %v", what, r.f.sent, r.b.Log(r.b.List()[0].ID))
}

func (r *rig) texts() []string {
	var out []string
	for _, d := range r.f.sent {
		out = append(out, d.Text)
	}
	return out
}

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		r    Rule
		text string
		want string // match|args, "" for none
	}{
		{Rule{Match: Exact, Words: []string{"hi", "Halo"}}, " halo ", "halo|"},
		{Rule{Match: Exact, Words: []string{"hi"}}, "hi there", ""},
		{Rule{Match: Exact, Words: []string{"Hi"}, Case: true}, "hi", ""},
		{Rule{Match: Contains, Words: []string{"how much"}}, "Hey HOW MUCH is it", "HOW MUCH|is,it"},
		{Rule{Match: Contains, Words: []string{"é"}}, "CAFÉ x", "É|x"},
		{Rule{Match: Starts, Words: []string{"order"}}, "Order: 2 lattes", "Order|:,2,lattes"},
		{Rule{Match: Command, Words: []string{"!menu"}}, "!Menu a\nb", "!Menu|a,b"},
		{Rule{Match: Command, Words: []string{"!menu"}}, "!menus", ""},
		{Rule{Match: Regex, Words: []string{`^(\d+)\s*x\s*(\w+)`}}, "2 X tea", "2 X tea|2,tea"},
		{Rule{Match: Any}, "a b", "|a,b"},
		{Rule{Match: Contains, Words: []string{" "}}, "a b", ""},
	} {
		got := ""
		if h := c.r.Matches(c.text); h != nil {
			got = h.Match + "|" + strings.Join(h.Args, ",")
		}
		if got != c.want {
			t.Errorf("%s %q in %q: %q, want %q", c.r.Match, c.r.Words, c.text, got, c.want)
		}
	}
}

func TestExamplesCheck(t *testing.T) {
	for _, e := range Examples {
		if err := e.Bot.Check(); err != nil {
			t.Errorf("%s: %v", e.Title, err)
		}
	}
}

func TestRuleRuns(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.pdf")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	r := start(t, Bot{Rule: &Rule{Match: Command, Words: []string{"!hi"}, Steps: []Step{
		{Kind: MarkRead}, {Kind: React, Text: "👋"}, {Kind: Reply, Text: "Hi {first} {mention}: {args} ({arg2}) in {chat}, {me}"},
		{Kind: File, Path: file, Text: "{match}"}, {Kind: Code, Text: "await sleep(1); await ctx.send('code ' + ctx.args[0])"}, {Kind: Send, Text: "end"}}}})
	r.says("rina", "!hi one two")
	r.wait("end", func() bool { return len(r.f.sent) == 4 })
	want := []string{"Hi Budi @22: one two (two) in Rina K, Me Myself", "!hi", "code one", "end"}
	if !slices.Equal(r.texts(), want) || r.f.sent[0].Reply == nil || !slices.Equal(r.f.sent[0].Mentions, []string{"22@lid"}) || r.f.sent[3].Reply != nil {
		t.Errorf("sent %+v", r.f.sent)
	}
	if !slices.Equal(r.f.did, []string{"read rina", "react 👋"}) || len(r.f.files) != 1 {
		t.Errorf("did %q", r.f.did)
	}
	if st, n, _ := r.b.Status(r.b.List()[0].ID); st != Running || n != 1 {
		t.Errorf("status %v, %d runs", st, n)
	}
}

// Who and where, history, ghost mode, and what bots send themselves.
func TestRuleScope(t *testing.T) {
	rule := func(r Rule) Bot {
		r.Match, r.Steps = Any, []Step{{Kind: Send, Text: "x"}}
		return Bot{Rule: &r}
	}
	count := func(b Bot, do func(r *rig)) int {
		r := start(t, b)
		do(r)
		r.settle()
		return len(r.f.sent)
	}
	mine := func(r *rig) {
		r.gets(&model.Message{ID: "m", ChatID: "rina", FromMe: true, Text: "a", Time: time.Now().Add(time.Second)})
	}
	for name, c := range map[string]struct {
		b    Bot
		do   func(r *rig)
		want int
	}{
		"private in a group": {rule(Rule{Where: Private}), func(r *rig) { r.says("g@g.us", "a") }, 0},
		"groups in a group":  {rule(Rule{Where: Groups}), func(r *rig) { r.says("g@g.us", "a") }, 1},
		"chosen":             {rule(Rule{Where: Chosen, Chats: []string{"rina"}}), func(r *rig) { r.says("rina", "a"); r.says("budi", "a") }, 1},
		"others, from me":    {rule(Rule{}), mine, 0},
		"me, from me":        {rule(Rule{From: Me}), mine, 1},
		"me, sent here":      {rule(Rule{From: Me}), func(r *rig) { r.b.Send("rina", model.Draft{Text: "a"}); r.settle() }, 2},
		"everyone":           {rule(Rule{From: Everyone}), func(r *rig) { mine(r); r.says("rina", "a") }, 2},
		"cooldown":           {rule(Rule{Cooldown: 60}), func(r *rig) { r.says("rina", "a"); r.says("rina", "b"); r.says("budi", "a") }, 2},
		"as often as it's asked": {rule(Rule{}), func(r *rig) {
			for range 200 {
				r.says("rina", "a")
			}
		}, 200},
		"channel": {rule(Rule{}), func(r *rig) { r.says("c@newsletter", "a") }, 0},
		"old": {rule(Rule{}), func(r *rig) {
			r.gets(&model.Message{ID: "o", ChatID: "rina", Text: "a", Time: time.Now().Add(-time.Hour)})
		}, 0},
		"twice the same": {rule(Rule{}), func(r *rig) {
			for range 2 {
				r.gets(&model.Message{ID: "o", ChatID: "rina", Text: "a", Time: time.Now()})
			}
		}, 1},
		"all off":    {rule(Rule{}), func(r *rig) { r.b.SetEnabled(false); r.says("rina", "a") }, 0},
		"off":        {rule(Rule{}), func(r *rig) { _ = r.b.SetOn(r.b.List()[0].ID, false); r.says("rina", "a") }, 0},
		"ghost mode": {rule(Rule{}), func(r *rig) { r.b.SetPref(model.PrefGhost, "on"); r.says("rina", "a") }, 0},
	} {
		if got := count(c.b, c.do); got != c.want {
			t.Errorf("%s: sent %d, want %d", name, got, c.want)
		}
	}
}

// A bot's answer doesn't end AFK, and what you write does.
func TestBotKeepsAway(t *testing.T) {
	r := start(t, Bot{Rule: &Rule{Match: Any, Steps: []Step{{Kind: Reply, Text: "x"}}}})
	r.b.SetAway("lunch")
	r.says("g@g.us", "a")
	if len(r.f.sent) == 0 || r.b.Away() == nil {
		t.Errorf("sent %v, away %v", r.f.sent, r.b.Away())
	}
	r.b.Send("rina", model.Draft{Text: "back"})
	if r.b.Away() != nil {
		t.Error("still away")
	}
}

func TestScript(t *testing.T) {
	r := start(t, Bot{Name: "s.js", Source: `bot.command("hi", (ctx) => ctx.reply("hi " + ctx.sender.name + " in " + ctx.chat.name)); console.log("ready")`})
	id := r.b.List()[0].ID
	r.wait("start", func() bool { l := r.b.Log(id); return len(l) == 1 && l[0].Text == "ready" })
	r.says("rina", "!hi")
	r.wait("answer", func() bool { return len(r.f.sent) == 1 })
	if r.texts()[0] != "hi Budi Santoso in Rina K" {
		t.Errorf("sent %q", r.texts())
	}
	// Edited, the new code runs alone.
	x := *r.b.Find(id)
	x.Source = `bot.command("hi", (ctx) => ctx.reply("new")); console.log("again")`
	if _, err := r.b.Save(x); err != nil {
		t.Fatal(err)
	}
	r.wait("start", func() bool { return len(r.b.Log(id)) == 2 })
	r.says("rina", "!hi")
	r.wait("answer", func() bool { return len(r.f.sent) == 2 })
	time.Sleep(20 * time.Millisecond)
	if r.settle(); !slices.Equal(r.texts()[1:], []string{"new"}) {
		t.Errorf("sent %q", r.texts())
	}
	// One that breaks says so.
	x = *r.b.Find(id)
	x.Source = "\nnope()"
	_, _ = r.b.Save(x)
	r.wait("failure", func() bool { s, _, _ := r.b.Status(id); return s == Failed })
	if l := r.b.Log(id); l[len(l)-1].Text != "Line 2: ReferenceError: nope is not defined" {
		t.Errorf("log %v", l)
	}
	// Kept for the next start, and gone once deleted.
	if again := Wrap(auto.Wrap(r.f, time.Now), r.b.dir, time.Now); len(again.List()) != 1 || again.List()[0].Source != x.Source || !again.Enabled() {
		t.Error("the bots weren't kept")
	}
	r.b.Remove(id)
	if _, err := os.Stat(r.b.folder(id)); len(r.b.List()) != 0 || !os.IsNotExist(err) {
		t.Error("it wasn't deleted")
	}
}
