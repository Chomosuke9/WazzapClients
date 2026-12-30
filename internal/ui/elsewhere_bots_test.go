package ui

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
)

// farBots are the bots of the account Work on the far computer.
func (f *farHost) farBots(x func(b *bot.Backend)) {
	f.in(func() { x(f.h.bg[workDir].b.(*bot.Backend)) })
}

func joinBots(t *testing.T) (*farHost, *host, *client.Bots) {
	t.Helper()
	far := newFarHost(t)
	h, _, _ := joinFar(t, far, 1)
	b, ok := botsOf(h.b).(*client.Bots)
	if !ok {
		t.Fatalf("the bots here are %T", botsOf(h.b))
	}
	until(t, h, "bots", func() bool { return b.Problem() == "" })
	return far, h, b
}

func writeTest(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A rule made here runs there, with the file it sends.
func TestBotElsewhere(t *testing.T) {
	far, h, b := joinBots(t)
	menu := writeTest(t, filepath.Join(t.TempDir(), "menu.txt"), "Coffee 2")
	x := bot.Bot{Name: " Menu ", On: true, Rule: &bot.Rule{Match: bot.Contains, Words: []string{"menu"},
		Steps: []bot.Step{{Kind: bot.Reply, Text: "Here you go"}, {Kind: bot.File, Path: menu}}}}
	if b.Chosen() {
		t.Error("Run bots was chosen already")
	}
	id, err := b.Save(x)
	if err != nil {
		t.Fatal(err)
	}
	b.SetEnabled(true)
	if got := b.Find(id); got == nil || got.Name != "Menu" || !b.Enabled() {
		t.Fatalf("it doesn't show at once: %+v", got)
	}
	theirs := func() (p string) {
		far.farBots(func(b *bot.Backend) {
			if x := b.Find(id); x != nil && b.Enabled() {
				p = x.Rule.Steps[1].Path
			}
		})
		return p
	}
	until(t, h, "bot there", func() bool { return theirs() != "" })
	there := theirs()
	if data, _ := os.ReadFile(there); string(data) != "Coffee 2" || there == menu || filepath.Base(there) != "menu.txt" {
		t.Fatalf("its file there is %s: %q", there, data)
	}
	until(t, h, "path there", func() bool { return b.Find(id).Rule.Steps[1].Path == there })
	if here := b.Here(there); here == there {
		t.Error("the file isn't copied here")
	} else if data, _ := os.ReadFile(here); string(data) != "Coffee 2" {
		t.Errorf("its copy here is %q", data)
	}

	far.in(func() { far.work.Receive("rina", "Rina", "the menu please") })
	until(t, h, "run", func() bool { _, n, _ := b.Status(id); return n == 1 })
	until(t, h, "log", func() bool { return len(b.Log(id)) > 0 })
	if l := b.Log(id); !strings.Contains(l[0].Text, "the menu please") {
		t.Errorf("log: %+v", l)
	}
	until(t, h, "reply", func() bool {
		return slices.ContainsFunc(h.b.Messages("rina", 10), func(m *model.Message) bool { return m.FromMe && m.Text == "Here you go" })
	})
	b.ClearLog(id)
	until(t, h, "empty log", func() bool {
		n := -1
		far.farBots(func(b *bot.Backend) { n = len(b.Log(id)) })
		return n == 0 && len(b.Log(id)) == 0
	})

	// The form still has this computer's path, and the file is gone.
	x.ID = id
	_ = os.Remove(menu)
	x.Rule.Steps[0].Text = "Our menu"
	if _, err := b.Save(x); err != nil {
		t.Fatal(err)
	}
	until(t, h, "change", func() bool {
		ok := false
		far.farBots(func(b *bot.Backend) {
			s := b.Find(id).Rule.Steps
			ok = s[0].Text == "Our menu" && s[1].Path == there
		})
		return ok
	})

	// What's done there shows here.
	far.farBots(func(b *bot.Backend) { _ = b.SetOn(id, false) })
	until(t, h, "switch", func() bool { return !b.Find(id).On })
	if err := b.SetOn(id, true); err != nil {
		t.Fatal(err)
	}
	until(t, h, "switch there", func() bool { on := false; far.farBots(func(b *bot.Backend) { on = b.Find(id).On }); return on })
	b.Remove(id)
	if b.Find(id) != nil {
		t.Error("it shows once it's removed")
	}
	until(t, h, "removal", func() bool {
		gone := false
		far.farBots(func(b *bot.Backend) { gone = b.Find(id) == nil })
		return gone
	})
	if _, err := os.Stat(there); err == nil {
		t.Error("its file is still there")
	}
}

// A script imported here takes the files it requires with it.
func TestScriptElsewhere(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	far, h, b := joinBots(t)
	dir := t.TempDir()
	path := writeTest(t, filepath.Join(dir, "shop.js"), `const { hi } = require("./lib/hi"); console.log(hi, require("./data.json").n); require("fs").writeFileSync("kept.txt", "x");`)
	writeTest(t, filepath.Join(dir, "lib", "hi.js"), `exports.hi = require("../data.json").word;`)
	writeTest(t, filepath.Join(dir, "data.json"), `{"n": 7, "word": "hello"}`)
	writeTest(t, filepath.Join(dir, "private.txt"), "not its")
	src, err := readBot(path)
	if err != nil {
		t.Fatal(err)
	}
	b.SetEnabled(true)
	id, err := b.Save(bot.Bot{Name: "shop.js", On: true, Source: src, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	until(t, h, "output", func() bool { return len(b.Log(id)) > 0 })
	if l := b.Log(id); l[0].Bad || l[0].Text != "hello 7" {
		t.Fatalf("it printed %+v", l)
	}
	if b.Origin(id) != path {
		t.Errorf("it comes from %q", b.Origin(id))
	}
	var there string
	far.farBots(func(b *bot.Backend) { there = b.Find(id).Path })
	if _, err := os.Stat(filepath.Join(filepath.Dir(there), "private.txt")); err == nil {
		t.Error("a file it doesn't require went too")
	}

	// Its folder, as a zip.
	type got struct {
		path string
		err  error
	}
	done := make(chan got, 1)
	go func() { p, err := b.Folder(id, "shop.zip"); done <- got{p, err} }()
	var g got
	until(t, h, "zip", func() bool {
		select {
		case g = <-done:
			return true
		default:
			return false
		}
	})
	if g.err != nil {
		t.Fatal(g.err)
	}
	z, err := zip.OpenReader(g.path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if !slices.Contains(names, "code/shop.js") || !slices.Contains(names, "code/lib/hi.js") {
		t.Errorf("the zip has %v", names)
	}

	// Written again without its file, it keeps those it requires.
	_ = os.RemoveAll(dir)
	if _, err := b.Save(bot.Bot{ID: id, Name: "shop.js", On: true, Source: `console.log(require("./lib/hi").hi + " again");`, Path: path}); err != nil {
		t.Fatal(err)
	}
	until(t, h, "output again", func() bool { l := b.Log(id); return len(l) > 1 && l[len(l)-1].Text == "hello again" })
}

// What's changed while the other computer is away goes there later, in order.
func TestBotsAway(t *testing.T) {
	far, h, b := joinBots(t)
	file := writeTest(t, filepath.Join(t.TempDir(), "a.txt"), "a")
	far.in(func() { setExtra(far.h.b, prefRemote, false); far.h.applyRemote() })
	until(t, h, "loss", func() bool { return !clientOf(h.b).Reached() })
	x := bot.Bot{Name: "First", On: true, Rule: &bot.Rule{Match: bot.Any, Steps: []bot.Step{{Kind: bot.File, Path: file}}}}
	id, err := b.Save(x)
	if err != nil {
		t.Fatal(err)
	}
	x.ID, x.Name, x.Rule = id, "Second", &bot.Rule{Match: bot.Any, Steps: []bot.Step{{Kind: bot.Reply, Text: "hey"}}}
	if _, err := b.Save(x); err != nil {
		t.Fatal(err)
	}
	if err := b.SetOn(id, false); err != nil {
		t.Fatal(err)
	}
	b.SetEnabled(true)
	if y := b.Find(id); y == nil || y.Name != "Second" || y.On {
		t.Fatalf("here: %+v", y)
	}
	time.Sleep(100 * time.Millisecond)
	far.in(func() { setExtra(far.h.b, prefRemote, true); far.h.applyRemote() })
	until(t, h, "changes", func() bool {
		ok := false
		far.in(func() {
			if bg := far.h.bg[workDir]; bg != nil && bg.b != nil {
				fb := bg.b.(*bot.Backend)
				y := fb.Find(id)
				ok = y != nil && y.Name == "Second" && !y.On && fb.Enabled()
			}
		})
		return ok
	})
	until(t, h, "the same here", func() bool { y := b.Find(id); return y != nil && y.Name == "Second" && !y.On && b.Enabled() })
}

// Try it runs a flow's code there.
func TestTryElsewhere(t *testing.T) {
	_, h, b := joinBots(t)
	type said struct {
		text string
		bad  bool
	}
	var notes []said
	var shown []*model.Message
	var fs = make(chan func(), 16)
	tr := &bot.Trial{Chat: model.Chat{ID: "x@s.whatsapp.net", Name: "Rina"}, Me: "Me",
		Do:   func(work func() func()) { go func() { fs <- work() }() },
		Note: func(s string, bad bool) { notes = append(notes, said{s, bad}) },
		Show: func(m *model.Message) { m.ID = "mine" + itoa(len(shown)); shown = append(shown, m) }}
	y := b.Try(tr, "")
	defer y.Close()
	run := func(code string, vars map[string]string) (port int, err error) {
		over := false
		y.Run(&bot.Block{ID: 1, Kind: bot.DoCode, Text: code, Save: "out"}, vars, &model.Message{ID: "m", ChatID: "x@s.whatsapp.net", Text: "hi"},
			func(p int, e error) { port, err, over = p, e, true })
		until(t, h, "end of the code", func() bool {
			select {
			case f := <-fs:
				f()
			default:
			}
			return over
		})
		return port, err
	}
	vars := map[string]string{"name": "Rina"}
	if _, err := run(`console.log("one"); await ctx.reply("hello " + ctx.vars.name); ctx.vars.n = 5; return "done"`, vars); err != nil {
		t.Fatal(err)
	}
	if len(notes) == 0 || notes[0].text != "one" || len(shown) != 1 || shown[0].Text != "hello Rina" || vars["out"] != "done" || vars["n"] != "5" {
		t.Errorf("notes %v, shown %v, vars %v", notes, shown, vars)
	}
	if _, err := run(`throw new Error("no")`, vars); err == nil || !strings.Contains(err.Error(), "no") {
		t.Errorf("a broken one: %v", err)
	}
	// One that doesn't end is stopped.
	y.Run(&bot.Block{ID: 1, Kind: bot.DoCode, Text: `await new Promise(() => setInterval(() => {}, 1000))`}, vars, &model.Message{ID: "m"}, func(int, error) { t.Error("it ended") })
	time.Sleep(100 * time.Millisecond)
	y.Stop()
	if _, err := run(`return "next"`, vars); err != nil || vars["out"] != "next" {
		t.Errorf("after it: %v, %v", err, vars["out"])
	}
}

// overFar is a window with far's account Work, connected.
func overFar(t *testing.T, far *farHost) *slashTest {
	t.Helper()
	r := reach(far)
	r.Dir = workDir
	b, err := client.Open(t.TempDir(), clientConfig(r, ""))
	if err != nil {
		t.Fatal(err)
	}
	st := &slashTest{t: t, now: testNow()}
	st.u = New(b)
	st.u.accounts = []accountRow{{Account: accounts.Account{Dir: "accounts/7", ID: "15550142@s.whatsapp.net", Name: "Work", Remote: &r}, active: true}}
	st.u.Start(func() {})
	t.Cleanup(b.Close)
	st.later("connection", func() bool { return st.u.conn.State == model.StateOnline && b.Bots().Problem() == "" })
	return st
}

// later draws frames until ok, which takes a while over the network.
func (st *slashTest) later(what string, ok func() bool) {
	st.t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			st.t.Fatal("never: " + what)
		}
		st.u.applyEvents()
		st.frame()
	}
}

// The Bot builder's clicks do there what they do here.
func TestBuilderElsewhere(t *testing.T) {
	far := newFarHost(t)
	st := overFar(t, far)
	u := st.u
	u.ShowPage("bots")
	st.frame()
	settingRowByKey(t, u, "bots:elsewhere")
	settingRowByKey(t, u, "bot:new:rule").run()
	st.frame()
	f := u.dialog.bot
	f.name.SetText("Prices")
	f.words[0].SetText("price")
	f.steps[0].text.SetText("$5")
	st.clickKey("bot:save")
	theirs := func(name string) (x *bot.Bot) {
		far.farBots(func(b *bot.Backend) {
			for _, y := range b.List() {
				if y.Name == name && b.Enabled() {
					x = y
				}
			}
		})
		return x
	}
	st.later("rule there", func() bool { return theirs("Prices") != nil })
	far.in(func() { far.work.Receive("rina", "Rina", "price?") })
	st.later("its status", func() bool {
		s, _ := u.botStatus(u.bots.List()[0])
		return strings.HasPrefix(s, "Ran 1 time")
	})

	// A flow, turned on in the editor.
	u.openFlow()
	st.frame()
	g := u.dialog.flow
	g.example()
	g.name.SetText("Orders")
	st.clickKey("flow:on")
	st.later("flow there", func() bool { x := theirs("Orders"); return x != nil && x.On })
	st.later("flow here", func() bool { return g.id != "" && g.on && !g.changed() && u.bots.Find(g.id) != nil })
	far.in(func() { far.work.Receive("rina", "Rina", "menu") })
	st.later("what it did", func() bool { return len(u.bots.Log(g.id)) > 0 })
	st.clickKey("flow:on")
	st.later("flow off there", func() bool { x := theirs("Orders"); return x != nil && !x.On })
	if !strings.HasPrefix(theirs("Orders").ID, g.id) {
		t.Error("another flow there")
	}
}

// An account's page sets how it runs on its own computer.
func TestAccountPageElsewhere(t *testing.T) {
	far := newFarHost(t)
	st := overFar(t, far)
	u := st.u
	u.openSettings(settingAccount)
	u.openSettingsSub("acct:accounts/7")
	u.ShowPage("chats")
	u.page = pageSettings
	st.later("modes", func() bool {
		return slices.ContainsFunc(u.settingsRows(), func(s settingsSection) bool {
			return slices.ContainsFunc(s.rows, func(r settingRow) bool { return r.key == "far:mode:-1" })
		})
	})
	if !settingRowByKey(t, u, "far:mode:0").on {
		t.Error("its mode there doesn't show")
	}
	settingRowByKey(t, u, "far:mode:-1").run()
	st.later("the mode there", func() bool {
		m := accounts.Off
		far.in(func() { m = far.l.Find(workDir).Background })
		return m == accounts.Always
	})
	st.later("the mode here", func() bool { return settingRowByKey(t, u, "far:mode:-1").on })
	u.ShowPage("bots")
	st.frame()
	if s := settingRowByKey(t, u, "bots:elsewhere").sub; !strings.HasPrefix(s, "With this computer off too") {
		t.Errorf("the bots' page says %q", s)
	}
}

// An account added from another computer opens here, the one before goes on,
// and one never linked goes again when nobody is at this computer.
func TestAddFromElsewhere(t *testing.T) {
	h := newAccountsHost(t)
	open := h.o.Open
	h.o.Open = func(dir string) (model.Backend, error) {
		if filepath.Base(dir) == "2" {
			return mock.NewAccount("", "", ""), nil
		}
		return open(dir)
	}
	l := h.o.Accounts
	l.Accounts[0].ID = "15550100@s.whatsapp.net"
	h.o.Headless = &Headless{Out: io.Discard}
	h.headless = &headlessHost{h: h, o: h.o.Headless}
	c := remoteControl{h}
	dir, err := c.Add()
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	if l.Active != dir || dir == "" || l.Find("").Background != accounts.Always || h.bg[""] == nil || h.bg[""].b == nil {
		t.Fatalf("active %q, added %q; the first: %+v", l.Active, dir, l.Find(""))
	}
	defer h.stopRemote()
	if again, _ := c.Add(); again != dir {
		t.Errorf("a second one, %q, while %q isn't linked", again, dir)
	}
	l.Find(dir).ID = "" // as WhatsApp's would be
	c.Use(dir, true)
	c.Use(dir, false)
	h.settle()
	if l.Active != "" || l.Find(dir) != nil {
		t.Errorf("the one not linked is still there: active %q, %+v", l.Active, l.Accounts)
	}
}
