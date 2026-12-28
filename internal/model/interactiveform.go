package model

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
)

// A form is a message with a button that opens up to three steps of
// questions, answered in the chat and sent back as one message
// (https://baileys.wiki/messaging/forms). The whole of it is in the
// message, unlike a WhatsApp Flow, which Meta keeps.

// IxStepKind is how a form's step asks.
type IxStepKind int

const (
	IxStepChoice IxStepKind = iota // options under each other
	IxStepPills                    // options in a row, which may ask more
	IxStepText                     // text to write
)

// IxStepKinds are the kinds in the order the builder offers them.
var IxStepKinds = []IxStepKind{IxStepChoice, IxStepPills, IxStepText}

// Label is the kind's name in the builder.
func (k IxStepKind) Label() string {
	switch k {
	case IxStepPills:
		return "Pills"
	case IxStepText:
		return "Text"
	}
	return "Choice"
}

// IxForm is a form: the button that opens it, and its steps.
type IxForm struct {
	Button string
	Steps  []IxStep
}

// IxStep is one of a form's steps, or a question a pill asks (an
// IxStepChoice without a button or a follow-up of its own).
type IxStep struct {
	Kind  IxStepKind
	ID    string // its answer's name; made from Label when empty (Name)
	Label string // the question
	// Options are what there is to choose from. With Multiple several may
	// be, and with Custom people may write an answer of their own.
	Options          []IxOption
	Multiple, Custom bool
	Fields           []IxField // an IxStepText's
	Button           string    // what leaves the step, "" for WhatsApp's own word
}

// IxOption is one of a question's options.
type IxOption struct {
	Title   string
	Default bool     // chosen from the start
	Follow  []IxStep // IxStepPills: what it asks once it's chosen
}

// IxField is a line of text a form asks for.
type IxField struct {
	ID       string // its answer's name; made from Label when empty (Name)
	Label    string
	Required bool
	Default  string
}

// A form's limits. WhatsApp shows nothing of one past them.
const (
	IxMaxSteps     = 3
	IxMaxOptions   = 100
	IxMaxPills     = 14
	IxMaxFollow    = 3
	IxMaxFields    = 5
	IxMaxFieldText = 128
)

// IxQuestion is something a form asks, and what its answer is called.
type IxQuestion struct {
	ID, Label string
	// Options are what there was to choose from, by the ID an answer has.
	Options []ListRow `json:",omitempty"`
}

// each does f with every step and follow-up question of a form, in order.
func (f *IxForm) each(do func(s *IxStep)) {
	for i := range f.Steps {
		s := &f.Steps[i]
		do(s)
		if s.Kind != IxStepPills || s.Multiple {
			continue
		}
		for j := range s.Options {
			for k := range s.Options[j].Follow {
				do(&s.Options[j].Follow[k])
			}
		}
	}
}

// flowNames are the values a flow has of its own (bot.Known). An answer
// that took one's name would be lost with the next message.
var flowNames = map[string]bool{}

func init() {
	for _, n := range strings.Fields("name first text args match sender mention chat me quote time date day greeting button button_id emoji turn lat lng place map") {
		flowNames[n] = true
	}
	for i := range 9 {
		flowNames["arg"+itoaModel(i+1)] = true
	}
}

// Name gives every answer without a name one made from its question, no two
// the same, and brings those that have one to the letters a {value} takes.
func (f *IxForm) Name() {
	used := map[string]bool{"response": true, "__proto__": true} // WhatsApp's own
	var unnamed []func()
	name := func(id *string, label ...string) {
		if *id = answerName(*id); *id != "" {
			used[*id] = true
			return
		}
		unnamed = append(unnamed, func() {
			base := "answer"
			for _, l := range label {
				if s := answerName(l); s != "" {
					base = shortName(s)
					break
				}
			}
			if flowNames[base] {
				base = "form_" + base
			}
			*id = unused(used, base)
		})
	}
	for i := range f.Steps {
		s := &f.Steps[i]
		if s.Kind == IxStepText {
			for j := range s.Fields {
				name(&s.Fields[j].ID, s.Fields[j].Label)
			}
			continue
		}
		name(&s.ID, s.Label)
		if s.Kind != IxStepPills || s.Multiple {
			continue
		}
		for j := range s.Options {
			o := &s.Options[j]
			for k := range o.Follow {
				name(&o.Follow[k].ID, o.Follow[k].Label, o.Title)
			}
		}
	}
	for _, n := range unnamed {
		n()
	}
}

