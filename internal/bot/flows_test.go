package bot

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

func (f *fake) SendNewSticker(chat string, webp []byte, _ *model.StickerSound, _ *model.Message) *model.Message {
	return f.Send(chat, model.Draft{Text: "sticker " + string(webp[8:12])})
}
func (f *fake) MediaData(string, string) []byte { return f.photo }

// flowsDir has the flows this project shares as files, to import.
const flowsDir = "../../docs/flows/"

// shared reads one of them.
func shared(t *testing.T, file string) Shared {
	t.Helper()
	d, err := os.ReadFile(flowsDir + file)
	if err != nil {
		t.Fatal(err)
	}
	flows, skipped, err := ReadFlows(d)
	if err != nil || len(flows) != 1 || len(skipped) > 0 {
		t.Fatalf("%s: %d flows, %v, %v", file, len(flows), skipped, err)
	}
	return flows[0]
}

// ready is the flow with a title, from its file, connected and on.
func ready(t *testing.T, title string) *rig {
	t.Helper()
	x := shared(t, FlowFile(title))
	for i := range x.Flow.Blocks {
		if b := &x.Flow.Blocks[i]; b.Kind == DoSend && b.To == ToChosen {
			b.Chat = "board@g.us" // the user's to choose
		}
	}
	r := startFlow(t, x.Flow)
	r.f.info = &model.ChatInfo{IsGroup: true, Members: []model.Member{{ID: "me@lid", Name: "Me Myself", Me: true, Admin: true},
		{ID: "22@lid", Name: "Budi Santoso"}, {ID: "33@lid", Name: "Sari"}}}
	return r
}

// gives writes a text, and waits for the next n messages it sends.
func (r *rig) gives(text string, n int) []string {
	r.t.Helper()
	was := len(r.f.sent)
	r.says("g@g.us", text)
	r.wait("answer to "+text, func() bool { return len(r.f.sent) >= was+n })
	r.settle()
	for _, l := range r.b.Log(r.b.List()[0].ID) {
		if l.Bad {
			r.t.Errorf("%s: %s", text, l.Text)
		}
	}
	return r.texts()[was:]
}

// presses answers the message sent in to, as a button does.
func (r *rig) presses(to int, label, who, name string) string {
	r.t.Helper()
	was := len(r.f.sent)
	r.n++
	r.gets(&model.Message{ID: "press" + strconv.Itoa(r.n), ChatID: "g@g.us", Text: label, Time: time.Now(), Sender: name, SenderID: who,
		Quote: &model.Quote{ID: "sent" + string(rune('a'+to))}})
	r.wait("answer to "+label, func() bool { return len(r.f.sent) > was })
	r.settle()
	return r.texts()[was]
}

func like(t *testing.T, got, want string) {
	t.Helper()
	if !regexp.MustCompile("(?s)" + want).MatchString(got) {
		t.Errorf("it says %q, not like %q", got, want)
	}
}

// TestReadyFlows: each file can run once imported, says nothing it can't fill
// in, and begins with what it says to try. The zip has them all.
func TestReadyFlows(t *testing.T) {
	d, err := os.ReadFile(flowsDir + "all-flows.zip")
	if err != nil {
		t.Fatal(err)
	}
	all, skipped, err := ReadFlows(d)
	files, _ := filepath.Glob(flowsDir + "*" + FlowExt)
	if err != nil || len(skipped) > 0 || len(all) != len(files) || len(all) == 0 {
		t.Fatalf("%d flows in the zip and %d files, %v, %v", len(all), len(files), skipped, err)
	}
	for _, x := range all {
		alone := shared(t, FlowFile(x.Name))
		a, _ := json.Marshal(alone)
		if b, _ := json.Marshal(x); string(a) != string(b) {
			t.Errorf("%s: the zip has another", x.Name)
		}
		if err := x.Flow.check(BlockName); err != nil && !strings.Contains(err.Error(), "choose a chat") {
			t.Errorf("%s: %v", x.Name, err)
		}
		about, try, ok := strings.Cut(x.About, " Try: ")
		if about == "" {
			t.Errorf("%s: says nothing", x.Name)
		}
		var raw struct{ Links []Link }
		file, _ := os.ReadFile(flowsDir + FlowFile(x.Name))
		if json.Unmarshal(file, &raw); len(raw.Links) != len(x.Flow.Links) {
			t.Errorf("%s: a wire goes wrong", x.Name)
		}
		led := map[int]bool{}
		for _, l := range x.Flow.Links {
			led[l.To] = true
		}
		tried, given := !ok, map[string]bool{}
		for i := range x.Flow.Blocks {
			b := &x.Flow.Blocks[i]
			if !b.Starts() && !led[b.ID] {
				t.Errorf("%s: nothing leads to block %d", x.Name, b.ID)
			}
			tried = tried || b.Kind == OnMessage && b.Rule().Matches(try) != nil
			texts := append(slices.Clone(b.Lines), b.Text)
			if b.Message != nil {
				b.Message.Draft.Map(func(s string) string { texts = append(texts, s); return s })
			}
			for _, s := range texts {
				for _, n := range Names(s) {
					if _, ok := given[n]; !ok {
						given[n] = Known(n) || slices.ContainsFunc(x.Flow.Blocks, func(o Block) bool { return o.Saves() == n || o.SetsVar(n) })
					}
					if b.Kind != DoCode && !given[n] {
						t.Errorf("%s: nothing gives {%s}", x.Name, n)
					}
				}
			}
		}
		if !tried {
			t.Errorf("%s: no start takes %q", x.Name, try)
		}
	}
}

