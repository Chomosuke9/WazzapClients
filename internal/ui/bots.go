package ui

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
	"github.com/chomosuke9/wazzapclients/internal/usercmd"
)

// The Bot builder (Settings > Extra features > Bot builder): the account's
// bots, which package bot runs, with a window or without. This is their
// page; botbuilder.go is the dialog one is made in.

// botDir keeps the bots' files (Options.BotDir).
var botDir string

func init() { bot.Media = fileMedia }

// botFolder is botDir, or a temporary folder for the demo and tests.
func botFolder() string {
	return cmp.Or(botDir, filepath.Join(os.TempDir(), "wazzap-demo-bots"))
}

// maxBotEdit is the size of the longest code the dialog edits: the text
// editor lays all of it out.
const maxBotEdit = 64 << 10

// botIcon is a bot's icon.
func botIcon(b *bot.Bot) *icon.Icon {
	if b.Flow != nil {
		return icFork
	}
	if b.Rule == nil {
		return icTerminal
	}
	return icRobot
}

// botAbout says what a bot does, in a line.
func botAbout(b *bot.Bot) string {
	if b.Flow != nil {
		s := "Flow of " + itoa(len(b.Flow.Blocks)) + " block" + plural(len(b.Flow.Blocks))
		for i := range b.Flow.Blocks {
			if x := &b.Flow.Blocks[i]; x.Starts() {
				s += ", from " + bot.BlockName(x.Kind)
				if ws := x.Words(); x.Kind == bot.OnMessage && x.Match != bot.Any && len(ws) > 0 {
					s += " “" + ws[0] + "”"
				}
				break
			}
		}
		return s
	}
	if b.Rule == nil {
		if b.Path != "" {
			return "JavaScript, from " + bot.Base(b.Path)
		}
		return "JavaScript"
	}
	r := b.Rule
	words := ""
	for i, w := range r.Words {
		if i > 0 {
			words += " or "
		}
		words += "“" + w + "”"
	}
	s := map[bot.Match]string{bot.Any: "Any message", bot.Exact: words, bot.Starts: "Starts with " + words,
		bot.Command: "Command " + words, bot.Regex: "Fits " + words}[r.Match]
	if s == "" {
		s = "Contains " + words
	}
	return s + " → " + stepsAbout(r.Steps)
}

func stepsAbout(steps []bot.Step) string {
	var out []string
	for _, s := range steps {
		out = append(out, strings.ToLower(stepNames[s.Kind]))
	}
	return strings.Join(out, ", ")
}

// botStatus says how a bot is doing, and in what color.
func (u *UI) botStatus(b *bot.Bot) (string, color.NRGBA) {
	p := u.pal
	state, runs, last := u.bots.Status(b.ID)
	switch {
	case !b.On:
		return "Off", p.TextSecondary
	case !u.bots.Enabled():
		return "Waiting for Run bots", p.TextSecondary
	case state == bot.Failed:
		return "Stopped by an error", p.Danger
	case state == bot.Ended:
		return "Finished", p.TextSecondary
	case b.Rule == nil && b.Flow == nil:
		return "Running", p.Green
	case runs > 0:
		return fmt.Sprintf("Ran %d time%s, last at %s", runs, plural(runs), daytime.Format(last)), p.Green
	}
	return "Listening", p.Green
}

// setBots turns all the bots on or off.
func (u *UI) setBots(on bool) {
	u.bots.SetEnabled(on)
	u.settings.stale = true
}