// unused is base, or base_2, base_3... when it's taken, and takes it.
func unused(used map[string]bool, base string) string {
	id := base
	for n := 2; used[id]; n++ {
		id = base + "_" + itoaModel(n)
	}
	used[id] = true
	return id
}

// answerName is s in the letters of a {value}: "Your name?" is your_name.
func answerName(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r):
			sb.WriteRune(r)
		case r == '\'' || r == '’': // don't, not don_t
		case sb.Len() > 0 && !strings.HasSuffix(sb.String(), "_"):
			sb.WriteByte('_')
		}
	}
	return strings.TrimRight(sb.String(), "_")
}

// shortName cuts a long name after a whole word.
func shortName(s string) string {
	const most = 28
	rs := []rune(s)
	if len(rs) <= most {
		return s
	}
	s = string(rs[:most])
	if i := strings.LastIndexByte(s, '_'); i > 0 && rs[most] != '_' {
		s = s[:i]
	}
	return strings.TrimRight(s, "_")
}

// Rows are a question's options with the IDs its answers have: their
// titles', no two the same.
func (s *IxStep) Rows() []ListRow {
	used := map[string]bool{"__proto__": true}
	out := make([]ListRow, len(s.Options))
	for i, o := range s.Options {
		id := answerName(o.Title)
		if id == "" { // an emoji, perhaps
			id = "option_" + itoaModel(i+1)
		}
		out[i] = ListRow{ID: unused(used, id), Title: trimmed(o.Title)}
	}
	return out
}

// Questions are all a form asks, in order, a pill's after the pills it's
// one of. They're named first (Name).
func (f *IxForm) Questions() []IxQuestion {
	f.Name()
	var out []IxQuestion
	f.each(func(s *IxStep) {
		if s.Kind == IxStepText {
			for _, l := range s.Fields {
				out = append(out, IxQuestion{ID: l.ID, Label: trimmed(l.Label)})
			}
			return
		}
		out = append(out, IxQuestion{ID: s.ID, Label: trimmed(s.Label), Options: s.Rows()})
	})
	return out
}

// Says is an answer in the question's words: the titles of the options it
// names, and what was written as it is.
func (q *IxQuestion) Says(answer []string) string {
	var out []string
	for _, a := range answer {
		if i := slices.IndexFunc(q.Options, func(r ListRow) bool { return r.ID == a }); i >= 0 {
			a = q.Options[i].Title
		}
		if a = trimmed(a); a != "" {
			out = append(out, a)
		}
	}
	return strings.Join(out, ", ")
}

// FormText is what was answered in words, a line for each question: those
// of asked first, then any others under their names.
func FormText(asked []IxQuestion, answers map[string][]string) string {
	var known, lines, rest []string
	say := func(q *IxQuestion) {
		known = append(known, q.ID)
		if s := q.Says(answers[q.ID]); s != "" {
			lines = append(lines, "*"+first(q.Label, IxLabel(nil, q.ID))+"*\n"+s)
		}
	}
	for i := range asked {
		say(&asked[i])
	}
	for id := range answers {
		if !slices.Contains(known, id) {
			rest = append(rest, id)
		}
	}
	slices.Sort(rest)
	for _, id := range rest {
		say(&IxQuestion{ID: id})
	}
	return strings.Join(lines, "\n")
}

