package ui

import (
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/key"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// put adds a block at the end of the flow, chosen, with its form drawn.
func (ft *flowTest) put(k flowKind) *flowBlock {
	ft.t.Helper()
	ft.f.push()
	b := ft.f.add(k, ft.f.below())
	ft.f.choose(b.id)
	ft.frame()
	ft.frame()
	return b
}

// below is a place no block is at.
func (f *flowForm) below() (p image.Point) {
	for _, b := range f.blocks {
		p.Y = max(p.Y, b.at.Y+400)
	}
	return p
}

// fullDrafts is a message of every type, with every field its type has.
func fullDrafts() []*model.InteractiveDraft {
	reply := model.IxButton{Kind: model.IxQuickReply, Label: "Yes", ID: "yes"}
	link := model.IxButton{Kind: model.IxURL, Label: "Site", URL: "https://example.com"}
	return []*model.InteractiveDraft{
		{Type: model.IxTypeButtons, Body: "Hi {name}", Footer: "Foot", Header: model.IxHeader{Kind: model.IxHeaderText, Title: "Head"},
			Buttons: []model.IxButton{reply, {Kind: model.IxQuickReply, Label: "No", ID: "no"}}},
		{Type: model.IxTypeButtons, Body: "Links", CopyForMac: true,
			Buttons: []model.IxButton{link, {Kind: model.IxCopy, Label: "Copy", Code: "X1"}, {Kind: model.IxCall, Label: "Call", Phone: "+628123456789"}}},
		{Type: model.IxTypeList, Body: "Pick", List: model.IxButton{Kind: model.IxSingleSelect, Label: "Open", Sections: []model.ListSection{
			{Title: "One", Rows: []model.ListRow{{ID: "a", Title: "A", Description: "first"}, {ID: "b", Title: "B"}}},
			{Title: "Two", Rows: []model.ListRow{{ID: "c", Title: "C"}}}}}},
		{Type: model.IxTypeCarousel, Body: "Cards", Cards: []model.IxCard{
			{Body: "First", Footer: "f", Buttons: []model.IxButton{reply}}, {Body: "Second", Buttons: []model.IxButton{link}}}},
		{Type: model.IxTypeOffer, Body: "Sale", Offer: model.IxOffer{Text: "10% off", Code: "TEN", URL: "https://example.com", For: ixOfferFor[1].d},
			Buttons: []model.IxButton{link}},
		{Type: model.IxTypeForm, Body: "Order", Footer: "Foot", Form: model.IxForm{Button: "Open", Steps: []model.IxStep{
			{Kind: model.IxStepPills, ID: "dish", Label: "What?", Options: []model.IxOption{
				{Title: "Soup", Default: true, Follow: []model.IxStep{{ID: "hot", Label: "How hot?", Custom: true, Options: []model.IxOption{{Title: "Mild"}, {Title: "Hot"}}}}}, {Title: "Rice"}}},
			{ID: "extras", Label: "Extras", Multiple: true, Custom: true, Button: "Go on", Options: []model.IxOption{{Title: "Egg", Default: true}, {Title: "Chili", Default: true}}},
			{Kind: model.IxStepText, Label: "You", Fields: []model.IxField{{ID: "who", Label: "Name", Required: true}, {ID: "street", Label: "Street", Default: "Main"}}}}}},
		{Type: model.IxTypePayment, Body: "Pay {name}", Payment: model.IxPayment{Ref: "A-1", Currency: "BRL", Items: []model.IxItem{{Name: "Mug", Price: "{price}", Count: "2"}, {Name: "Box", Price: "5"}},
			Tax: "1", Shipping: "2", Discount: "3", Methods: []model.IxMethod{{Kind: model.IxPayPixKey, Name: "Loja", Key: "pix@example.com"}, {URL: "https://example.com"},
				{Kind: model.IxPayBoleto, Code: "123"}, {Kind: model.IxPayPixCode, Name: "Loja", Key: "pix@example.com", Code: "000201"}}}},
		{Type: model.IxTypePayment, Body: "Total", Header: model.IxHeader{Kind: model.IxHeaderText, Title: "Head"}, Payment: model.IxPayment{Currency: "MXN", Total: "10",
			Methods: []model.IxMethod{{Kind: model.IxPayAccount, Account: "mobile_money", NumberKind: "a_new_one", Number: "1", Name: "Rey", Bank: "X"}}}},
		{Type: model.IxTypePayment, Body: "Pay", Payment: model.IxPayment{Kind: model.IxPayRequest, Button: "Pay", Total: "10", Currency: "USD", Methods: []model.IxMethod{{URL: "https://example.com"}}}},
		{Type: model.IxTypePayment, Body: "Pix", Payment: model.IxPayment{Kind: model.IxPayPix, Methods: []model.IxMethod{{Kind: model.IxPayPixKey, Name: "Loja", Key: "pix@example.com"}}}},
		{Type: model.IxTypePayment, Body: "Sent", Payment: model.IxPayment{Kind: model.IxPayUpdate, Ref: "A-1", Status: "shipped", Paid: "captured"}},
		{Type: model.IxTypePayment, Body: "Due", Payment: model.IxPayment{Kind: model.IxPayReminder, Button: "Pay", URL: "https://example.com", Title: "Invoice", Total: "$1", Due: "Monday"}},
	}
}

// TestFlowMessageLoads opens the builder with a message of each type and
// closes it: nothing of the message may get lost.
func TestFlowMessageLoads(t *testing.T) {
	ft := newFlowTest(t)
	b := ft.put(flowInteractive)
	for _, d := range fullDrafts() {
		b.msg = bot.NewInteractive(d)
		want, err := json.Marshal(b.msg)
		if err != nil {
			t.Fatal(err)
		}
		undo := len(ft.f.undo)
		ft.frame()
		ft.frame()
		ft.btn("flow:msg")
		if ft.f.writing != b.id {
			t.Fatalf("%s: the builder didn't open", d.Type.Label())
		}
		ft.btn("ix:send")
		got, _ := json.Marshal(b.msg)
		if ft.f.writing != 0 || string(got) != string(want) {
			t.Errorf("%s became\n%s, was\n%s", d.Type.Label(), got, want)
		}
		if len(ft.f.undo) != undo {
			t.Errorf("%s: looking at it is a step to undo", d.Type.Label())
		}
	}
}

// TestFlowMessage writes a list in the builder. Each row gets a path, whose
// wire stays with it as rows are renamed and taken out.
func TestFlowMessage(t *testing.T) {
	ft := newFlowTest(t)
	f := ft.f
	b := ft.put(flowInteractive)
	if b.missing() == "" {
		t.Error("an empty message is missing nothing")
	}
	list := slices.Index(model.IxTypes[:], model.IxTypeList)
	ft.btn("flow:msgtype:" + itoa(list))
	ix := &ft.u.dialog.ix
	if f.writing != b.id || ix.typ != model.IxTypeList {
		t.Fatal("the builder didn't open for a list")
	}
	ix.body.SetText("Pick, ")
	ix.body.SetCaret(6, 6)
	ft.btn("ix:var:0")
	if got := ix.body.Text(); got != "Pick, {name}" {
		t.Errorf("a variable's pill made %q", got)
	}
	ix.list.label.SetText("Open")
	sec := ix.list.sections[0]
	for len(sec.rows) < 3 {
		sec.rows = append(sec.rows, newIxRow())
	}
	for i, s := range []string{"Tea", "Coffee", "Milk"} {
		sec.rows[i].title.SetText(s)
	}
	ft.key(key.NameEscape, 0) // closes the builder alone, and keeps it
	if f.writing != 0 || ft.u.dialog.kind != dialogFlow {
		t.Fatal("Esc didn't go back to the editor")
	}
	if got := b.paths(); !slices.Equal(got, []string{"Tea", "Coffee", "Milk", "No answer"}) || b.missing() != "" {
		t.Fatalf("paths %q, missing %q", got, b.missing())
	}
	to := make([]*flowBlock, 4)
	for i := range to {
		to[i] = f.add(flowSend, f.below())
		f.connect(b.id, i, to[i].id)
	}

	ft.btn("flow:msg")
	ix = &ft.u.dialog.ix
	rows := ix.list.sections[0].rows
	rows[2].title.SetText("Oat milk")
	ix.list.sections[0].rows = slices.Delete(rows, 0, 1)
	ft.btn("ix:send")
	if got := b.paths(); !slices.Equal(got, []string{"Coffee", "Oat milk", "No answer"}) {
		t.Fatalf("paths %q", got)
	}
	if !ft.wired(b, 0, to[1]) || !ft.wired(b, 1, to[2]) || !ft.wired(b, 2, to[3]) || len(f.links) != 6 {
		t.Errorf("the wires moved: %v", f.links)
	}
	ft.check()
	f.back(false)
	if b = f.block(b.id); len(b.paths()) != 4 || !ft.wired(b, 0, to[0]) || !ft.wired(b, 3, to[3]) {
		t.Errorf("undone: %q, %v", b.paths(), f.links)
	}
}

// TestFlowForms draws every kind's form and chat, and keeps each through
// bot.Block and JSON.
func TestFlowForms(t *testing.T) {
	ft := newFlowTest(t)
	ft.f.flowState = flowState{}
	for i := range flowSpecs {
		b := ft.put(flowKind(i))
		if ft.f.sel != b.id || b.data().Kind != flowSpecs[i].id {
			t.Fatalf("%s isn't chosen", flowSpecs[i].name)
		}
		if b.ways() != len(b.paths()) {
			t.Errorf("%s has %d ways and %q", flowSpecs[i].name, b.ways(), b.paths())
		}
		_ = b.about(ft.u)
	}
	want, err := json.Marshal(ft.f.flow())
	if err != nil {
		t.Fatal(err)
	}
	var w bot.Flow
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatal(err)
	}
	g := newFlowForm()
	g.load(&w)
	if got, _ := json.Marshal(g.flow()); string(got) != string(want) {
		t.Errorf("kept as\n%s\nwas\n%s", got, want)
	}
	ft.f.whole = true
	ft.rest()
}

