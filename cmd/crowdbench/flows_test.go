package main

import (
	"testing"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestFlows(t *testing.T) {
	made, err := flows()
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 4 {
		t.Fatalf("%d flows, not 4", len(made))
	}
}

func TestIsPrice(t *testing.T) {
	for _, x := range []struct {
		said string
		n    int
		want bool
	}{
		{"1 for Rp 15.000.", 1, true},
		{"4 for Rp 60.000, and thank you for order number 4! 🎉", 4, true},
		{"11 for Rp 148.500.", 11, true}, // 10% off from ten on
		{"11 for Rp 165.000.", 11, false},
		{"11 for Rp 148.500.", 1, false},
		{"1 for Rp 0.", 1, false},
		{"1 for Rp 15.000", 1, false},
		{"1 for Rp 15.000, and thank you for order number {orders}! 🎉", 1, false},
		{"", 1, false},
	} {
		if got := isPrice(x.said, x.n); got != x.want {
			t.Errorf("%q to %d: %v", x.said, x.n, got)
		}
	}
}

func TestIsMenu(t *testing.T) {
	list := func(body string, rows ...string) *waE2E.Message {
		s := &waE2E.ListMessage_Section{}
		for _, r := range rows {
			s.Rows = append(s.Rows, &waE2E.ListMessage_Row{Title: proto.String(r)})
		}
		return &waE2E.Message{ListMessage: &waE2E.ListMessage{Description: proto.String(body), Sections: []*waE2E.ListMessage_Section{s}}}
	}
	native := func(body, params string) *waE2E.Message {
		return &waE2E.Message{InteractiveMessage: &waE2E.InteractiveMessage{
			Body: &waE2E.InteractiveMessage_Body{Text: proto.String(body)},
			InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{
				Buttons: []*button{{Name: proto.String("single_select"), ButtonParamsJSON: proto.String(params)}}}},
		}}
	}
	body := "Hi Sari! What would you like today?"
	if !isMenu(list(body, "Nasi goreng", "Mie ayam", "Sate ayam", "Es teh", "Kopi susu")) {
		t.Error("the menu isn't taken for one")
	}
	if !isMenu(native(body, `{"sections":[{"rows":[{"title":"Nasi goreng"},{"title":"Mie ayam"},{"title":"Sate ayam"}]},{"rows":[{"title":"Es teh"},{"title":"Kopi susu"}]}]}`)) {
		t.Error("the menu on a button isn't taken for one")
	}
	named := "Nasi goreng Mie ayam Sate ayam Es teh Kopi susu " + body
	for name, m := range map[string]*waE2E.Message{
		"an empty list":        {ListMessage: &waE2E.ListMessage{}},
		"an empty interactive": {InteractiveMessage: &waE2E.InteractiveMessage{}},
		"a list without rows":  list(body),
		"rows in its words":    list(named),
		"a button's too":       native(named, `{"title":"Nasi goreng, Mie ayam, Sate ayam, Es teh, Kopi susu"}`),
		"a row missing":        list(body, "Nasi goreng", "Mie ayam", "Sate ayam", "Es teh"),
		"no body":              list("", "Nasi goreng", "Mie ayam", "Sate ayam", "Es teh", "Kopi susu"),
		"words":                {Conversation: proto.String(body)},
	} {
		if isMenu(m) {
			t.Errorf("%s is taken for the menu", name)
		}
	}
}
