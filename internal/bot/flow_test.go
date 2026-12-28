package bot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/auto"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

func (f *fake) ManageGroup(r model.GroupRequest) {
	f.did = append(f.did, "group "+strings.Join(r.Members, ","))
	f.evs = append(f.evs, model.GroupEvent{Ref: r.Ref, ChatID: r.ChatID})
}
func (f *fake) Delete(m *model.Message, all bool) { f.did = append(f.did, "delete "+m.Text) }
func (f *fake) Forward(ms []*model.Message, chats []string) {
	f.did = append(f.did, "forward to "+chats[0])
}
func (f *fake) Info(string) *model.ChatInfo { return f.info }
func (f *fake) SendPoll(c string, p model.Poll) *model.Message {
	return f.Send(c, model.Draft{Text: p.Question + ": " + strings.Join(p.Options, "/")})
}
func (f *fake) SendInteractive(c string, d model.InteractiveDraft) *model.Message {
	f.ix = append(f.ix, d)
	return f.Send(c, model.Draft{Text: d.Body})
}

// wired is a flow of blocks, each numbered from 1, and wires "1>2" or, from
// another path than the first, "2.1>3".
func wired(links string, blocks ...Block) *Flow {
	f := &Flow{Blocks: blocks}
	for i := range f.Blocks {
		f.Blocks[i].ID = i + 1
	}
	for _, l := range strings.Fields(links) {
		from, to, _ := strings.Cut(l, ">")
		a, p, _ := strings.Cut(from, ".")
		n := func(s string) int {
			if s == "" {
				return 0
			}
			return int(s[0]-'0')*map[bool]int{true: 10, false: 1}[len(s) > 1] + map[bool]int{true: int(s[len(s)-1] - '0')}[len(s) > 1]
		}
		f.Links = append(f.Links, Link{n(a), n(p), n(to)})
	}
	return f
}

func on(words ...string) Block { return Block{Kind: OnMessage, Match: Exact, Lines: words} }
func send(text string) Block   { return Block{Kind: DoSend, Text: text} }

// startFlow runs a flow, connected.
func startFlow(t *testing.T, f *Flow) *rig {
	t.Helper()
	r := start(t, Bot{Flow: f})
	r.f.evs = append(r.f.evs, model.ConnEvent{State: model.StateOnline, MeID: "me@lid"})
	r.settle()
	return r
}

func (r *rig) want(texts ...string) {
	r.t.Helper()
	r.settle()
	if got := r.texts(); !slices.Equal(got, texts) {
		r.t.Fatalf("sent %q, want %q; log %v", got, texts, r.b.Log(r.b.List()[0].ID))
	}
}

// restart closes the backend, and opens another on what it kept.
func (r *rig) restart() {
	r.b.Close()
	r.b = Wrap(auto.Wrap(r.f, time.Now), r.b.dir, r.b.now)
	r.b.Start(func() {})
	r.t.Cleanup(r.b.Close)
	r.f.evs = append(r.f.evs, model.ConnEvent{State: model.StateOnline, MeID: "me@lid"})
	r.settle()
}

func TestFlowAsks(t *testing.T) {
	r := startFlow(t, wired("1>2 2>3 2.1>4", on("order"), Block{Kind: DoAsk, Text: "How many, {first}?", Save: "How Many", Want: WantNumber, Unit: 1},
		send("{how_many} coming"), send("too bad")))
	r.says("rina", "order")
	r.want("How many, Budi?")
	// Someone else's message in another chat isn't the answer, nor is one
	// that isn't a number.
	r.says("budi", "3")
	r.says("rina", "lots")
	r.want("How many, Budi?", "Please answer with a number.")
	// It goes on after a restart.
	r.restart()
	r.says("rina", "2")
	r.want("How many, Budi?", "Please answer with a number.", "2 coming")
	// Three wrong answers are no answer.
	r.f.sent = nil
	r.says("rina", "order")
	for range 3 {
		r.says("rina", "x")
	}
	r.want("How many, Budi?", "Please answer with a number.", "Please answer with a number.", "too bad")
	// Neither is none in time.
	r.f.sent = nil
	r.says("rina", "order")
	now := time.Now().Add(11 * time.Minute)
	r.b.now = func() time.Time { return now }
	r.b.due()
	r.want("How many, Budi?", "too bad")
	// A flow saved anew forgets what it asked.
	r.f.sent = nil
	r.b.now = time.Now
	r.says("rina", "order")
	_, _ = r.b.Save(*r.b.List()[0])
	r.says("rina", "2")
	r.want("How many, Budi?")
	if len(r.b.flows.waits) != 0 || r.f.prefs[prefWaits] != "" {
		t.Errorf("%d wait, kept %q", len(r.b.flows.waits), r.f.prefs[prefWaits])
	}
}