// TestFlowReturns tells code that keeps nothing.
func TestFlowReturns(t *testing.T) {
	for code, want := range map[string]bool{
		"const t = await res.text();":       false,
		"if (!x) return;\nawait res.text()": false,
		"return\n  await res.text();":       false,
		"if (!x) { return }":                false,
		"return await res.text();":          true,
		"return (await res.json()).price":   true,
		"ctx.vars.result = 1":               true,
		"ctx.vars['result'] = 1":            true,
		"const returned = 1":                false,
	} {
		if flowReturns(code, "result") != want {
			t.Errorf("%q: %v", code, !want)
		}
	}
}

// TestFlowChooseKeepsOtherwise adds and takes out ways: Otherwise's wire
// stays with it.
func TestFlowChooseKeepsOtherwise(t *testing.T) {
	ft := newFlowTest(t)
	f := ft.f
	b := ft.put(flowChoose)
	last := f.add(flowSend, f.below())
	f.connect(b.id, 2, last.id)
	f.addLine(b)
	if !ft.wired(b, 3, last) {
		t.Errorf("after adding a way: %v", f.links)
	}
	f.dropLine(b, 0)
	if !ft.wired(b, 2, last) || len(b.paths()) != 3 {
		t.Errorf("after taking one out: %v of %q", f.links, b.paths())
	}
}