// botSettings is the Bot builder page.
func (u *UI) botSettings() []settingsSection {
	b := u.bots
	if b == nil {
		return nil
	}
	var secs []settingsSection
	at := u.elsewhere()
	if at != "" {
		row := settingRow{key: "bots:elsewhere", ic: icDevices, title: "These bots run on " + at,
			sub: "With this computer off too. What you change here changes there"}
		if x, ok := b.(*client.Bots); ok && x.Problem() != "" {
			row.sub = x.Problem()
			return []settingsSection{{rows: []settingRow{row}}}
		}
		if i := slices.IndexFunc(u.accounts, func(a accountRow) bool { return a.active }); i >= 0 {
			dir := u.accounts[i].Dir
			row.trailing, row.run = icChevronRight, func() { u.openSettings(settingAccount); u.openSettingsSub("acct:" + dir) }
			if x, _ := u.farAccount(&u.accounts[i]); x != nil && !x.Open && x.Background != int(accounts.Always) {
				row.sub = "Only while you use this account here. Choose Always connected there to have them go on"
			}
		}
		if !clientOf(u.backend).Reached() {
			row.sub = "It can't be reached now. What you change goes there once it's back"
		}
		secs = append(secs, settingsSection{rows: []settingRow{row}})
	}
	on := b.Enabled()
	secs = append(secs, []settingsSection{
		{rows: []settingRow{{key: bot.PrefOn, kind: setToggle, on: on, title: "Run bots",
			sub: "Let the bots below answer from your account, with the window closed too",
			run: func() { u.setBots(!on) }}}},
		{title: "New bot", rows: []settingRow{
			{key: "bot:new:rule", ic: icAdd, title: "New rule", sub: "When a message says something, reply, react, send a file… No code",
				run: func() {
					u.openBot(bot.Bot{On: true, Rule: &bot.Rule{Match: bot.Contains, Words: []string{""}, Steps: []bot.Step{{Kind: bot.Reply}}}})
				}},
			{key: "bot:new:flow", ic: icFork, title: "New flow", sub: "Drag blocks and connect them: buttons, lists, questions, choices and more", run: u.openFlow},
			{key: "bot:new:code", ic: icTerminal, title: "New JavaScript bot", sub: "Write it here, with Baileys' functions or the bot helper",
				run: func() { u.openBot(bot.Bot{On: true, Name: "bot.js", Source: bot.NewScript}) }},
			{key: "bot:import", ic: icDownload, title: "Import code", sub: "From a JavaScript file, such as a bot written for Baileys", run: u.pickBot},
			{key: "bot:import:flow", ic: icFork, title: "Import flows", sub: "From " + bot.FlowExt + " files, or a zip of them", run: u.pickFlows},
		}, note: u.botNote},
	}...)
	if list := b.List(); len(list) > 0 {
		sec := settingsSection{title: "Your bots"}
		for _, x := range list {
			sec.rows = append(sec.rows, settingRow{key: "bot:" + x.ID, title: x.Name, kind: setCustom, w: func(gtx C) D { return u.layoutBotRow(gtx, x.ID) }})
		}
		if slices.ContainsFunc(list, func(x *bot.Bot) bool { return x.Flow != nil }) {
			sec.rows = append(sec.rows, settingRow{key: "bot:export", ic: icShare, title: "Export all flows", sub: "To a zip in Downloads, to keep or import elsewhere", run: u.exportFlows})
		}
		secs = append(secs, sec)
	}
	ex := settingsSection{title: "Examples", note: "Bots run on " + u.botPlace() + " while the app does, and answer from your account. " +
		"WhatsApp can restrict accounts that send a lot of automatic messages, so keep them to people who expect an answer."}
	for i, e := range bot.Examples {
		ex.rows = append(ex.rows, settingRow{key: "bot:ex:" + itoa(i), ic: botIcon(&e.Bot), title: e.Title, sub: e.Doc, run: func() {
			x := e.Bot
			x.On = true
			u.openBot(x)
		}})
	}
	return append(secs, ex)
}

// layoutBotRow is a bot on that page: a click opens it, and its switch
// turns it on or off.
func (u *UI) layoutBotRow(gtx C, id string) D {
	p := u.pal
	b := u.bots.Find(id)
	if b == nil {
		return D{}
	}
	row, sw := u.btn("bot:open:"+id), u.btn("bot:on:"+id)
	if sw.Clicked(gtx) {
		if err := u.bots.SetOn(id, !b.On); err != nil {
			u.toast(err.Error())
		}
		if b = u.bots.Find(id); b == nil {
			return D{} // removed on its own computer meanwhile
		}
	}
	if row.Clicked(gtx) {
		u.openBot(*b)
	}
	status, col := u.botStatus(b)
	if f := u.flows.saved[id]; u.botDrafts[id] != nil || f != nil && f.changed() {
		status, col = "Unsaved changes", p.AdminBadge
	}
	it := listItem{ic: botIcon(b), title: b.Name, sub: " ", content: func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.label(16, b.Name, p.Text, labelOpts{maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 2}.Layout),
			layout.Rigid(u.label(13.5, botAbout(b), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 2}.Layout),
			layout.Rigid(u.label(12.5, status, col, labelOpts{maxLines: 1}).Layout),
		)
	}, trailing: layout.Spacer{Width: 64}.Layout}
	g := settingsGeom
	g.subHeight = 82
	g.height = 82
	d := u.layoutListItem(gtx, row, it, g)
	// Over the row, so the row doesn't take its clicks.
	s := gtx.Dp(22) + gtx.Dp(16)
	defer op.Offset(image.Pt(d.Size.X-gtx.Dp(g.hoverRight)-gtx.Dp(64), (d.Size.Y-s)/2)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(54), s)}
	clickable(gtx, sw, func(gtx C) D {
		return layout.UniformInset(8).Layout(gtx, func(gtx C) D { return u.themeSwitch(gtx, "bot:"+id, b.On) })
	})
	return d
}

