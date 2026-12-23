package bot

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

func zipOf(t *testing.T, files ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for i := 0; i < len(files); i += 2 {
		w, err := z.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(files[i+1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// TestFlowFile: a flow comes back from its file as it was, but for what's
// this account's and computer's, which neither writing nor reading lets by.
func TestFlowFile(t *testing.T) {
	d := model.InteractiveDraft{Type: model.IxTypeCarousel, Body: "a <b> & c", Header: model.IxHeader{Kind: model.IxHeaderImage, File: "/home/me/secret.jpg", Thumb: []byte("secret")},
		Cards: []model.IxCard{{Body: "card", Header: model.IxHeader{File: "/home/me/secret2.jpg"}}}}
	f := &Flow{Blocks: []Block{
		{ID: 1, Kind: OnMessage, Match: Command, Lines: []string{".x"}, Where: Chosen, Chats: []string{"secret@g.us"}, X: 40, Y: -20},
		{ID: 2, Kind: DoSend, Text: "Halo {name} 👋\nbaris <dua>", To: ToChosen, Chat: "secret@g.us"},
		{ID: 3, Kind: DoFile, Path: "/home/me/secret.pdf"},
		{ID: 4, Kind: DoSnippet, Snippet: 77},
		{ID: 5, Kind: DoInteractive, Message: NewInteractive(&d)}},
		Links: []Link{{From: 1, To: 2}, {From: 2, To: 3}, {From: 3, To: 4}, {From: 4, To: 5}}}
	out, err := WriteFlow("Halo", "Says hello", f)
	if err != nil || strings.Contains(string(out), "secret") || strings.Contains(string(out), "77") {
		t.Fatalf("%v\n%s", err, out)
	}
	if f.Blocks[1].Chat == "" || f.Blocks[4].Message.Draft.Cards[0].Header.File == "" || !f.Strays() {
		t.Fatal("exporting changed the flow")
	}
	flows, _, err := ReadFlows(out)
	if err != nil {
		t.Fatal(err)
	}
	x := flows[0]
	a, _ := json.Marshal(x.Flow)
	b, _ := json.Marshal(f.apart())
	if x.Name != "Halo" || x.About != "Says hello" || string(a) != string(b) || x.Flow.Strays() {
		t.Fatalf("%+v\n%s\n%s", x, a, b)
	}
	// A file made by hand can't name a file of this computer either.
	whole, _ := json.Marshal(f)
	flows, _, err = ReadFlows([]byte(`{"wazzapFlow":1,` + string(whole[1:])))
	if err != nil || flows[0].Flow.Strays() || flows[0].Name != "Flow" {
		t.Fatalf("%v %+v", err, flows)
	}
}

func TestReadFlowsBad(t *testing.T) {
	const ok = `{"wazzapFlow":1,"name":"Ok","blocks":[{"id":1,"kind":"message"},{"id":2,"kind":"send","text":"a"}],"links":[%s]}`
	good := fmt.Sprintf(ok, `{"from":1,"to":2}`)
	for in, want := range map[string]string{
		"":                              "isn't a flow",
		`{"name":"pkg"}`:                "isn't a flow",
		`[1]`:                           "isn't a flow",
		`{"wazzapFlow":2}`:              "newer version",
		`{"wazzapFlow":1}`:              "no blocks",
		`{"wazzapFlow":1,"blocks":"x"}`: "damaged",
		`{"wazzapFlow":1,"blocks":[{"id":1,"kind":"message"},{"id":1,"kind":"send"}]}`: "same number",
		`{"wazzapFlow":1,"blocks":[{"id":1,"kind":"teleport"}]}`:                       "teleport",
		"PK\x03\x04 broken": "damaged",
	} {
		if _, _, err := ReadFlows([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, not %q", in, err, want)
		}
	}
	// Wires that go nowhere, into a start or twice from one place are left out.
	x, _, err := ReadFlows([]byte("\ufeff" + fmt.Sprintf(ok, `{"from":1,"to":2},{"from":1,"to":2},{"from":1,"port":9,"to":2},{"from":2,"port":-1,"to":2},{"from":2,"to":1},{"from":7,"to":2},{"from":2,"to":7}`)))
	if err != nil || !slices.Equal(x[0].Flow.Links, []Link{{From: 1, To: 2}}) {
		t.Fatalf("%v %+v", err, x)
	}

	flows, skipped, err := ReadFlows(zipOf(t, "a/../../../etc/one.flow.json", good, `b\two.JSON`, good, "readme.txt", "hi", "package.json", "{}",
		"__MACOSX/a/._one.flow.json", "junk", "a/.hidden.json", "junk", "huge.json", strings.Repeat(" ", MaxFlowFile+1)))
	if err != nil || len(flows) != 2 || len(skipped) != 2 || !strings.HasPrefix(skipped[0], "package.json: ") || !strings.Contains(skipped[1], "too big") {
		t.Fatalf("%d %v %v", len(flows), skipped, err)
	}
	// A small zip that unpacks to a lot stops at the limit.
	var bomb []string
	for i := range 40 {
		bomb = append(bomb, fmt.Sprintf("%d.json", i), strings.Repeat(" ", MaxFlowFile))
	}
	if _, _, err := ReadFlows(zipOf(t, bomb...)); err == nil {
		t.Fatal("a zip of nothing was read")
	}
	if _, _, err := ReadFlows(zipOf(t, "a.txt", "")); err == nil || !strings.Contains(err.Error(), "no flows") {
		t.Fatal(err)
	}
	var many []string
	for i := range maxFlows + 1 {
		many = append(many, fmt.Sprintf("%d.json", i), good)
	}
	if _, _, err := ReadFlows(zipOf(t, many...)); err == nil {
		t.Fatal("too many flows were read")
	}
}

func TestZipNames(t *testing.T) {
	f := &Flow{Blocks: []Block{{ID: 1, Kind: OnMessage}}}
	d, err := ZipFlows([]Shared{{Name: "Suit!", Flow: f}, {Name: "suit", Flow: f}, {Name: "../✊", Flow: f}, {Name: "", Flow: f}})
	if err != nil {
		t.Fatal(err)
	}
	z, _ := zip.NewReader(bytes.NewReader(d), int64(len(d)))
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if want := []string{"suit.flow.json", "suit-2.flow.json", "flow.flow.json", "flow-2.flow.json"}; !slices.Equal(names, want) {
		t.Fatal(names)
	}
}

func TestPowers(t *testing.T) {
	f := &Flow{Blocks: []Block{{Kind: DoWeb, Text: "https://a.example/{x}"}, {Kind: DoWeb, Text: "https://{x}.example/"}, {Kind: DoCode},
		{Kind: DoWeb, Text: "{url}"}, {Kind: DoGroup, How: GroupKick}, {Kind: DoGroup, How: GroupClose}, {Kind: DoDelete}}}
	want := []string{"run JavaScript", "open a.example", "open a site that depends on what's written", "remove people from groups", "change groups and their admins", "delete messages"}
	if got := f.Powers(); !slices.Equal(got, want) || !f.RunsCode() {
		t.Fatalf("%q", got)
	}
}

// TestImport: flows arrive off, once each.
func TestImport(t *testing.T) {
	r := startFlow(t, &Flow{Blocks: []Block{{ID: 1, Kind: OnMessage, Match: Command, Lines: []string{".x"}}, {ID: 2, Kind: DoSend, Text: "x"}}, Links: []Link{{From: 1, To: 2}}})
	had := len(r.b.List())
	a := Shared{Name: "Suit", Flow: &Flow{Blocks: []Block{{ID: 1, Kind: OnMessage, Match: Command, Lines: []string{".a"}}}}}
	b := Shared{Name: "Suit", Flow: &Flow{Blocks: []Block{{ID: 1, Kind: OnMessage, Match: Command, Lines: []string{".b"}}}}}
	ids, err := r.b.Import([]Shared{a, b, a})
	if err != nil || len(ids) != 2 || len(r.b.List()) != had+2 {
		t.Fatalf("%v %v", ids, err)
	}
	if x, y := r.b.Find(ids[0]), r.b.Find(ids[1]); x.Name != "Suit" || y.Name != "Suit (2)" || x.On || y.On {
		t.Fatalf("%+v %+v", x, y)
	}
	if ids, err := r.b.Import([]Shared{b, a}); err != nil || len(ids) != 0 {
		t.Fatalf("again: %v %v", ids, err)
	}
}