// TestFlowSaved saves a flow from the editor, which then answers in a chat,
// and opens it again.
func TestFlowSaved(t *testing.T) {
	ft := newFlowTest(t)
	st, u := ft.slashTest, ft.u
	ft.btn("flow:on")
	list := u.bots.List()
	if len(list) != 1 || !list[0].On || list[0].Flow == nil || !u.bots.Enabled() {
		t.Fatalf("saved %+v, bots on: %v", list, u.bots.Enabled())
	}
	id := list[0].ID
	if ft.f.id != id || !ft.f.on || ft.f.changed() || u.flows.form != nil {
		t.Errorf("the editor has %q, on %v, changed %v", ft.f.id, ft.f.on, ft.f.changed())
	}
	st.b.Receive("rina", "Rina Kartika", "menu")
	st.until("the buttons", func() bool {
		ms := st.b.Messages("rina", 1)
		return len(ms) == 1 && ms[0].FromMe && len(ms[0].Buttons) == 2
	})
	st.b.Receive("rina", "Rina Kartika", "Order")
	st.until("the question", func() bool { return st.lastIn("rina") == "How many?" })
	ft.frame()
	if log := u.bots.Log(id); len(log) == 0 {
		t.Error("nothing in its log")
	}

	// Closed with a change unsaved, the change is there the next time.
	ft.f.choose(0)
	ft.put(flowRead)
	n := len(ft.f.blocks)
	ft.btn("flow:close")
	st.until("closed", func() bool { return u.dialog.kind == dialogNone })
	settingRowByKey(t, u, "bot:"+id)
	if len(u.bots.Find(id).Flow.Blocks) == n || u.flows.saved[id] != ft.f {
		t.Fatal("the change was saved, or lost")
	}
	u.openBot(*u.bots.Find(id))
	ft.rest()
	if u.dialog.flow != ft.f || len(ft.f.blocks) != n || !ft.f.changed() {
		t.Fatal("the change is gone")
	}
	ft.btn("flow:save")
	if ft.f.changed() || len(u.bots.Find(id).Flow.Blocks) != n || !u.bots.Find(id).On {
		t.Error("Save didn't")
	}

	// One that can't run is kept, off, and says why.
	ft.put(flowSend)
	ft.f.push()
	send := ft.f.blocks[len(ft.f.blocks)-1]
	send.text = ""
	ft.f.connect(ft.one(flowAsk).id, 0, send.id)
	ft.btn("flow:save")
	if x := u.bots.Find(id); x.On || ft.f.on || len(x.Flow.Blocks) != n+1 || !strings.Contains(u.toastMsg.text, "it's off") {
		t.Errorf("kept on %v with %d blocks, saying %q", x.On, len(x.Flow.Blocks), u.toastMsg.text)
	}

	// Turned off, it keeps what isn't saved apart.
	ft.f.fields.text.SetText("Done")
	ft.frame()
	ft.btn("flow:save")
	ft.btn("flow:on")
	if !u.bots.Find(id).On {
		t.Fatal("it doesn't go on")
	}
	ft.put(flowRead)
	ft.btn("flow:on")
	if x := u.bots.Find(id); x.On || ft.f.on || len(x.Flow.Blocks) != n+1 || !ft.f.changed() {
		t.Errorf("turned off: on %v, %d blocks, changed %v", x.On, len(x.Flow.Blocks), ft.f.changed())
	}

	ft.f.choose(0)
	ft.frame()
	ft.btn("flow:remove")
	ft.btn("dialog:2") // Cancel goes back to the editor
	if u.dialog.flow != ft.f || u.bots.Find(id) == nil || !ft.f.changed() {
		t.Fatal("Cancel didn't go back")
	}
	ft.rest()
	ft.btn("flow:remove")
	ft.btn("dialog:1")
	if u.bots.Find(id) != nil || u.flows.saved[id] != nil {
		t.Error("it's still there")
	}
}

