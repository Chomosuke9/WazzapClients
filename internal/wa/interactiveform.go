package wa

import (
	"encoding/json"
	"strings"

	"github.com/polymorfa/hypermeow/proto/waE2E"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A form (model.IxForm) goes as a form_message button whose questions are in
// the message's messageParamsJson, an "a2ui_form" of components, as Baileys
// writes it: https://baileys.wiki/messaging/forms. Its answers come in an
// InteractiveResponseMessage, by the questions' IDs.

const (
	flowForm = "form_message"

	formChoice = "ChoicePicker"
	formPills  = "CompositePillWithChoicePicker"
	formText   = "InputFields"
)

// formPart is a component of a form: the form itself, or a step.
type formPart struct {
	ID        string   `json:"id"`
	Component string   `json:"component"`
	Children  []string `json:"children,omitempty"` // the form's steps
	formAsks
	Fields []formField `json:"fields,omitempty"`
	Button string      `json:"button,omitempty"`
}

// formAsks is what a question with options has, a step's or a pill's.
type formAsks struct {
	Variant string       `json:"variant,omitempty"`
	Label   string       `json:"label,omitempty"`
	Options []formOption `json:"options,omitempty"`
	Custom  *bool        `json:"allow_custom_answer,omitempty"`
	Default any          `json:"default_id,omitempty"` // an ID, or a list of them
}

type formOption struct {
	ID       string       `json:"id"`
	Title    string       `json:"title"`
	Children []formFollow `json:"children,omitempty"`
}

type formFollow struct {
	ID        string `json:"id"`
	Component string `json:"component"`
	formAsks
}

type formField struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Default  string `json:"default,omitempty"`
}

type formParams struct {
	Version string `json:"version"`
	Payload struct {
		Type string `json:"type"`
		Data struct {
			Root       string     `json:"root"`
			Components []formPart `json:"components"`
		} `json:"data"`
	} `json:"payload"`
}

// formJSON is a form's messageParamsJson.
func formJSON(f model.IxForm) string {
	taken := map[string]bool{}
	for _, q := range f.Questions() { // named, as f is from here on
		taken[q.ID] = true
	}
	own := func(id string) string {
		for taken[id] {
			id += "_"
		}
		taken[id] = true
		return id
	}
	asks := func(s *model.IxStep) formAsks {
		a := formAsks{Variant: "mutuallyExclusive", Label: strings.TrimSpace(s.Label), Custom: &s.Custom}
		var chosen []string
		for i, r := range s.Rows() {
			a.Options = append(a.Options, formOption{ID: r.ID, Title: r.Title})
			if s.Options[i].Default {
				chosen = append(chosen, r.ID)
			}
		}
		if s.Multiple {
			a.Variant = "multipleSelection"
		}
		switch {
		case len(chosen) == 0:
		case s.Multiple:
			a.Default = chosen
		default:
			a.Default = chosen[0]
		}
		return a
	}
	root := formPart{ID: own("form"), Component: "form"}
	var steps []formPart
	for i := range f.Steps {
		s := &f.Steps[i]
		p := formPart{ID: s.ID, Component: formChoice, Button: strings.TrimSpace(s.Button)}
		switch s.Kind {
		case model.IxStepText:
			p.ID, p.Component = own("step_"+itoa(i+1)), formText
			p.Label = strings.TrimSpace(s.Label)
			for _, l := range s.Fields {
				p.Fields = append(p.Fields, formField{ID: l.ID, Label: strings.TrimSpace(l.Label), Type: "text",
					Required: l.Required, Default: strings.TrimSpace(l.Default)})
			}
		case model.IxStepPills:
			p.Component, p.formAsks = formPills, asks(s)
			if s.Multiple {
				break // which asks nothing more
			}
			for j := range s.Options {
				for k := range s.Options[j].Follow {
					q := &s.Options[j].Follow[k]
					p.Options[j].Children = append(p.Options[j].Children, formFollow{ID: q.ID, Component: formChoice, formAsks: asks(q)})
				}
			}
		default:
			p.formAsks = asks(s)
		}
		root.Children, steps = append(root.Children, p.ID), append(steps, p)
	}
	var out formParams
	out.Version, out.Payload.Type = "2", "a2ui_form"
	out.Payload.Data.Root, out.Payload.Data.Components = root.ID, append([]formPart{root}, steps...)
	b, _ := json.Marshal(out)
	return string(b)
}

// formQuestions reads what a form asks from its messageParamsJson, nil for
// anything else.
func formQuestions(params string) []model.IxQuestion {
	var p formParams
	if json.Unmarshal([]byte(params), &p) != nil || p.Payload.Type != "a2ui_form" {
		return nil
	}
	var out []model.IxQuestion
	add := func(id string, a formAsks) {
		q := model.IxQuestion{ID: id, Label: a.Label}
		for _, o := range a.Options {
			q.Options = append(q.Options, model.ListRow{ID: o.ID, Title: o.Title})
		}
		out = append(out, q)
	}
	for _, c := range p.Payload.Data.Components {
		for _, l := range c.Fields {
			out = append(out, model.IxQuestion{ID: l.ID, Label: l.Label})
		}
		if c.Component != formChoice && c.Component != formPills {
			continue
		}
		add(c.ID, c.formAsks)
		for _, o := range c.Options {
			for _, q := range o.Children {
				add(q.ID, q.formAsks)
			}
		}
	}
	return out
}

// formReply is a form's answer as text, each question and what was said to it,
// from the form it quotes or else its body. ok is false for the answer to
// something else.
func formReply(e *waE2E.InteractiveResponseMessage) (text string, ok bool) {
	r := e.GetNativeFlowResponseMessage()
	if r.GetName() != flowForm {
		return "", false
	}
	asked := formQuestions(e.GetContextInfo().GetQuotedMessage().GetInteractiveMessage().GetNativeFlowMessage().GetMessageParamsJSON())
	if len(asked) == 0 {
		if text = formBody(e.GetBody().GetText()); text != "" {
			return text, true
		}
	}
	text = model.FormText(asked, model.FormAnswers(r.GetParamsJSON()))
	return text, text != ""
}

// formBody is the body of a form's answer with its questions in bold, as
// FormText has them, "" when it isn't one: each question, then its answer in
// bold. WhatsApp Web's answers have the questions nowhere else.
func formBody(s string) string {
	var out []string
	for q := range strings.SplitSeq(strings.TrimSpace(s), "\n\n") {
		label, answer, ok := strings.Cut(q, "\n*")
		if answer, ok = strings.CutSuffix(answer, "*"); !ok || label == "" {
			return ""
		}
		out = append(out, "*"+label+"*\n"+answer)
	}
	return strings.Join(out, "\n")
}