// pressed is the answer to a message's button, as WhatsApp brings it.
func (r *rig) pressed(chat, who, to, id, label string) {
	r.f.payload = `{"messageContextInfo":{"x":1},"templateButtonReplyMessage":{"selectedID":"` + id + `","contextInfo":{"quotedMessage":{"selectedID":"no"}}}}`
	r.n++
	r.gets(&model.Message{ID: "p" + string(rune('A'+r.n)), ChatID: chat, Text: label, Time: time.Now(), Sender: who, SenderID: who + "@lid",
		Quote: &model.Quote{ID: to}})
	r.f.payload = ""
}

// TestFlowManyWait: however many wait, none is dropped, each is kept apart,
// and a restart finds them all.
func TestFlowManyWait(t *testing.T) {
	r := startFlow(t, wired("1>2 2>3 4>5 5>5", on("remind me"), Block{Kind: DoWait, Num: 1, Unit: 2}, send("it's time"),
		on("play"), Block{Kind: DoButtons, Text: "Again?", Lines: []string{"Yes"}}))
	r.says("rina", "remind me")
	r.says("rina", "play")
	const many = 700
	for range many {
		r.pressed("rina", "rina", "sent"+string(rune('a'+r.f.n)), "1", "Yes")
	}
	if n := len(r.b.flows.waits); n != many+2 || len(r.f.sent) != many+1 {
		t.Fatalf("%d wait, %d sent", n, len(r.f.sent))
	}
	r.restart()
	if n := len(r.b.flows.waits); n != many+2 {
		t.Fatalf("%d wait after a restart", n)
	}
	now := time.Now().Add(time.Hour + time.Minute)
	r.b.now = func() time.Time { return now }
	r.b.due()
	r.settle()
	if got := r.texts(); got[len(got)-1] != "it's time" {
		t.Errorf("the reminder is gone: %q", got[len(got)-1])
	}
	// Those that are over leave nothing, and their numbers are used again.
	now = now.Add(48 * time.Hour)
	r.b.due()
	r.settle()
	for k, v := range r.f.prefs {
		if strings.HasPrefix(k, prefWait) && v != "" {
			t.Fatalf("%s is still kept", k)
		}
	}
	r.b.now = time.Now
	r.says("rina", "play")
	if len(r.b.flows.slots) > many+2 || r.f.prefs[prefWaits] == "" {
		t.Errorf("%d numbers, kept %q", len(r.b.flows.slots), r.f.prefs[prefWaits])
	}
}

// TestFlowPressedQuoted: IDs are the same in every message, so a press goes
// to the one it quotes, though a form that waits has it read.
func TestFlowPressedQuoted(t *testing.T) {
	form := Block{Kind: DoInteractive, Message: NewInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "Form",
		Form: model.IxForm{Button: "Open", Steps: []model.IxStep{{Label: "Dish", Options: []model.IxOption{{Title: "Rice"}}}}}})}
	r := startFlow(t, wired("1>2 2>3 4>5 5>6 7>8", on("one"), Block{Kind: DoButtons, Text: "First?", Lines: []string{"Red"}}, send("red"),
		on("two"), Block{Kind: DoButtons, Text: "Second?", Lines: []string{"Blue"}}, send("blue"), on("three"), form))
	for _, s := range []string{"one", "two", "three"} {
		r.says("rina", s)
	}
	if a, b := r.f.ix[0].Buttons[0].ID, r.f.ix[1].Buttons[0].ID; a != b {
		t.Fatalf("the IDs are %q and %q", a, b)
	}
	r.pressed("rina", "22", "sentb", r.f.ix[0].Buttons[0].ID, "Red")
	if got := r.texts(); got[len(got)-1] != "red" {
		t.Errorf("it went on with %q", got)
	}
}

// TestFlowDraftIDs: a button without an ID gets one that no {value} makes.
func TestFlowDraftIDs(t *testing.T) {
	b := Block{Kind: DoInteractive, Message: NewInteractive(&model.InteractiveDraft{Body: "Hi", Buttons: []model.IxButton{
		{Kind: model.IxQuickReply, Label: "A"}, {Kind: model.IxQuickReply, Label: "B", ID: "{choice}"}}})}
	d, _ := b.Draft(map[string]string{"choice": "wz1"})
	if x, y := d.Buttons[0].ID, d.Buttons[1].ID; x == y || y != "wz1" {
		t.Errorf("the IDs are %q and %q", x, y)
	}
	if got := Names("{Preço} {größe} \\{não}"); !slices.Equal(got, []string{"preço", "größe"}) {
		t.Errorf("names %q", got)
	}
	code := Block{Kind: DoCode, Text: `vars['数量'] = 1; vars.né = 2; vars.total = 3`}
	for n, want := range map[string]bool{"数量": true, "né": true, "total": true, "数": false, "tot": false, "n": false} {
		if code.SetsVar(n) != want {
			t.Errorf("sets %s: %v", n, !want)
		}
	}
}

