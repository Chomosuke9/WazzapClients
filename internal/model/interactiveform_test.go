package model

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func formDraft() *InteractiveDraft {
	return &InteractiveDraft{Type: IxTypeForm, Body: "How was your order?", Form: IxForm{Button: "Give feedback", Steps: []IxStep{
		{Label: "How do you rate us?", ID: "rating", Options: []IxOption{{Title: "Great"}, {Title: "Not so good"}}},
		{Kind: IxStepPills, Label: "What did you buy?", Options: []IxOption{
			{Title: "Shirt", Follow: []IxStep{{Label: "Which size?", Options: []IxOption{{Title: "S"}, {Title: "M"}}}}},
			{Title: "Mug", Follow: []IxStep{{Options: []IxOption{{Title: "Blue"}}}}},
		}},
		{Kind: IxStepText, Label: "About you", Fields: []IxField{{Label: "Your name", Required: true}, {Label: "Your name"}, {Label: "Kota?", ID: "Rating "}}},
	}}}
}

func TestFormNames(t *testing.T) {
	d := formDraft()
	d.Form.Steps[2].Fields[2].ID = ""
	as := d.Answers()
	if len(as) != 1 || as[0].Label != "Answered" {
		t.Fatalf("answers %+v", as)
	}
	var ids []string
	for _, q := range as[0].Form {
		ids = append(ids, q.ID)
	}
	want := []string{"rating", "what_did_you_buy", "which_size", "mug", "your_name", "your_name_2", "kota"}
	if !slices.Equal(ids, want) {
		t.Errorf("names %q, want %q", ids, want)
	}
	if d.Form.Steps[1].Options[0].Follow[0].ID != "which_size" {
		t.Error("the names aren't in the form too")
	}
	// Named once, a question keeps its name whatever becomes of its words.
	d.Form.Steps[0].Label, d.Form.Steps[2].Fields[0].Label = "Nilai?", "Nama"
	if q := d.Form.Questions(); q[0].ID != "rating" || q[4].ID != "your_name" {
		t.Errorf("renamed: %+v", q)
	}
	for in, want := range map[string]string{"How do you rate us?": "how_do_you_rate_us", "{Rating}": "rating", "Don’t": "dont", "  ": "", "🎉": "",
		"What is the name of the street you live in": "what_is_the_name_of_the", "住所": "住所"} {
		if got := shortName(answerName(in)); got != want {
			t.Errorf("%q is called %q, want %q", in, got, want)
		}
	}
}

func TestFormSays(t *testing.T) {
	s := IxStep{Options: []IxOption{{Title: "Not so good"}, {Title: "🎉"}, {Title: "Not so good!"}}}
	q := IxQuestion{Options: s.Rows()}
	if q.Options[1].ID != "option_2" || q.Options[2].ID != "not_so_good_2" {
		t.Errorf("option IDs %+v", q.Options)
	}
	if got := q.Says([]string{"not_so_good", "something else", " "}); got != "Not so good, something else" {
		t.Errorf("says %q", got)
	}
}