// pickBot asks for a bot's file and offers to add it.
func (u *UI) pickBot() {
	u.slashDo(func() func() {
		paths, err := openFiles("Choose a bot's file", false, filepick.Filter{Name: "JavaScript", Exts: []string{"js", "mjs", "cjs"}})
		src, path := "", ""
		if err == nil && len(paths) > 0 {
			path = paths[0]
			src, err = readBot(path)
		}
		return func() {
			u.settings.stale = true
			u.botNote = ""
			switch {
			case err != nil:
				u.botNote = "The bot wasn't added. " + err.Error()
			case path != "":
				u.offerBot(path, src)
			}
		}
	})
}

// readBot reads a bot's file, and checks that it's one.
func readBot(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	d, err := io.ReadAll(io.LimitReader(f, usercmd.MaxBotSource+1))
	if err != nil {
		return "", err
	}
	return string(d), usercmd.CheckBot(string(d))
}

// offerBot says what code can do before adding a file's.
func (u *UI) offerBot(path, src string) {
	name := filepath.Base(path)
	u.confirm("Add "+name+"?", "A bot isn't held back by anything: it can read and send all your messages, read and change files on "+u.botPlace()+", "+
		"use the internet and run other programs.\n\nLook inside its file first, and only add code you trust.",
		dialogButton{label: "Add and run", primary: true, run: func() {
			id, err := u.saveBot(bot.Bot{Name: name, Source: src, Path: path, On: true})
			if err != nil {
				u.toast(err.Error())
				return
			}
			u.openBotNext = id // once this dialog is gone
		}})
	u.dialog.agreement = "I trust this code with my account and " + u.botPlace() + "."
}

// botPlace is where the bots run, in a sentence.
func (u *UI) botPlace() string {
	if at := u.elsewhere(); at != "" {
		return at
	}
	return "this computer"
}

// pickFlows asks for flows' files, or zips of them, and offers to add them.
func (u *UI) pickFlows() {
	u.slashDo(func() func() {
		paths, err := openFiles("Choose flows to import", true, filepick.Filter{Name: "Flows", Exts: []string{"json", "zip"}})
		var flows []bot.Shared
		var skipped []string
		for _, p := range paths {
			got, not, err := readFlows(p)
			if err != nil {
				not = []string{filepath.Base(p) + ": " + err.Error()}
			}
			flows, skipped = append(flows, got...), append(skipped, not...)
		}
		return func() {
			u.settings.stale = true
			u.botNote = ""
			if err != nil {
				u.botNote = "Nothing was imported. " + err.Error()
			} else if n := len(skipped); n > 0 {
				u.botNote = itoa(n) + " file" + plural(n) + " can't be imported. " + skipped[0]
			}
			if len(flows) > 0 {
				u.offerFlows(flows)
			}
		}
	})
}

// readFlows reads a flow's file, or a zip of them.
func readFlows(path string) ([]bot.Shared, []string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	d, err := io.ReadAll(io.LimitReader(f, bot.MaxFlowZip+1))
	if err != nil {
		return nil, nil, err
	}
	if len(d) > bot.MaxFlowZip {
		return nil, nil, fmt.Errorf("It's over %d MB.", bot.MaxFlowZip>>20)
	}
	return bot.ReadFlows(d)
}

// offerFlows says what flows from files can do before adding them, off. One
// alone opens then.
func (u *UI) offerFlows(flows []bot.Shared) {
	n := len(flows)
	var names, powers []string
	code := false
	for i, x := range flows {
		if i < 12 {
			names = append(names, x.Name)
		}
		code = code || x.Flow.RunsCode()
		for _, s := range x.Flow.Powers() {
			if !slices.Contains(powers, s) {
				powers = append(powers, s)
			}
		}
	}
	title, it, body := "Import "+flows[0].Name+"?", "It", flows[0].About
	if n > 1 {
		title, it, body = "Import "+itoa(n)+" flows?", "They", listed(names, n-len(names))+"."
	}
	if body != "" {
		body += "\n\n"
	}
	if len(powers) > 0 {
		more := max(0, len(powers)-8)
		body += it + " can " + listed(powers[:len(powers)-more], more) + ".\n\n"
	}
	if code {
		body += "JavaScript can read and send all your messages, and read and change files on " + u.botPlace() + ". Only add flows you trust.\n\n"
	}
	if n > 1 {
		body += "They come switched off: open one to look at it and try it, then turn it on."
	} else {
		body += "It comes switched off, to look at and try first."
	}
	u.confirm(title, body, dialogButton{label: "Import", primary: true, run: func() {
		if u.bots == nil {
			u.toast("There are no bots here.")
			return
		}
		ids, err := u.bots.Import(flows)
		u.settings.stale = true
		switch had := n - len(ids); {
		case err != nil:
			u.toast(err.Error())
		case len(ids) == 0:
			u.toast("Already here: nothing was added.")
		case had > 0:
			u.toast("Imported " + itoa(len(ids)) + " flow" + plural(len(ids)) + ", off. " + itoa(had) + " already here.")
		default:
			u.toast("Imported " + itoa(len(ids)) + " flow" + plural(len(ids)) + ", off.")
		}
		if n == 1 && len(ids) == 1 {
			u.openBotNext = ids[0] // once this dialog is gone
		}
	}})
	if code {
		u.dialog.agreement = "I trust this code with my account and " + u.botPlace() + "."
	}
}