func TestFlowInteractive(t *testing.T) {
	d := &model.InteractiveDraft{Type: model.IxTypeButtons, Body: "Hi {first}", Buttons: []model.IxButton{
		{Kind: model.IxQuickReply, Label: "Yes"}, {Kind: model.IxURL, Label: "Site", URL: "https://example.com/{text}"},
		{Kind: model.IxSingleSelect, Label: "Pick", Sections: []model.ListSection{{Rows: []model.ListRow{{Title: "Same"}, {ID: "b", Title: "Same"}}}}},
		{Kind: model.IxSendLocation}}}
	b := Block{Kind: DoInteractive, Message: NewInteractive(d), Unit: 2}
	if got := b.Paths(); !slices.Equal(got, []string{"Yes", "Same", "Same", "Send location", "No answer"}) || b.Missing() != "" {
		t.Fatalf("paths %q, missing %q", got, b.Missing())
	}
	r := startFlow(t, wired("1>2 2>3 2.1>4 2.2>5 2.3>6 2.4>7", on("go"), b, send("yes from {name}"), send("first"), send("second {button}"),
		send("at {lat},{lng}"), send("none")))
	r.says("rina", "go")
	r.want("Hi Budi")
	if sent := r.f.ix[0]; sent.Buttons[1].URL != "https://example.com/go" || sent.Buttons[0].ID == "" {
		t.Errorf("sent %+v", sent)
	}
	msg := "sentb"
	r.pressed("rina", "Budi", msg, "b", "Same") // two rows say it: the ID tells
	r.want("Hi Budi", "second Same")
	r.restart()
	r.pressed("rina", "Tono", msg, r.f.ix[0].Buttons[0].ID, "Yes") // another, and someone else
	r.want("Hi Budi", "second Same", "yes from Tono")
	r.gets(&model.Message{ID: "loc", ChatID: "rina", SenderID: "x@lid", Media: model.MediaLocation, Location: &model.Location{Lat: 1.5, Lng: 2},
		Time: time.Now(), Quote: &model.Quote{ID: msg}})
	r.want("Hi Budi", "second Same", "yes from Tono", "at 1.5,2")
	// Pressed, it's no "No answer".
	at := time.Now().Add(25 * time.Hour)
	r.b.now = func() time.Time { return at }
	r.b.due()
	r.want("Hi Budi", "second Same", "yes from Tono", "at 1.5,2")
	// What was typed counts too, when nothing was pressed.
	r.b.now = time.Now
	r.f.sent = nil
	r.says("rina", "go")
	r.says("rina", " yes")
	r.want("Hi Budi", "yes from Budi Santoso")
}

// Every type of the Interactive message builder is sent, and its answers
// have paths of their own.
func TestFlowMessageTypes(t *testing.T) {
	reply := model.IxButton{Kind: model.IxQuickReply, Label: "A"}
	link := model.IxButton{Kind: model.IxURL, Label: "L", URL: "https://a.b"}
	card := model.IxCard{Header: model.IxHeader{Kind: model.IxHeaderImage, File: "/x.png", Thumb: []byte("x")}, Body: "c", Buttons: []model.IxButton{reply}}
	for _, c := range []struct {
		d     model.InteractiveDraft
		paths int
	}{
		{model.InteractiveDraft{Type: model.IxTypeButtons, Body: "b", Buttons: []model.IxButton{link}}, 1},
		{model.InteractiveDraft{Type: model.IxTypeList, Body: "b", List: model.IxButton{Label: "Open", Sections: []model.ListSection{{Rows: []model.ListRow{{Title: "x"}, {Title: "y"}}}}}}, 3},
		{model.InteractiveDraft{Type: model.IxTypeCarousel, Body: "b", Cards: []model.IxCard{card, card}}, 3},
		{model.InteractiveDraft{Type: model.IxTypeOffer, Body: "b", Offer: model.IxOffer{Text: "o", Code: "c"}, Buttons: []model.IxButton{reply}}, 2},
		{model.InteractiveDraft{Type: model.IxTypeForm, Body: "b", Form: model.IxForm{Button: "Open", Steps: []model.IxStep{{Label: "Which?", Options: []model.IxOption{{Title: "x"}}}}}}, 2},
		{model.InteractiveDraft{Type: model.IxTypePayment, Body: "b", Payment: model.IxPayment{Currency: "USD", Total: "5", Methods: []model.IxMethod{{URL: "https://a.b"}}}}, 1},
	} {
		b := Block{ID: 2, Kind: DoInteractive, Message: NewInteractive(&c.d)}
		if n := len(b.Paths()); n != c.paths || b.Missing() != "" {
			t.Errorf("%s: %d paths, want %d; missing %q", c.d.Type.Label(), n, c.paths, b.Missing())
		}
		// Kept and read again, without the previews.
		s, err := json.Marshal(b)
		var got Block
		if err != nil || json.Unmarshal(s, &got) != nil || !slices.Equal(got.Paths(), b.Paths()) || got.Message.Draft.Type != c.d.Type || strings.Contains(string(s), `"Thumb":"`) {
			t.Errorf("%s: kept as %s, %v", c.d.Type.Label(), s, err)
		}
		r := startFlow(t, wired("1>2", on("go"), b))
		r.says("rina", "go")
		if len(r.f.ix) != 1 || r.f.ix[0].Type != c.d.Type {
			t.Errorf("%s: sent %+v", c.d.Type.Label(), r.f.ix)
		}
	}
}