func TestReadyGames(t *testing.T) {
	r := ready(t, "Rock paper scissors")
	r.gives(".rps", 1)
	won := 0
	for range 30 {
		s := r.presses(1, "✊ Rock", "22@lid", "Budi")
		if strings.Contains(s, "You win") {
			won++
			like(t, s, `I picked \*Scissors\*.*Your wins: `+strconv.Itoa(won)+"$")
		} else {
			like(t, s, `I picked \*Paper\*\.\nI win|and so did I`)
		}
	}
	// Someone else who presses has wins of their own.
	for range 30 {
		if s := r.presses(1, "✊ Rock", "33@lid", "Sari"); strings.Contains(s, "You win") {
			like(t, s, "Your wins: 1$")
			break
		}
	}
}

func TestReadyGroups(t *testing.T) {
	r := ready(t, "Anti group links")
	for i := range 3 {
		s := r.gives("join https://chat.whatsapp.com/AbC123 now", 1)[0]
		if i < 2 {
			like(t, s, `@22, please don't.*\*`+strconv.Itoa(i+1)+`\* of 3`)
		} else {
			like(t, s, "was removed")
		}
	}
	del := "delete join https://chat.whatsapp.com/AbC123 now"
	if want := []string{del, del, del, "group 22@lid"}; !slices.Equal(r.f.did, want) {
		t.Errorf("did %q", r.f.did)
	}
	r.f.did = nil
	r.f.info.Members[1].Admin = true
	n := len(r.f.sent)
	r.says("g@g.us", "https://chat.whatsapp.com/AbC123")
	time.Sleep(300 * time.Millisecond)
	if r.settle(); len(r.f.sent) != n || len(r.f.did) > 0 {
		t.Errorf("an admin's link: %q, did %q", r.texts()[n:], r.f.did)
	}

	r = ready(t, "Welcome and goodbye")
	r.f.evs = append(r.f.evs, model.MessageEvent{New: true, Msg: &model.Message{ID: "j", ChatID: "g@g.us", Kind: model.KindSystem, Time: time.Now().Add(time.Second),
		Moved: &model.MembersMoved{IDs: []string{"44@lid"}, Names: []string{"Ayu"}}}})
	r.wait("a welcome", func() bool { return len(r.f.sent) == 1 })
	like(t, r.texts()[0], "Welcome to .*, @44!")
}

func TestReadyStickers(t *testing.T) {
	r := ready(t, "Photo to sticker")
	like(t, r.gives(".s", 1)[0], "reply to a photo")
	r.f.photo = onePixel
	r.gets(&model.Message{ID: "photo", ChatID: "rina", Text: ".sticker", Media: model.MediaImage, Time: time.Now(), Sender: "Budi", SenderID: "22@lid"})
	r.wait("a sticker", func() bool { return len(r.f.sent) == 2 })
	like(t, r.texts()[1], "^sticker WEBP$")
}

// onePixel is a GIF.
var onePixel = []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\xff\xff\xff\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")

type pages map[string]string

func (p pages) RoundTrip(q *http.Request) (*http.Response, error) {
	for k, v := range p {
		if strings.Contains(q.URL.String(), k) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(v)), Header: http.Header{}, Request: q}, nil
		}
	}
	return &http.Response{StatusCode: 404, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}, Request: q}, nil
}

func TestReadyWeb(t *testing.T) {
	was := webClient
	t.Cleanup(func() { webClient = was })
	webClient = &http.Client{Transport: pages{
		"wttr.in/London": `{"current_condition":[{"temp_C":"31","FeelsLikeC":"35","humidity":"60","windspeedKmph":"9","weatherDesc":[{"value":"Sunny"}]}]}`,
	}}
	like(t, ready(t, "Weather").gives(".weather London", 1)[0], `Weather in London\*\n\nSunny\n🌡️ 31°C, feels like 35°C.*9 km/h$`)
}