// TestFlowExample opens an example, which stays an example until it's saved.
func TestFlowExample(t *testing.T) {
	ft := newFlowTest(t)
	u := ft.u
	ft.btn("flow:close")
	ft.until("closed", func() bool { return u.dialog.kind == dialogNone })
	x := bot.Examples[flowShop].Bot
	if err := x.Check(); err != nil {
		t.Fatal(err)
	}
	u.openBot(x)
	ft.f = u.dialog.flow
	ft.rest()
	ft.check()
	if ft.f.changed() || len(u.bots.List()) != 0 {
		t.Error("opening it changed something")
	}

	// Its chat: a row of the list, then a question that wants a number.
	ft.f.trying = true
	ft.frame()
	ft.say("menu")
	i := slices.IndexFunc(ft.f.try.waiting(), func(a model.IxAnswer) bool { return a.Label == "Tea" })
	if i < 0 {
		t.Fatalf("it offers %v", ft.f.try.waiting())
	}
	u.flowAnswer(ft.f, ft.one(flowInteractive), ft.f.try.waiting(), i)
	ft.rest()
	ft.rest()
	ft.say("lots")
	if ft.f.try.at != ft.one(flowAsk).id || ft.f.try.tries != 1 {
		t.Error("it took lots for a number")
	}
	ft.say("2")
	ft.rest()
	ft.rest()
	all := strings.Join(ft.tried(), "\n")
	if !strings.Contains(all, "2 × Tea, coming up! That's order 1 from you.") {
		t.Errorf("the chat says\n%s", all)
	}
	ft.f.try.reset()
	if len(ft.f.try.kept) != 0 {
		t.Error("starting over keeps the count")
	}
	ft.btn("flow:save")
	if l := u.bots.List(); len(l) != 1 || l[0].On || bot.Examples[flowShop].Bot.ID != "" {
		t.Errorf("saved %+v", l)
	}
}