// filled is the answer to a form, as WhatsApp brings it: phones wrap what was
// answered, and some apps don't say which form it is.
func (r *rig) filled(who, to, answers string, wrapped bool) {
	r.t.Helper()
	r.filledIn("rina", who, "22@lid", to, answers, wrapped)
}

func (r *rig) filledIn(chat, who, id, to, answers string, wrapped bool) {
	r.t.Helper()
	r.n++
	if wrapped {
		b, _ := json.Marshal(map[string]string{"response": answers})
		answers = string(b)
	}
	p, _ := json.Marshal(answers)
	m := &model.Message{ID: "form" + strconv.Itoa(r.n), ChatID: chat, Sender: who, SenderID: id, Text: "Sent", Time: time.Now()}
	if to != "" {
		m.Quote = &model.Quote{ID: to}
	}
	r.f.payloads = map[string]string{m.ID: `{"interactiveResponseMessage":{"body":{"text":"Sent"},"nativeFlowResponseMessage":{"name":"form_message","paramsJson":` + string(p) + `,"version":3}}}`}
	r.gets(m)
}

// A flow waits for its form, keeps each answer under its name, and goes on
// along Answered.
func TestFlowForm(t *testing.T) {
	form := model.IxForm{Button: "Order", Steps: []model.IxStep{
		{Kind: model.IxStepPills, Label: "What would you like?", Options: []model.IxOption{{Title: "{dish}", Follow: []model.IxStep{{ID: "hot", Label: "How hot, {first}?",
			Options: []model.IxOption{{Title: "Mild"}, {Title: "Very hot"}}}}}, {Title: "Rice"}}},
		{Label: "Extras", Multiple: true, Custom: true, Options: []model.IxOption{{Title: "Egg"}, {Title: "Fried onion"}}},
		{Kind: model.IxStepText, Label: "You", Fields: []model.IxField{{Label: "Name", Required: true}}}}}
	ask := Block{Kind: DoInteractive, Unit: 2, Message: NewInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "Hi", Form: form})}
	if got := ask.Keeps(); !slices.Equal(got, []string{"what_would_you_like", "hot", "extras", "form_name"}) {
		t.Fatalf("keeps %q", got)
	}
	r := startFlow(t, wired("1>2 2>3 3>4 3.1>5", on("go"), Block{Kind: DoSet, Save: "dish", Text: "Soup"}, ask,
		send("{form_name}: {what_would_you_like}, {hot}, {extras}. {name}"), send("Nothing")))
	r.says("rina", "go")
	msg := "sent" + string(rune('a'+r.f.n))
	if o := r.f.ix[0].Form.Steps[0].Options[0]; o.Title != "Soup" || r.f.ix[0].Form.Steps[0].ID != "what_would_you_like" {
		t.Fatalf("sent %+v", r.f.ix[0].Form)
	}
	r.says("rina", "Answered") // what its way on is called is no answer
	r.filled("Rina K", "another", `{"other":"x"}`, false)
	r.want("Hi")
	r.filled("Rina K", "", `{"what_would_you_like":"soup","hot":"very_hot","extras":["egg","fried_onion","more salt"],"form_name":"Rina"}`, false)
	r.want("Hi", "Rina: Soup, Very hot, Egg, Fried onion, more salt. Rina K")
	r.filled("Rina K", msg, `{"what_would_you_like":"rice","form_name":"R"}`, true)
	r.want("Hi", "Rina: Soup, Very hot, Egg, Fried onion, more salt. Rina K", "R: Rice, , . Rina K")

	// An answer by a name the flow has already would be lost.
	form.Steps[2].Fields[0].ID = "name"
	b := Block{Kind: DoInteractive, Message: NewInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "Hi", Form: form})}
	if s := b.Missing(); !strings.Contains(s, "can't be called name") {
		t.Errorf("an answer called name: %q", s)
	}
}