// listed is "a, b and c", or "a, b and 4 more".
func listed(s []string, more int) string {
	if more > 0 {
		s = append(slices.Clone(s), itoa(more)+" more")
	}
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// exportFlows saves every saved flow to a zip in Downloads.
func (u *UI) exportFlows() {
	var flows []bot.Shared
	strays := false
	for _, x := range u.bots.List() {
		if x.Flow != nil {
			flows = append(flows, bot.Shared{Name: x.Name, Flow: x.Flow})
			strays = strays || x.Flow.Strays()
		}
	}
	d, err := bot.ZipFlows(flows)
	u.export("flows.zip", d, err, strays)
}

// export saves a flow's file, or a zip of them, to Downloads, and says what
// is in it that its owner may not think of.
func (u *UI) export(name string, d []byte, err error, strays bool) {
	if err != nil {
		u.toast("It couldn't be exported. " + err.Error())
		return
	}
	u.slashDo(func() func() {
		path, err := saveToDownloads(name, bytes.NewReader(d))
		return func() {
			if err != nil {
				u.toast("It couldn't be exported. " + err.Error())
				return
			}
			s := "Saved " + filepath.Base(path) + " to Downloads. Keys written in blocks are in it"
			if strays {
				s += "; chats, files and snippets aren't"
			}
			u.toast(s + ".")
		}
	})
}

// saveBot keeps a bot and says so. The first one that's on turns Run bots
// on; later it's the user's to turn.
func (u *UI) saveBot(x bot.Bot) (string, error) {
	if u.bots == nil {
		return "", errors.New("There are no bots here.")
	}
	id, err := u.bots.Save(x)
	if err != nil {
		return "", err
	}
	first := x.On && !u.bots.Chosen()
	if first {
		u.bots.SetEnabled(true)
	}
	switch {
	case !x.On:
		u.toast("Saved. It's off.")
	case first:
		u.toast("Saved. Your bots are on.")
	case !u.bots.Enabled():
		u.toast("Saved. Turn on Run bots to start it.")
	default:
		u.toast("Saved. It's on.")
	}
	u.settings.stale = true
	return id, nil
}

// showBotPreview shows made-up bots for cmd/screenshot: the page, a rule
// or code in the builder, or a new rule.
func (u *UI) showBotPreview(name string) {
	b := u.bots
	if b == nil {
		return
	}
	var ids []string
	for _, i := range []int{2, 1, 4} {
		x := bot.Examples[i].Bot
		x.On = i != 1
		id, _ := b.Save(x)
		ids = append(ids, id)
	}
	b.SetEnabled(true)
	u.ShowPage("bots")
	u.settings.stale = true
	switch name {
	case "botrule":
		u.openBot(*b.Find(ids[0]))
	case "botsteps": // a rule's steps, one of them code
		x := *b.Find(ids[1])
		x.Rule.Steps = append(x.Rule.Steps, bot.Step{Kind: bot.Wait, Seconds: 2}, bot.Step{Kind: bot.Code, Text: "const res = await fetch(\"https://example.com/menu.json\");\nawait ctx.reply((await res.json()).today);"})
		u.openBot(x)
		u.dialog.bot.form.Position.First = 15
	case "botnew":
		u.openBot(bot.Bot{On: true, Rule: &bot.Rule{Match: bot.Contains, Words: []string{""}, Steps: []bot.Step{{Kind: bot.Reply}}}})
	case "botcode":
		x := *b.Find(ids[2])
		u.openBot(x)
		now := u.now()
		u.dialog.bot.demoLog = []bot.Line{{At: now, Text: "Connected as Demo"}, {At: now, Text: "!ping from Rina Kartika"},
			{At: now, Text: "Line 19: TypeError: Cannot read property 'text' of undefined", Bad: true}, {At: now, Text: "!count from Rina Kartika"}}
	}
}