// TestFlowTryCode runs a flow's code in its chat: what it returns is used,
// what it sends shows there, and a mistake says so.
func TestFlowTryCode(t *testing.T) {
	ft := newFlowTest(t)
	f := ft.f
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hi" {
			w.WriteHeader(404)
		}
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()
	f.flowState, f.sel = flowState{}, 0
	c := []*flowBlock{f.add(flowMessage, image.Point{}), f.add(flowCode, image.Pt(300, 0)), f.add(flowIf, image.Pt(600, 0)),
		f.add(flowSend, image.Pt(900, 0)), f.add(flowSend, image.Pt(900, 300))}
	for i, l := range [][3]int{{0, 0, 1}, {1, 0, 2}, {2, 0, 3}, {2, 1, 4}} {
		if !f.connect(c[l[0]].id, l[1], c[l[2]].id) {
			t.Fatalf("wire %d", i)
		}
	}
	c[0].match, c[0].lines = bot.Command, []string{"/get"}
	code := "const res = await fetch(ctx.args[0]);\nif (!res.ok) return false;\n"
	c[1].text, c[1].save = code+"return await res.text();", "result"
	c[2].what, c[2].match, c[2].lines = "result", bot.Exact, []string{"false"}
	c[3].text, c[4].text = "Failed", "Got {result}"
	f.trying = true
	ft.frame()
	try := func(say string) string {
		t.Helper()
		f.try.reset()
		ft.f.try.say.SetText(say)
		ft.btn("flow:say")
		ft.until("the end", func() bool { return f.try.at == 0 && !f.try.busy })
		return strings.Join(ft.tried(), "\n")
	}
	if s := try("/get " + srv.URL + "/hi"); !strings.Contains(s, "bot: Got hello") {
		t.Errorf("a page:\n%s", s)
	}
	if s := try("/get " + srv.URL + "/gone"); !strings.Contains(s, "bot: Failed") {
		t.Errorf("no page:\n%s", s)
	}
	if s := try("/get nothing"); strings.Contains(s, "bot: ") || !strings.Contains(s, "Run JavaScript: Line 1") || !strings.Contains(s, "stops here") {
		t.Errorf("no address:\n%s", s)
	}
	c[1].text = code
	if s := try("/get " + srv.URL + "/hi"); !strings.Contains(s, "returned nothing") || strings.Contains(s, "{result}\n") || !strings.Contains(s, "bot: Got") {
		t.Errorf("nothing returned:\n%s", s)
	}
	n := len(ft.b.Messages("rina", 1000))
	c[1].text = "console.log('one'); await ctx.reply('hi ' + ctx.sender.name); await ctx.react('👍'); await sock.sendMessage('rina', { text: 'there' }); return 1"
	s := try("/get x")
	for _, want := range []string{"one", "bot: hi Rina Kartika", "Reacts with 👍", "Writes in Rina", "bot: there", "bot: Got 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if len(ft.b.Messages("rina", 1000)) != n {
		t.Error("it reached the account")
	}
	// Without a chat open too, whose composer isn't there to take it.
	ft.u.selected = nil
	c[1].text = "return 'alone'"
	if s := try("/get x"); !strings.Contains(s, "bot: Got alone") {
		t.Errorf("without a chat:\n%s", s)
	}
	// Names nothing gives are told apart from those something does.
	c[4].text = "{result} {name} {arg3} {resutl}"
	if got := f.unknown(c[4]); !slices.Equal(got, []string{"resutl"}) {
		t.Errorf("unknown: %v", got)
	}
	// Closed midway, it's dropped.
	c[1].text = "await new Promise((r) => setTimeout(r, 60000))"
	f.try.say.SetText("/get x")
	ft.btn("flow:say")
	ft.until("the code", func() bool { return f.try.busy })
	ft.btn("flow:close")
	ft.until("closed", func() bool { return ft.u.dialog.kind == dialogNone })
	if f.try.busy || f.try.trial != nil || f.try.at != 0 {
		t.Error("it goes on")
	}
}