// A form in a group is answered to its sender, in private: the flow goes on
// in the group, and never quotes the answers there.
func TestFlowFormInGroup(t *testing.T) {
	ask := Block{Kind: DoInteractive, Message: NewInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "Hi",
		Form: model.IxForm{Button: "Order", Steps: []model.IxStep{{Label: "Dish", Options: []model.IxOption{{Title: "Rice"}, {Title: "Soup"}}}}}})}
	thanks, alone := send("{first}: {dish}"), send("Coming, {first}")
	thanks.Quote, alone.Quote, alone.To = true, true, ToSender
	r := startFlow(t, wired("1>2 2>3 3>4 4>5 5>6", on("go"), ask, thanks, Block{Kind: DoWait, Num: 60}, alone, Block{Kind: DoReact, Text: "👍"}))
	r.f.lids = map[string]string{"22@lid": "rina"}
	now := time.Now()
	clock := func() time.Time { return now }
	r.b.now = clock
	for range 2 {
		r.f.sent, r.f.to, r.f.liked = nil, nil, ""
		r.says("g@g.us", "go")
		to := "sent" + string(rune('a'+r.f.n))
		r.says("rina", "Rice") // what's only written there answers nothing
		r.filled("Rina K", "another", `{"other":"x"}`, false)
		r.filled("Rina K", "", `{"dish":"rice","address":"home"}`, false) // another form's, which says none
		r.want("Hi")
		r.filled("Rina K", to, `{"dish":"soup"}`, true)
		r.want("Hi", "Rina: Soup")
		r.restart()
		r.b.now = clock
		now = now.Add(2 * time.Minute)
		r.b.due()
		r.want("Hi", "Rina: Soup", "Coming, Rina")
		if want := []string{"g@g.us", "g@g.us", "rina"}; !slices.Equal(r.f.to, want) || r.f.liked != "rina" {
			t.Fatalf("sent to %q, reacted in %q", r.f.to, r.f.liked)
		}
		if a, b := r.f.sent[1].Reply, r.f.sent[2].Reply; a != nil || b == nil || b.ChatID != "rina" {
			t.Fatalf("quotes %+v in the group, %+v in private", a, b)
		}
	}
}

// Everyone in a group may fill in the same form: phones answer in private,
// quoting it, and WhatsApp Web in the group, quoting nothing.
func TestFlowFormShared(t *testing.T) {
	ask := Block{Kind: DoInteractive, Message: NewInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "Hi",
		Form: model.IxForm{Button: "Order", Steps: []model.IxStep{{Label: "Dish", Options: []model.IxOption{{Title: "Fried rice"}, {Title: "Soup"}}}}}})}
	r := startFlow(t, wired("1>2 2>3", on("go"), ask, send("{first}: {text}")))
	sent := func() string { return "sent" + string(rune('a'+r.f.n)) }
	r.says("g@g.us", "go")
	first := sent()
	r.filledIn("budi", "Budi", "1@lid", first, `{"dish":"soup"}`, false)
	r.filledIn("g@g.us", "Sari", "2@lid", "", `{"dish":"fried_rice"}`, false)
	r.filledIn("g@g.us", "Tono", "3@lid", "", `{"dish":"soup"}`, false)
	r.filled("Rina K", first, `{"dish":"soup"}`, true)
	// Not the form's: another message's, another form's, another group's, and
	// one in private that doesn't say what it answers.
	r.filledIn("g@g.us", "Sari", "2@lid", "else", `{"dish":"soup"}`, false)
	r.filledIn("g@g.us", "Sari", "2@lid", "", `{"size":"m"}`, false)
	r.filledIn("h@g.us", "Sari", "2@lid", "", `{"dish":"soup"}`, false)
	r.filledIn("sari", "Sari", "2@lid", "", `{"dish":"soup"}`, false)
	want := []string{"Hi", "Budi: *Dish*\nSoup", "Sari: *Dish*\nFried rice", "Tono: *Dish*\nSoup", "Rina: *Dish*\nSoup"}
	r.want(want...)
	if slices.ContainsFunc(r.f.to, func(c string) bool { return c != "g@g.us" }) {
		t.Fatalf("sent to %q", r.f.to)
	}
}