// problems checks a form. Everything WhatsApp would show no form for is
// blocking.
func (f *IxForm) problems(pl *problemList) {
	if trimmed(f.Button) == "" {
		pl.add("form", "Write the text of the button that opens the form.", true)
	} else if tooLong(f.Button, IxMaxLabel) {
		pl.add("form", "The button's text is long; WhatsApp may cut it.", false)
	}
	switch {
	case len(f.Steps) == 0:
		pl.add("form", "Add a question.", true)
	case len(f.Steps) > IxMaxSteps:
		pl.add("form", "A form can have up to 3 steps.", true)
	}
	ids := map[string]bool{}
	name := func(field, n, id string) {
		if id = answerName(id); id == "" {
			return
		}
		switch {
		case id == "response":
			pl.add(field, n+"the answer can't be called response: phones use that name themselves.", true)
		case pl.vars && flowNames[id]:
			pl.add(field, n+"the answer can't be called "+id+": the flow has a {"+id+"} already.", true)
		case ids[id]:
			pl.add(field, n+"another answer is called "+id+" too.", true)
		}
		ids[id] = true
	}
	for i := range f.Steps {
		s := &f.Steps[i]
		at, n := "step:"+itoaModel(i), "Step "+itoaModel(i+1)+": "
		if tooLong(s.Button, IxMaxLabel) {
			pl.add(at, n+"its button's text is long; WhatsApp may cut it.", false)
		}
		if trimmed(s.Label) == "" {
			if s.Kind == IxStepText {
				pl.add(at, n+"write its title.", true)
			} else {
				pl.add(at, n+"write the question.", true)
			}
		}
		if s.Kind == IxStepText {
			switch {
			case len(s.Fields) == 0:
				pl.add(at, n+"add a field.", true)
			case len(s.Fields) > IxMaxFields:
				pl.add(at, n+"a step can ask for up to 5 texts.", true)
			}
			for _, l := range s.Fields {
				if trimmed(l.Label) == "" {
					pl.add(at, n+"name every field.", true)
				}
				if tooLong(trimmed(l.Default), IxMaxFieldText) {
					pl.add(at, n+"a field takes up to 128 characters.", true)
				}
				name(at, n, l.ID)
			}
			continue
		}
		name(at, n, s.ID)
		most := IxMaxOptions
		if s.Kind == IxStepPills {
			most = IxMaxPills
		}
		s.optionProblems(pl, at, n, most)
		if s.Kind != IxStepPills || s.Multiple {
			continue
		}
		for _, o := range s.Options {
			if len(o.Follow) > IxMaxFollow {
				pl.add(at, n+"a pill can ask up to 3 more questions.", true)
			}
			for k := range o.Follow {
				q := &o.Follow[k]
				qn := n + "“" + first(trimmed(o.Title), "A pill") + "”: "
				name(at, qn, q.ID)
				q.optionProblems(pl, at, qn, IxMaxOptions)
			}
		}
	}
}

// optionProblems checks a question's options, at most so many.
func (s *IxStep) optionProblems(pl *problemList, at, n string, most int) {
	if len(s.Options) == 0 {
		pl.add(at, n+"add an option.", true)
	} else if len(s.Options) > most {
		pl.add(at, n+"it can have up to "+itoaModel(most)+" options.", true)
	}
	chosen := 0
	for _, o := range s.Options {
		if trimmed(o.Title) == "" {
			pl.add(at, n+"write every option.", true)
		}
		if o.Default {
			chosen++
		}
	}
	if chosen > 1 && !s.Multiple {
		pl.add(at, n+"only one option can be chosen from the start, unless several answers may be.", true)
	}
}

// mapText is the form with f done to each text it shows or sends.
func (f IxForm) mapText(do func(string) string) IxForm {
	var steps func(ss []IxStep) []IxStep
	steps = func(ss []IxStep) []IxStep {
		ss = slices.Clone(ss)
		for i := range ss {
			s := &ss[i]
			s.ID, s.Label, s.Button = do(s.ID), do(s.Label), do(s.Button)
			s.Options, s.Fields = slices.Clone(s.Options), slices.Clone(s.Fields)
			for j := range s.Options {
				o := &s.Options[j]
				o.Title, o.Follow = do(o.Title), steps(o.Follow)
			}
			for j := range s.Fields {
				l := &s.Fields[j]
				l.ID, l.Label, l.Default = do(l.ID), do(l.Label), do(l.Default)
			}
		}
		return ss
	}
	return IxForm{Button: do(f.Button), Steps: steps(f.Steps)}
}

// FormAnswers reads the answers to a form by their questions' names, from
// the paramsJson they come in. Phones wrap them in a "response".
func FormAnswers(params string) map[string][]string {
	var all map[string]json.RawMessage
	if json.Unmarshal([]byte(params), &all) != nil {
		return nil
	}
	var inside string
	if raw, ok := all["response"]; ok && len(all) == 1 && json.Unmarshal(raw, &inside) == nil {
		var in map[string]json.RawMessage
		if json.Unmarshal([]byte(inside), &in) == nil && in != nil {
			all = in
		}
	}
	out := map[string][]string{}
	for id, raw := range all {
		var one string
		var several []string
		if json.Unmarshal(raw, &one) == nil {
			several = []string{one}
		} else if json.Unmarshal(raw, &several) != nil {
			continue
		}
		out[id] = several
	}
	return out
}