// TestFlowTryForm fills in a form in the chat to try a flow in: its answers
// go on along Answered, each kept under its name. A payment that a value
// makes no amount of isn't sent, as for real.
func TestFlowTryForm(t *testing.T) {
	ft := newFlowTest(t)
	form := ft.put(flowInteractive)
	form.msg = bot.NewInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "What can we get you?", Form: model.IxForm{Button: "Order", Steps: []model.IxStep{
		{Kind: model.IxStepPills, ID: "dish", Label: "Dish?", Options: []model.IxOption{{Title: "Rice"}, {Title: "Noodles", Follow: []model.IxStep{
			{Label: "How hot?", Options: []model.IxOption{{Title: "Mild"}, {Title: "Very hot"}}}}}}},
		{Kind: model.IxStepText, Label: "Where to?", Fields: []model.IxField{{Label: "Address", Required: true}, {Label: "Phone"}}}}}})
	pay := ft.put(flowInteractive)
	pay.msg = bot.NewInteractive(&model.InteractiveDraft{Type: model.IxTypePayment, Body: "{dish}, {how_hot}, to {address}", Payment: model.IxPayment{Currency: "USD",
		Items: []model.IxItem{{Name: "{dish}", Price: "{phone}"}}, Methods: []model.IxMethod{{URL: "https://example.com"}}}})
	ft.f.connect(ft.one(flowMessage).id, 0, form.id)
	ft.f.connect(form.id, 0, pay.id)
	ft.btn("flow:tab:1")
	order := func(phone string) {
		ft.t.Helper()
		ft.btn("flow:again")
		ft.say("menu")
		tr := &ft.f.try
		if tr.at != form.id || len(tr.items) != 2 {
			t.Fatalf("at %d with %q", tr.at, ft.tried())
		}
		ft.btn("mbtn:" + tr.items[1].msg.ID + ":0")
		if tr.fill == nil {
			t.Fatal("the form didn't open")
		}
		ft.btn("flow:form:close")
		if tr.fill != nil || tr.at != form.id {
			t.Fatal("the form didn't close")
		}
		ft.u.lastButton.key = "" // not a double click
		ft.btn("mbtn:" + tr.items[1].msg.ID + ":0")
		ft.btn("flow:form:q:dish:1")
		ft.btn("flow:form:q:how_hot:1")
		ft.btn("flow:form:go")
		ft.btn("flow:form:go") // the address is missing
		if tr.fill == nil || tr.fill.step != 1 {
			t.Fatal("a form without its required answer went")
		}
		tr.fill.text("address").SetText("Main St 1")
		tr.fill.text("phone").SetText(phone)
		ft.btn("flow:form:go")
		for range 100 {
			ft.frame()
		}
		if tr.fill != nil || tr.vars["dish"] != "Noodles" || tr.vars["how_hot"] != "Very hot" || tr.vars["address"] != "Main St 1" {
			t.Fatalf("the answers are %q", tr.vars)
		}
	}
	order("12.50")
	said := "*Dish?*\nNoodles\n*How hot?*\nVery hot\n*Address*\nMain St 1\n*Phone*\n"
	ft.expect("menu", "bot: What can we get you?", said+"12.50", "bot: Noodles, Very hot, to Main St 1", "# The flow ends here.")
	if m := ft.f.try.items[3].msg; m.Payment == nil || m.Payment.Total != "$12.50" || m.Payment.Title != "Noodles" {
		t.Fatalf("the payment is %+v", m.Payment)
	}
	// Nobody answers it: its sheet goes with it.
	ft.btn("flow:again")
	ft.say("menu")
	ft.u.lastButton.key = ""
	ft.btn("mbtn:" + ft.f.try.items[1].msg.ID + ":0")
	if ft.f.try.fill == nil {
		t.Fatal("the form didn't open")
	}
	ft.f.try.follow(ft.f, ft.f.block(form.id), 1)
	if ft.f.try.fill != nil {
		t.Fatal("the form stayed open after its wait")
	}
	order("call me")
	if got := ft.tried(); len(got) != 4 || !strings.Contains(got[3], "the message wasn't sent. Write item 1's price as an amount") || ft.f.try.at != 0 {
		t.Fatalf("a price that is no amount: %q", got)
	}
}