// TestFlowFormNotAsked: the answers to a group's form, in private, aren't
// what an Ask and wait there takes, though it asked later.
func TestFlowFormNotAsked(t *testing.T) {
	form := Block{Kind: DoInteractive, Message: NewInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "Hi",
		Form: model.IxForm{Button: "Order", Steps: []model.IxStep{{Label: "Dish", Options: []model.IxOption{{Title: "Soup"}}}}}})}
	r := startFlow(t, wired("1>2 2>3 4>5 5>6", on("go"), form, send("form {dish}"), on("ask"), Block{Kind: DoAsk, Text: "Name?", Save: "it"}, send("asked {it}")))
	r.f.lids = map[string]string{"22@lid": "rina"}
	r.says("g@g.us", "go")
	to := "sent" + string(rune('a'+r.f.n))
	r.says("rina", "ask")
	r.filled("Rina K", to, `{"dish":"soup"}`, true)
	r.says("rina", "Budi")
	r.want("Hi", "Name?", "form Soup", "asked Budi")
}

// The names a form's answers don't take are those every flow has.
func TestFormNames(t *testing.T) {
	names := slices.Clone(eventNames)
	for n := range (&Hit{}).Values(Sample{}) {
		names = append(names, n)
	}
	for _, n := range names {
		f := model.IxForm{Steps: []model.IxStep{{Label: n}}}
		if f.Name(); f.Steps[0].ID != "form_"+n {
			t.Errorf("%s is given to an answer: %s", n, f.Steps[0].ID)
		}
	}
}

// What {values} make of a payment is checked as it's sent, and said.
func TestFlowPayment(t *testing.T) {
	pay := Block{Kind: DoInteractive, Message: NewInteractive(&model.InteractiveDraft{Type: model.IxTypePayment, Body: "Pay",
		Payment: model.IxPayment{Currency: "USD", Items: []model.IxItem{{Name: "Tea", Price: "{price}"}}, Methods: []model.IxMethod{{URL: "https://a.b"}}}})}
	if s := pay.Missing(); s != "" {
		t.Fatalf("missing %q", s)
	}
	d, _ := pay.Draft(map[string]string{"price": "2.50"})
	if s, err := d.Payment.Sum(); err != nil || s.Total != 250 || !d.Ready() {
		t.Errorf("%+v, %v", s, err)
	}
	d, _ = pay.Draft(map[string]string{"price": "free"})
	if ps := d.Problems(); d.Ready() || ps[0].Text != "Write item 1's price as an amount, like 49.90." {
		t.Errorf("%+v", ps)
	}
}

func TestFlowLogic(t *testing.T) {
	set := func(name, v string, how, keep int) Block {
		return Block{Kind: DoSet, Save: name, Text: v, How: how, Keep: keep}
	}
	// Counts for good, turns, and picks a way.
	r := startFlow(t, wired("1>2 2>3 3>4 4>3 3.1>5 5>6 5.1>7 5.2>8", on("go"), set("n", "2", SetAdd, KeepPerson),
		Block{Kind: DoRepeat, Num: 2}, send("{turn}"), Block{Kind: DoChoose, What: "n", Match: Exact, Lines: []string{"2", "4"}}, send("two"), send("four"), send("more")))
	r.says("rina", "go")
	r.want("1", "2", "two")
	r.restart()
	r.f.sent = nil
	r.says("rina", "go")
	r.want("1", "2", "four")
	r.f.sent = nil
	r.gets(&model.Message{ID: "other", ChatID: "g@g.us", SenderID: "9@lid", Text: "go", Time: time.Now()})
	r.want("1", "2", "two") // another person's own

	// A loop without end goes on, a piece at a time, until it's turned off.
	r = startFlow(t, wired("1>2 2>3 3>2", on("go"), Block{Kind: DoRead}, Block{Kind: DoRead}))
	r.says("rina", "go")
	r.wait("loop", func() bool { return len(r.f.did) > 3*long })
	id, said := r.b.List()[0].ID, 0
	for _, l := range r.b.Log(id) {
		if strings.Contains(l.Text, "and goes on") {
			said++
		}
	}
	if said != 1 {
		t.Errorf("the log says %d times that it goes on", said)
	}
	_ = r.b.SetOn(id, false)
	r.settle()
	n := len(r.f.did)
	time.Sleep(40 * time.Millisecond)
	if r.settle(); len(r.f.did) != n {
		t.Error("it goes on though it's off")
	}
	v := map[string]string{"a": "10", "t": "Rp5", "e": " "}
	for _, c := range []struct {
		b    Block
		want bool
	}{
		{Block{What: "a", Match: Greater, Lines: []string{"9.5"}}, true}, {Block{What: "a", Match: Less, Lines: []string{"9.5"}}, false},
		{Block{What: "t", Match: Greater, Lines: []string{"1"}}, false}, {Block{What: "e", Match: Empty}, true},
		{Block{What: "a", Match: Exact, Lines: []string{"{a}"}}, true}, {Block{What: "a", Match: Regex, Lines: []string{`^\d{2}$`}}, true},
	} {
		c.b.Kind = DoIf
		if port, _, _ := c.b.Decide(v, nil, time.Now()); (port == 0) != c.want {
			t.Errorf("%+v: %d", c.b, port)
		}
	}
	if got := (&Block{How: SetAdd}).value("0.1", "0.2"); got != "0.3" {
		t.Errorf("0.1 + 0.2 = %s", got)
	}
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) } // the 21st is a Monday
	night := &Block{Clock: "22:00", Until: "06:00", Days: 1 << time.Monday}
	for _, c := range []struct {
		t    time.Time
		want bool
	}{{at(21, 23), true}, {at(22, 5), true}, {at(21, 5), false}, {at(22, 23), false}, {at(21, 12), false}} {
		if night.within(c.t) != c.want {
			t.Errorf("Monday night at %v: %v", c.t, !c.want)
		}
	}
	for _, c := range []struct {
		every, day int
		want       time.Time
	}{{Daily, 0, at(26, 9)}, {Weekdays, 0, at(28, 9)}, {Weekly, 3, at(30, 9)}} {
		if got := (&Block{Clock: "09:00", Every: c.every, Day: c.day}).nextTime(at(25, 10)); !got.Equal(c.want) {
			t.Errorf("every %d: %v, want %v", c.every, got, c.want)
		}
	}
}