// TestFlowDocs checks docs/flows.md, which people and AIs write flows from:
// each example is read whole and can run, and every kind of block and field
// is there.
func TestFlowDocs(t *testing.T) {
	file, err := os.ReadFile("../../docs/flows.md")
	if err != nil {
		t.Fatal(err)
	}
	d := strings.ReplaceAll(string(file), "\r\n", "\n") // a Windows checkout
	examples := strings.Split(d, "```json\n")[1:]
	if len(examples) < 5 {
		t.Fatal("no examples there")
	}
	for _, x := range examples {
		x, _, _ = strings.Cut(x, "```")
		src := strings.TrimSpace(x)
		switch {
		case strings.Contains(src, `"wazzapFlow"`):
		case strings.Contains(src, `"blocks"`):
			src = `{"wazzapFlow": 1, ` + src[1:]
		default: // a block alone
			src = `{"wazzapFlow": 1, "blocks": [{"id": 1, "kind": "message", "match": "any"}, ` + src + `], "links": [{"from": 1, "to": 2}]}`
		}
		var raw flowFile
		strict := json.NewDecoder(strings.NewReader(src))
		strict.DisallowUnknownFields()
		if err := strict.Decode(&raw); err != nil {
			t.Errorf("%v in\n%s", err, x)
			continue
		}
		flows, _, err := ReadFlows([]byte(src))
		if err != nil {
			t.Errorf("%v in\n%s", err, x)
			continue
		}
		f := flows[0].Flow
		if err := f.check(BlockName); err != nil {
			t.Errorf("%v in\n%s", err, x)
		}
		if len(f.Links) != len(raw.Links) {
			t.Errorf("a wire goes wrong in\n%s", x)
		}
		led := map[int]bool{}
		for _, l := range f.Links {
			led[l.To] = true
		}
		for i := range f.Blocks {
			if b := &f.Blocks[i]; !b.Starts() && !led[b.ID] {
				t.Errorf("nothing leads to block %d in\n%s", b.ID, x)
			}
		}
	}
	for _, k := range blockKinds {
		if !strings.Contains(d, "`"+string(k)+"`") {
			t.Errorf("the block %s isn't in the page", k)
		}
	}
	// chats, chat, path and snippet are left out of files.
	b := reflect.TypeFor[Block]()
	for i := range b.NumField() {
		n, _, _ := strings.Cut(b.Field(i).Tag.Get("json"), ",")
		if !slices.Contains([]string{"chats", "chat", "path", "snippet"}, n) && !strings.Contains(d, "`"+n+"`") && !strings.Contains(d, "`\""+n+"\"") {
			t.Errorf("the field %s isn't in the page", n)
		}
	}
	// A carousel's cards need pictures, which files leave out.
	ix := reflect.TypeFor[model.InteractiveDraft]()
	for i := range ix.NumField() {
		if n := ix.Field(i).Name; n != "Cards" && !strings.Contains(d, "`"+n+"`") && !strings.Contains(d, "`\""+n+"\"") {
			t.Errorf("an interactive message's %s isn't in the page", n)
		}
	}
	for n := range (&Hit{}).Values(Sample{}) {
		if !strings.Contains(d, "`{"+n+"}`") && !strings.HasPrefix(n, "arg") && n != "quote" && n != "sender" { // other names for {text} and {name}
			t.Errorf("the value %s isn't in the page", n)
		}
	}
}

// TestPick picks among a text's lines, and between two numbers.
func TestPick(t *testing.T) {
	got := map[string]bool{}
	for range 200 {
		vars := map[string]string{"x": "a\nb"}
		b := Block{Kind: DoSet, Save: "v", How: SetPick, Text: " {x} \n\n two\\nlines \nc"}
		b.Decide(vars, nil, time.Now())
		got[vars["v"]] = true
		for text, in := range map[string][2]int{"1 to 6": {1, 6}, "6-1": {1, 6}, "3": {1, 3}, "": {1, 1}} {
			if n := between(text); n < in[0] || n > in[1] {
				t.Fatalf("%d of %q", n, text)
			}
		}
	}
	if len(got) != 3 || !got["a\nb"] || !got["two\nlines"] || !got["c"] {
		t.Errorf("%v", got)
	}
}

// TestTake takes parts of a page's answer.
func TestTake(t *testing.T) {
	const page = ` {"a":{"list":[{"n":1.50},"last"]},"none":null} `
	for path, want := range map[string]string{"": strings.TrimSpace(page), "a.list.0.n": "1.50", "a.list[-1]": "last", "none": "", "a.list.0": `{"n":1.50}`} {
		if got, err := Take(page, path); err != nil || got != want {
			t.Errorf("%q gives %q, %v", path, got, err)
		}
	}
	for _, path := range []string{"b", "a.list.2", "a.list.x", "none.x"} {
		if got, err := Take(page, path); err == nil {
			t.Errorf("%q gives %q", path, got)
		}
	}
	if !(&Block{Kind: DoAsk}).Accepts("anything") {
		t.Error("a plain question takes no answer")
	}
	if got := (&Block{Kind: DoSet, How: SetAppend}).value("a", "b"); got != "ab" {
		t.Errorf("adding to a text gives %q", got)
	}
}