func TestFormProblems(t *testing.T) {
	d := formDraft()
	d.Form.Steps[2].Fields[2].ID = ""
	if ps := d.Problems(); len(ps) > 0 {
		t.Fatalf("a good form has problems: %v", ps)
	}
	for want, spoil := range map[string]func(f *IxForm){
		"Write the text of the button":    func(f *IxForm) { f.Button = " " },
		"Add a question":                  func(f *IxForm) { f.Steps = nil },
		"up to 3 steps":                   func(f *IxForm) { f.Steps = append(f.Steps, f.Steps[0]) },
		"another answer is called rating": func(f *IxForm) { f.Steps[2].Fields[0].ID = "Rating" },
		"another answer is called color": func(f *IxForm) {
			f.Steps[1].Options[0].Follow[0].ID, f.Steps[1].Options[1].Follow[0].ID = "color", "color"
		},
		"can't be called response":      func(f *IxForm) { f.Steps[0].ID = "response" },
		"Step 1: write the question":    func(f *IxForm) { f.Steps[0].Label = "" },
		"Step 3: write its title":       func(f *IxForm) { f.Steps[2].Label = "" },
		"Step 1: add an option":         func(f *IxForm) { f.Steps[0].Options = nil },
		"Step 2: it can have up to 14":  func(f *IxForm) { f.Steps[1].Options = slices.Repeat(f.Steps[1].Options, 8) },
		"up to 100 options":             func(f *IxForm) { f.Steps[0].Options = slices.Repeat(f.Steps[0].Options, 51) },
		"write every option":            func(f *IxForm) { f.Steps[0].Options[1].Title = "" },
		"only one option can be chosen": func(f *IxForm) { f.Steps[0].Options[0].Default, f.Steps[0].Options[1].Default = true, true },
		"“Shirt”: add an option":        func(f *IxForm) { f.Steps[1].Options[0].Follow[0].Options = nil },
		"a pill can ask up to 3":        func(f *IxForm) { f.Steps[1].Options[1].Follow = slices.Repeat(f.Steps[1].Options[1].Follow, 4) },
		"add a field":                   func(f *IxForm) { f.Steps[2].Fields = nil },
		"up to 5 texts":                 func(f *IxForm) { f.Steps[2].Fields = slices.Repeat(f.Steps[2].Fields[:1], 6) },
		"name every field":              func(f *IxForm) { f.Steps[2].Fields[0].Label = "" },
		"a field takes up to 128":       func(f *IxForm) { f.Steps[2].Fields[0].Default = strings.Repeat("x", 129) },
	} {
		d := formDraft()
		d.Form.Steps[2].Fields[2].ID = ""
		spoil(&d.Form)
		if ps := d.Problems(); !slices.ContainsFunc(ps, func(p IxProblem) bool { return p.Blocking && strings.Contains(p.Text, want) }) {
			t.Errorf("no %q: %v", want, ps)
		}
	}
	// Several may be chosen from the start, and pills that take several ask
	// nothing more.
	d.Form.Steps[1].Multiple = true
	d.Form.Steps[1].Options[0].Default, d.Form.Steps[1].Options[1].Default = true, true
	if ps := d.Problems(); len(ps) > 0 || len(d.Form.Questions()) != 5 {
		t.Errorf("several pills: %v, %+v", ps, d.Form.Questions())
	}
}

// A draft of a type that isn't offered any more, from a flow saved before,
// keeps what it said but can't be sent.
func TestRetiredTypes(t *testing.T) {
	for n, label := range map[int]string{4: "Ask location", 5: "Template"} {
		var d InteractiveDraft
		b, _ := json.Marshal(map[string]any{"Type": n, "Body": "Where are you?"})
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		if d.Type.Label() != label || d.Type.Offered() || d.Ready() || len(d.Answers()) > 0 || d.Preview("x", time.Time{}).Text != "Where are you?" {
			t.Errorf("type %d: %q, %v", n, d.Type.Label(), d.Problems())
		}
	}
}

func TestDraftMapsEverything(t *testing.T) {
	d := formDraft()
	d.Payment = IxPayment{Items: []IxItem{{Name: "a"}}, Methods: []IxMethod{{Name: "b"}}}
	c := d.Clone()
	if !reflect.DeepEqual(c, d) {
		t.Fatal("a copy differs")
	}
	c.Form.Steps[1].Options[0].Follow[0].Options[0].Title = "XL"
	c.Form.Steps[2].Fields[0].Label, c.Payment.Items[0].Name, c.Payment.Methods[0].Name = "x", "x", "x"
	if !reflect.DeepEqual(d.Form, formDraft().Form) || d.Payment.Items[0].Name != "a" || d.Payment.Methods[0].Name != "b" {
		t.Error("a copy shares its parts")
	}
	if b, _ := json.Marshal(InteractiveDraft{}); strings.Contains(string(b), "Payment") {
		t.Errorf("a message that asks nothing has a form or a payment: %s", b)
	}
}