func TestFlowWeb(t *testing.T) {
	var asked, body string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, body = r.URL.String(), ""
		if d := make([]byte, 100); r.Method == http.MethodPost {
			n, _ := r.Body.Read(d)
			body = string(d[:n])
		}
		if r.URL.Path == "/bad" {
			w.WriteHeader(500)
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"price":12.5,"name":"tea"}]}`))
	}))
	defer s.Close()
	r := startFlow(t, wired("1>2 2>3 3>4 3.1>4 4>5 4.1>6", Block{Kind: OnMessage, Match: Starts, Lines: []string{"price"}},
		Block{Kind: DoWeb, Text: s.URL + "/x?q={args}", Part: "items.0.price", Save: "p"}, send("{p}"),
		Block{Kind: DoWeb, Text: s.URL + "/bad", Post: true, Body: `{"q":"{args}"}`}, send("no"), send("failed")))
	// Paths of a send are one: 3.1 is ignored.
	r.says("rina", `price a&b="c"`)
	r.wait("failed", func() bool { return len(r.f.sent) == 2 })
	r.want("12.5", "failed")
	if asked != "/bad" || body != `{"q":"a&b=\"c\""}` && body != `{"q":"a\u0026b=\"c\""}` {
		t.Errorf("asked %q, body %q", asked, body)
	}
}

func TestFlowCode(t *testing.T) {
	r := startFlow(t, wired("1>2 2>3", Block{Kind: OnMessage, Match: Starts, Lines: []string{"sum"}},
		Block{Kind: DoCode, Text: "ctx.vars.who = ctx.vars.name.toUpperCase(); return ctx.args.map(Number).reduce((a, b) => a + b, 0)", Save: "total"}, send("{who}: {total}")))
	r.says("rina", "sum 2 3")
	r.wait("answer", func() bool { return len(r.f.sent) == 1 })
	r.want("BUDI SANTOSO: 5")
}

// TestFlowBlanks leaves out a value nothing gave on the way taken, and says
// so, but not text that only looks like one.
func TestFlowBlanks(t *testing.T) {
	r := startFlow(t, wired("1>2 2>3 2.1>4 4>3", on("go"), Block{Kind: DoIf, What: "text", Match: Contains, Lines: []string{"go"}},
		send("Hi {First}, {size} {other} \\{size} {button}!"), Block{Kind: DoSet, Save: "size", Text: "L"}))
	r.says("rina", "go")
	r.want("Hi Budi,  {other} {size} !")
	if !slices.ContainsFunc(r.b.Log(r.b.List()[0].ID), func(l Line) bool { return l.Bad && strings.Contains(l.Text, "{size}, {button}") }) {
		t.Errorf("the log has %v", r.b.Log(r.b.List()[0].ID))
	}
}

// TestFlowCodeReturnsNothing says so, and shows nobody the variable's name.
func TestFlowCodeReturnsNothing(t *testing.T) {
	code := func(src string) Block { return Block{Kind: DoCode, Text: src, Save: "result"} }
	r := startFlow(t, wired("1>2 2>3", on("get"), code("const page = 'hello';"), send("Got: {result}")))
	r.says("rina", "get")
	r.wait("answer", func() bool { return len(r.f.sent) == 1 })
	r.want("Got:")
	if !slices.ContainsFunc(r.b.Log(r.b.List()[0].ID), func(l Line) bool { return l.Bad && strings.Contains(l.Text, "{result} is empty") }) {
		t.Errorf("the log has %v", r.b.Log(r.b.List()[0].ID))
	}
	// What it kept by hand stays.
	r = startFlow(t, wired("1>2 2>3", on("get"), code("ctx.vars.result = 'hello';"), send("Got: {result}")))
	r.says("rina", "get")
	r.wait("answer", func() bool { return len(r.f.sent) == 1 })
	r.want("Got: hello")
}

func TestFlowStarts(t *testing.T) {
	r := startFlow(t, wired("1>4 2>5 3>6 6>7 7>8 8>9", Block{Kind: OnJoin, Admin: true}, Block{Kind: OnReact, Text: "❤️"}, Block{Kind: OnLeave},
		send("Welcome {mention} to {chat}"), send("{emoji} on {text}"), Block{Kind: DoGroup, How: GroupKick}, Block{Kind: DoReact, Text: "x"}, Block{Kind: DoWait, Num: 1}, send("bye {name}")))
	r.b.chats["g@g.us"] = &model.Chat{ID: "g@g.us", Name: "Team", IsGroup: true}
	moved := func(id string, left bool) {
		r.f.evs = append(r.f.evs, model.MessageEvent{Msg: &model.Message{ID: id, ChatID: "g@g.us", Kind: model.KindSystem, Time: time.Now(),
			Moved: &model.MembersMoved{Left: left, IDs: []string{"5@lid"}, Names: []string{"Sari"}}}})
		r.settle()
	}
	moved("a", false)
	r.want() // you're no admin there
	r.f.info = &model.ChatInfo{Members: []model.Member{{Me: true, Admin: true}}}
	moved("b", false)
	moved("b", false) // the same again
	r.want("Welcome @5 to Team")
	if !slices.Equal(r.f.sent[0].Mentions, []string{"5@lid"}) {
		t.Errorf("mentions %q", r.f.sent[0].Mentions)
	}
	r.f.evs = append(r.f.evs, model.ReactionNoticeEvent{ChatID: "rina", MsgID: "m", From: "Rina", Emoji: "❤", Msg: &model.Message{ID: "m", ChatID: "rina", Text: "hello"}, Time: time.Now()})
	r.settle()
	r.want("Welcome @5 to Team", "❤ on hello")
	moved("c", true)
	r.wait("bye", func() bool { return len(r.f.sent) == 3 })
	if r.texts()[2] != "bye Sari" || !slices.Contains(r.f.did, "group 5@lid") || slices.Contains(r.f.did, "react x") {
		t.Errorf("sent %q, did %q", r.texts(), r.f.did)
	}
}

func TestFlowClock(t *testing.T) {
	now := time.Date(2026, 12, 21, 8, 59, 0, 0, time.Local)
	f := &fake{prefs: map[string]string{}}
	r := &rig{t: t, f: f}
	clock := func() time.Time { return now }
	r.b = Wrap(auto.Wrap(f, clock), t.TempDir(), clock)
	r.b.SetEnabled(true)
	r.b.Start(func() {})
	t.Cleanup(func() { r.b.Close() })
	flow := wired("1>2 3>4", Block{Kind: OnClock, Clock: "09:00", Every: Daily, Chat: "rina"}, send("daily"), Block{Kind: OnClock, Clock: "09:00", Chat: "rina"}, send("once"))
	if _, err := r.b.Save(Bot{Name: "x", On: true, Flow: flow}); err != nil {
		t.Fatal(err)
	}
	f.evs = append(f.evs, model.ConnEvent{State: model.StateOnline})
	r.settle()
	if at := r.b.Next(); at.Hour() != 9 {
		t.Errorf("next at %v", at)
	}
	r.b.due()
	r.want()
	now = now.Add(2 * time.Minute)
	r.b.due()
	r.want("daily", "once")
	r.b.due()
	now = now.Add(24 * time.Hour)
	r.b.due()
	r.want("daily", "once", "daily")
	// Closed for hours at the time, it lets it pass; for minutes, not.
	now = now.Add(26 * time.Hour)
	r.b.due()
	r.want("daily", "once", "daily")
}

func TestFlowCheck(t *testing.T) {
	for want, f := range map[string]*Flow{
		"Connect a start":   wired("", on("a"), send("b")),
		"write the message": wired("1>2", on("a"), send("")),
		"Line 1":            wired("1>2", on("a"), Block{Kind: DoCode, Text: "let let"}),
		"":                  wired("1>2", on("a"), send("b"), send("")), // nothing leads to the last
	} {
		err := (&Bot{Name: "x", Flow: f}).Check()
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
	if s, err := Take(`{"a":{"b":[1,{"c":true}]}}`, "a.b[1].c"); s != "true" || err != nil {
		t.Errorf("took %q, %v", s, err)
	}
}
