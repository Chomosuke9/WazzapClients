package ui

import (
	"image"
	"math"
	"slices"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The Interactive message builder's Form type: its steps, each a question
// with options (which a pill can follow with more) or lines of text to
// fill in, and the form as it opens, which can be filled in: beside the
// builder, and in the flow editor's chat (formFill).

// ixAskState is a form being made.
type ixAskState struct {
	button widget.Editor
	steps  []*ixStepState
	fill   formFill // the preview's
}

// ixStepState is one of its steps, or a question a pill asks.
type ixStepState struct {
	kind              model.IxStepKind
	id, label, button widget.Editor
	multiple, custom  bool
	options           []*ixOptionState
	fields            []*ixFieldState
}

type ixOptionState struct {
	title  widget.Editor
	on     bool // chosen from the start
	follow []*ixStepState
}

type ixFieldState struct {
	id, label, def widget.Editor
	required       bool
}

func newIxStep(k model.IxStepKind) *ixStepState {
	s := &ixStepState{kind: k, options: []*ixOptionState{newIxOption(""), newIxOption("")}, fields: []*ixFieldState{newIxField()}}
	oneLine(&s.id, &s.label, &s.button)
	return s
}

func newIxOption(title string) *ixOptionState {
	o := &ixOptionState{}
	oneLine(&o.title)
	o.title.SetText(title)
	return o
}

func newIxField() *ixFieldState {
	f := &ixFieldState{}
	oneLine(&f.id, &f.label, &f.def)
	return f
}

// load fills the form's part of the builder.
func (a *ixAskState) load(f *model.IxForm) {
	var steps func(ss []model.IxStep) []*ixStepState
	steps = func(ss []model.IxStep) []*ixStepState {
		var out []*ixStepState
		for _, s := range ss {
			n := newIxStep(s.Kind)
			n.id.SetText(s.ID)
			n.label.SetText(s.Label)
			n.button.SetText(s.Button)
			n.multiple, n.custom = s.Multiple, s.Custom
			if s.Kind == model.IxStepText {
				n.fields = nil
			} else {
				n.options = nil
			}
			for _, o := range s.Options {
				no := newIxOption(o.Title)
				no.on, no.follow = o.Default, steps(o.Follow)
				n.options = append(n.options, no)
			}
			for _, l := range s.Fields {
				nf := newIxField()
				nf.id.SetText(l.ID)
				nf.label.SetText(l.Label)
				nf.def.SetText(l.Default)
				nf.required = l.Required
				n.fields = append(n.fields, nf)
			}
			out = append(out, n)
		}
		return out
	}
	a.button.SetText(f.Button)
	if len(f.Steps) > 0 {
		a.steps = steps(f.Steps)
	}
}

// draft is the form the builder holds: of each step what its kind has.
func (a *ixAskState) draft() model.IxForm {
	var steps func(ss []*ixStepState) []model.IxStep
	steps = func(ss []*ixStepState) []model.IxStep {
		var out []model.IxStep
		for _, s := range ss {
			n := model.IxStep{Kind: s.kind, Label: s.label.Text(), Button: s.button.Text()}
			if s.kind == model.IxStepText {
				for _, l := range s.fields {
					n.Fields = append(n.Fields, model.IxField{ID: l.id.Text(), Label: l.label.Text(), Required: l.required, Default: l.def.Text()})
				}
				out = append(out, n)
				continue
			}
			n.ID, n.Multiple, n.Custom = s.id.Text(), s.multiple, s.custom
			for _, o := range s.options {
				no := model.IxOption{Title: o.title.Text(), Default: o.on}
				if s.kind == model.IxStepPills && !s.multiple {
					no.Follow = steps(o.follow)
				}
				n.Options = append(n.Options, no)
			}
			out = append(out, n)
		}
		return out
	}
	return model.IxForm{Button: a.button.Text(), Steps: steps(a.steps)}
}

// ixAskClicks handles the form's own controls.
func (u *UI) ixAskClicks(gtx C, ix *ixState) {
	if ix.typ != model.IxTypeForm {
		return
	}
	a := &ix.ask
	if u.btn("ix:addstep").Clicked(gtx) && len(a.steps) < model.IxMaxSteps {
		s := newIxStep(model.IxStepChoice)
		a.steps = append(a.steps, s)
		a.fill.step = len(a.steps) - 1
		u.requestFocus(&s.label)
	}
	for i := 0; i < len(a.steps); i++ {
		s := a.steps[i]
		key := "ix:f:" + itoa(i) + ":"
		for j, k := range model.IxStepKinds {
			if u.btn(key + "k:" + itoa(j)).Clicked(gtx) {
				s.kind = k
				a.fill.step = i
			}
		}
		if u.btn(key+"up").Clicked(gtx) && i > 0 {
			a.steps[i-1], a.steps[i] = a.steps[i], a.steps[i-1]
		}
		if u.btn(key+"down").Clicked(gtx) && i+1 < len(a.steps) {
			a.steps[i+1], a.steps[i] = a.steps[i], a.steps[i+1]
		}
		if u.btn(key+"del").Clicked(gtx) && len(a.steps) > 1 {
			a.steps = slices.Delete(a.steps, i, i+1)
			i--
			continue
		}
		u.ixOptionClicks(gtx, key, s, true)
		if u.btn(key+"addfield").Clicked(gtx) && len(s.fields) < model.IxMaxFields {
			s.fields = append(s.fields, newIxField())
			u.requestFocus(&s.fields[len(s.fields)-1].label)
		}
		for j := 0; j < len(s.fields); j++ {
			fk := key + "l:" + itoa(j) + ":"
			if u.btn(fk + "need").Clicked(gtx) {
				s.fields[j].required = !s.fields[j].required
			}
			if u.btn(fk+"del").Clicked(gtx) && len(s.fields) > 1 {
				s.fields = slices.Delete(s.fields, j, j+1)
				j--
			}
		}
	}
}

// ixOptionClicks handles the controls of a question's options, and of the
// questions they ask when it's a step.
func (u *UI) ixOptionClicks(gtx C, key string, s *ixStepState, step bool) {
	add := func(at int) {
		o := newIxOption("")
		s.options = slices.Insert(s.options, at, o)
		u.requestFocus(&o.title)
	}
	if u.btn(key + "several").Clicked(gtx) {
		s.multiple = !s.multiple
		if n := slices.IndexFunc(s.options, func(o *ixOptionState) bool { return o.on }); !s.multiple && n >= 0 {
			for _, o := range s.options[n+1:] {
				o.on = false
			}
		}
	}
	if u.btn(key + "own").Clicked(gtx) {
		s.custom = !s.custom
	}
	if u.btn(key + "addopt").Clicked(gtx) {
		add(len(s.options))
	}
	for j := 0; j < len(s.options); j++ {
		o := s.options[j]
		ok := key + "o:" + itoa(j) + ":"
		for { // Enter goes on to the next option
			ev, more := o.title.Update(gtx)
			if !more {
				break
			}
			if _, enter := ev.(widget.SubmitEvent); !enter {
				continue
			}
			if j+1 < len(s.options) {
				u.requestFocus(&s.options[j+1].title)
			} else if trimSpace(o.title.Text()) != "" {
				add(j + 1)
			}
		}
		if u.btn(ok + "on").Clicked(gtx) {
			on := !o.on
			for _, x := range s.options {
				x.on = x.on && s.multiple
			}
			o.on = on
		}
		if u.btn(ok+"del").Clicked(gtx) && len(s.options) > 1 {
			s.options = slices.Delete(s.options, j, j+1)
			j--
			continue
		}
		if !step {
			continue
		}
		if u.btn(ok+"more").Clicked(gtx) && len(o.follow) < model.IxMaxFollow {
			q := newIxStep(model.IxStepChoice)
			o.follow = append(o.follow, q)
			u.requestFocus(&q.label)
		}
		for k := 0; k < len(o.follow); k++ {
			qk := ok + "q:" + itoa(k) + ":"
			if u.btn(qk + "del").Clicked(gtx) {
				o.follow = slices.Delete(o.follow, k, k+1)
				k--
				continue
			}
			u.ixOptionClicks(gtx, qk, o.follow[k], false)
		}
	}
}

// ixAskRows are the form's rows for a form: its button, then a block for
// each step. d is the draft, whose answers go by the names they're given.
func (u *UI) ixAskRows(ix *ixState, d *model.InteractiveDraft, problems []model.IxProblem, heading func(s, aside string) layout.Widget) []layout.Widget {
	p, a := u.pal, &ix.ask
	named := d.Clone().Form
	named.Name()
	rows := []layout.Widget{
		heading("Form", itoa(len(a.steps))+" / "+itoa(model.IxMaxSteps)+" steps"),
		func(gtx C) D { return u.pollField(gtx, &a.button, "Text of the button that opens it, like Order now") },
		layout.Spacer{Height: 8}.Layout,
	}
	for i := range a.steps {
		rows = append(rows, func(gtx C) D { return u.ixStepCard(gtx, a, i, &named.Steps[i], problems) })
	}
	if len(a.steps) < model.IxMaxSteps {
		rows = append(rows, func(gtx C) D { return u.formRow(gtx, "ix:addstep", "Add step", iconW(icAdd, 24, p.Green)) })
	}
	return append(rows, layout.Spacer{Height: 16}.Layout)
}

// ixNameHint is what an answer is called while nothing is typed for it: in
// a flow, the value that holds it.
func (u *UI) ixNameHint(id string, asked bool) string {
	switch {
	case !asked:
		return "Answer's name"
	case u.dialog.flow != nil:
		return "{" + id + "}"
	}
	return id
}

// ixStepCard is one step's block. named is the step with its answers' names.
func (u *UI) ixStepCard(gtx C, a *ixAskState, i int, named *model.IxStep, problems []model.IxProblem) D {
	p := u.pal
	s := a.steps[i]
	key := "ix:f:" + itoa(i) + ":"
	labels := make([]string, len(model.IxStepKinds))
	for j, k := range model.IxStepKinds {
		labels[j] = k.Label()
	}
	parts := []layout.Widget{func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(u.label(15, "Step "+itoa(i+1), p.Text, labelOpts{weight: font.Medium}).Layout),
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Flexed(1, func(gtx C) D { return u.ixPills(gtx, key+"k:", labels, slices.Index(model.IxStepKinds, s.kind)) }),
			layout.Rigid(func(gtx C) D {
				if len(a.steps) < 2 {
					return D{}
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.ixUp(gtx, key+"up") }),
					layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn(key+"down"), icChevron, 30, 20, p.TextSecondary) }),
					layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn(key+"del"), icDelete, 30, 20, p.Danger) }))
			}),
		)
	}}
	if s.kind == model.IxStepText {
		parts = append(parts, func(gtx C) D { return u.pollLine(gtx, &s.label, "Title, like Your details", false) })
		for j, l := range s.fields {
			fk := key + "l:" + itoa(j) + ":"
			parts = append(parts, func(gtx C) D {
				hint := u.ixNameHint(named.Fields[j].ID, trimSpace(l.label.Text()) != "")
				return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(5, func(gtx C) D { return u.pollLine(gtx, &l.label, "What to write, like Name", false) }),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(3, func(gtx C) D { return u.pollLine(gtx, &l.id, hint, false) }),
						layout.Rigid(func(gtx C) D { return u.ixTakeOut(gtx, fk+"del", len(s.fields) > 1) }))
				})
			}, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, &l.def, "Filled in with (optional)", false) }),
					layout.Rigid(layout.Spacer{Width: 12}.Layout),
					layout.Rigid(func(gtx C) D { return u.ixTick(gtx, fk+"need", "Required", l.required) }),
					layout.Rigid(layout.Spacer{Width: 28}.Layout))
			})
		}
		if len(s.fields) < model.IxMaxFields {
			parts = append(parts, func(gtx C) D { return u.ixLink(gtx, key+"addfield", "Add field") })
		}
	} else {
		parts = append(parts, u.ixOptionParts(key, s, named, true)...)
	}
	parts = append(parts, func(gtx C) D {
		return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D {
			return u.pollLine(gtx, &s.button, "Text of the step's own button (optional)", false)
		})
	})
	for _, pr := range problems {
		if pr.Field == "step:"+itoa(i) {
			parts = append(parts, u.ixProblem(pr))
			break
		}
	}
	return u.ixCard(gtx, parts)
}

// ixOptionParts are a question's rows: the question, its options, and what
// may be answered. A step's options can ask more.
func (u *UI) ixOptionParts(key string, s *ixStepState, named *model.IxStep, step bool) []layout.Widget {
	p := u.pal
	hint := "Question, like What would you like?"
	if !step {
		hint = "Question, like Which size?"
	}
	parts := []layout.Widget{func(gtx C) D {
		name := u.ixNameHint(named.ID, trimSpace(s.label.Text()) != "")
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(5, func(gtx C) D { return u.pollLine(gtx, &s.label, hint, false) }),
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Flexed(3, func(gtx C) D { return u.pollLine(gtx, &s.id, name, false) }),
			layout.Rigid(func(gtx C) D {
				if step {
					return layout.Spacer{Width: 28}.Layout(gtx)
				}
				return u.ixTakeOut(gtx, key+"del", true)
			}))
	}}
	for j, o := range s.options {
		ok := key + "o:" + itoa(j) + ":"
		parts = append(parts, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return clickable(gtx, u.btn(ok+"on"), func(gtx C) D {
						return layout.Inset{Top: 6, Bottom: 6, Right: 10}.Layout(gtx, func(gtx C) D { return u.ixChoice(gtx, s.multiple, o.on) })
					})
				}),
				layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, &o.title, "Option "+itoa(j+1), false) }),
				layout.Rigid(func(gtx C) D { return u.ixTakeOut(gtx, ok+"del", len(s.options) > 1) }))
		})
		if !step || s.kind != model.IxStepPills || s.multiple {
			continue
		}
		for k, q := range o.follow {
			parts = append(parts, func(gtx C) D {
				return layout.Inset{Left: 30, Top: 4, Bottom: 4}.Layout(gtx, func(gtx C) D {
					rows := u.ixOptionParts(ok+"q:"+itoa(k)+":", q, &named.Options[j].Follow[k], false)
					return u.ixIndented(gtx, rows)
				})
			})
		}
		if trimSpace(o.title.Text()) != "" && len(o.follow) < model.IxMaxFollow {
			parts = append(parts, func(gtx C) D {
				s := "Ask something once it's chosen"
				if len(o.follow) > 0 {
					s = "Ask something else too"
				}
				return layout.Inset{Left: 30}.Layout(gtx, func(gtx C) D { return u.ixLink(gtx, ok+"more", s) })
			})
		}
	}
	return append(parts, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D { return u.ixLink(gtx, key+"addopt", "Add option") }),
			layout.Rigid(func(gtx C) D { return u.ixTick(gtx, key+"several", "Several answers", s.multiple) }),
			layout.Rigid(layout.Spacer{Width: 16}.Layout),
			layout.Rigid(func(gtx C) D { return u.ixTick(gtx, key+"own", "Own answer", s.custom) }))
	}, func(gtx C) D {
		if !slices.ContainsFunc(s.options, func(o *ixOptionState) bool { return o.on }) {
			return D{}
		}
		return layout.Inset{Top: 4}.Layout(gtx, u.label(12.5, "The ticked option is chosen from the start.", p.TextSecondary, labelOpts{maxLines: 2}).Layout)
	})
}

// ixIndented are rows with a line down their left side.
func (u *UI) ixIndented(gtx C, rows []layout.Widget) D {
	in := gtx
	in.Constraints.Max.X -= gtx.Dp(12)
	d := record(in, func(gtx C) D {
		children := make([]layout.FlexChild, len(rows))
		for i, w := range rows {
			children[i] = layout.Rigid(w)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	fillRect(gtx, image.Rect(0, 0, gtx.Dp(2), d.size.Y), u.pal.PopupBorder)
	d.at(gtx, gtx.Dp(12), 0)
	return D{Size: image.Pt(gtx.Constraints.Max.X, d.size.Y)}
}

// ixCard is a block of the builder's form.
func (u *UI) ixCard(gtx C, parts []layout.Widget) D {
	p := u.pal
	return layout.Inset{Left: 16, Right: 16, Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		m := op.Record(gtx.Ops)
		dims := layout.UniformInset(12).Layout(gtx, func(gtx C) D {
			children := make([]layout.FlexChild, len(parts))
			for j, w := range parts {
				children[j] = layout.Rigid(w)
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
		call := m.Stop()
		fillRRect(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(10), mix(p.Dialog, p.Hover, 0.55))
		call.Add(gtx.Ops)
		return dims
	})
}

// ixProblem is what's wrong with a block, under it.
func (u *UI) ixProblem(pr model.IxProblem) layout.Widget {
	col := u.pal.Danger
	if !pr.Blocking {
		col = u.pal.TextSecondary
	}
	return func(gtx C) D {
		return layout.Inset{Top: 4}.Layout(gtx, u.label(13, pr.Text, col, labelOpts{maxLines: 2}).Layout)
	}
}

// ixUp is the button that moves something up: the chevron turned over.
func (u *UI) ixUp(gtx C, key string) D {
	sz := gtx.Dp(30)
	c := f32.Pt(float32(sz)/2, float32(sz)/2)
	defer op.Affine(f32.Affine2D{}.Rotate(c, math.Pi)).Push(gtx.Ops).Pop()
	return u.iconButton(gtx, u.btn(key), icChevron, 30, 20, u.pal.TextSecondary)
}

// ixTakeOut is the small ✕ at a line's end, or its room while the line has
// to stay.
func (u *UI) ixTakeOut(gtx C, key string, can bool) D {
	if !can {
		return layout.Spacer{Width: 28}.Layout(gtx)
	}
	return u.iconButton(gtx, u.btn(key), icClose, 28, 18, u.pal.TextSecondary)
}

// ixChoice is an option's circle, or its box where several may be chosen.
func (u *UI) ixChoice(gtx C, several, on bool) D {
	if !several {
		return u.radioRing(gtx, on)
	}
	box, col := icCheckBoxEmpty, u.pal.TextSecondary
	if on {
		box, col = icCheckBox, u.pal.Green
	}
	return iconW(box, 20, col)(gtx)
}

// ixTick is a box to tick and its label.
func (u *UI) ixTick(gtx C, key, label string, on bool) D {
	p := u.pal
	c := u.btn(key)
	return clickable(gtx, c, func(gtx C) D {
		return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.ixChoice(gtx, true, on) }),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(u.label(13.5, label, mix(p.TextSecondary, p.Text, u.hover(gtx, c)), labelOpts{maxLines: 1}).Layout))
		})
	})
}

// formFill is a form open to be filled in.
type formFill struct {
	form   model.IxForm // its answers named
	step   int
	picked map[string][]string       // by question, the options' IDs
	texts  map[string]*widget.Editor // by field, and by question for an answer of one's own
	key    string                    // what it was opened with
}

// set opens form, whose options chosen from the start are chosen. The same
// one stays as it is.
func (f *formFill) set(form *model.IxForm) {
	c := (&model.InteractiveDraft{Form: *form}).Clone().Form
	c.Name()
	key := formKey(&c)
	if f.key == key && f.picked != nil {
		f.form = c
		return
	}
	step := min(f.step, max(0, len(c.Steps)-1))
	*f = formFill{form: c, step: step, key: key, picked: map[string][]string{}, texts: map[string]*widget.Editor{}}
	var begin func(s *model.IxStep)
	begin = func(s *model.IxStep) {
		for i, r := range s.Rows() {
			if s.Options[i].Default {
				f.picked[s.ID] = append(f.picked[s.ID], r.ID)
			}
			for k := range s.Options[i].Follow {
				begin(&s.Options[i].Follow[k])
			}
		}
		for _, l := range s.Fields {
			f.text(l.ID).SetText(l.Default)
		}
	}
	for i := range c.Steps {
		begin(&c.Steps[i])
	}
}

// formKey tells forms apart by what filling them in depends on.
func formKey(f *model.IxForm) string {
	var s string
	var add func(ss []model.IxStep)
	add = func(ss []model.IxStep) {
		for i := range ss {
			st := &ss[i]
			s += "\n" + itoa(int(st.Kind)) + st.ID
			if st.Multiple {
				s += "+"
			}
			for j, r := range st.Rows() {
				s += "\t" + r.ID
				if st.Options[j].Default {
					s += "*"
				}
				add(st.Options[j].Follow)
			}
			for _, l := range st.Fields {
				s += "\t" + l.ID + "=" + l.Default
			}
		}
	}
	add(f.Steps)
	return s
}

func (f *formFill) text(id string) *widget.Editor {
	ed := f.texts[id]
	if ed == nil {
		ed = &widget.Editor{SingleLine: true, Submit: true, MaxLen: model.IxMaxFieldText}
		f.texts[id] = ed
	}
	return ed
}

// asked are a step's questions as it stands: its own, and those of the pill
// that's chosen.
func (f *formFill) asked(s *model.IxStep) []*model.IxStep {
	out := []*model.IxStep{s}
	if s.Kind != model.IxStepPills || s.Multiple {
		return out
	}
	for i, r := range s.Rows() {
		if slices.Contains(f.picked[s.ID], r.ID) {
			for k := range s.Options[i].Follow {
				out = append(out, &s.Options[i].Follow[k])
			}
		}
	}
	return out
}

// wants is a field of the step that must be filled in and isn't.
func (f *formFill) wants(s *model.IxStep) string {
	for _, l := range s.Fields {
		if l.Required && trimSpace(f.text(l.ID).Text()) == "" {
			return l.Label
		}
	}
	return ""
}

// answers are what was filled in, by question: nothing for those that
// weren't answered.
func (f *formFill) answers() map[string][]string {
	out := map[string][]string{}
	for i := range f.form.Steps {
		for _, s := range f.asked(&f.form.Steps[i]) {
			if s.Kind != model.IxStepText {
				a := slices.Clone(f.picked[s.ID])
				if own := trimSpace(f.text(s.ID).Text()); s.Custom && own != "" {
					if !s.Multiple {
						a = nil
					}
					a = append(a, own)
				}
				if len(a) > 0 {
					out[s.ID] = a
				}
			}
			for _, l := range s.Fields {
				if v := trimSpace(f.text(l.ID).Text()); v != "" {
					out[l.ID] = []string{v}
				}
			}
		}
	}
	return out
}

// formSheet is the form as it opens on a phone, one step at a time. sent is
// set once its last button is pressed, and closed by its ✕.
func (u *UI) formSheet(gtx C, key string, f *formFill) (dims D, sent, closed bool) {
	p := u.pal
	if len(f.form.Steps) == 0 {
		return D{}, false, u.btn(key + "close").Clicked(gtx)
	}
	f.step = min(f.step, len(f.form.Steps)-1)
	if u.btn(key + "close").Clicked(gtx) {
		closed = true
	}
	if u.btn(key+"back").Clicked(gtx) && f.step > 0 {
		f.step--
	}
	last := f.step == len(f.form.Steps)-1
	if u.btn(key + "go").Clicked(gtx) {
		s := &f.form.Steps[f.step]
		switch want := f.wants(s); {
		case want != "":
			u.toast("Fill in “" + want + "” first.")
		case last:
			sent = true
		default:
			f.step++
			last = f.step == len(f.form.Steps)-1
		}
	}
	s := &f.form.Steps[f.step]
	n := len(f.form.Steps)
	parts := []layout.Widget{func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if f.step == 0 {
					return D{Size: image.Pt(gtx.Dp(32), gtx.Dp(32))}
				}
				return u.iconButton(gtx, u.btn(key+"back"), icBack, 32, 20, p.IconStrong)
			}),
			layout.Flexed(1, func(gtx C) D {
				count := ""
				if n > 1 {
					count = itoa(f.step+1) + " of " + itoa(n)
				}
				l := record(gtx, func(gtx C) D {
					gtx.Constraints.Min = image.Point{}
					return u.label(14, count, p.TextSecondary, labelOpts{weight: font.Medium, maxLines: 1}).Layout(gtx)
				})
				w := gtx.Constraints.Max.X
				l.at(gtx, (w-l.size.X)/2, 0)
				return D{Size: image.Pt(w, l.size.Y)}
			}),
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn(key+"close"), icClose, 32, 20, p.IconStrong) }))
	}}
	for i, q := range f.asked(s) {
		parts = append(parts, u.formQuestion(gtx, key, f, q, i > 0)...)
	}
	parts = append(parts, func(gtx C) D {
		label := trimSpace(s.Button)
		if label == "" {
			label = "Next"
			if last {
				label = "Submit"
			}
		}
		return layout.Inset{Top: 14}.Layout(gtx, func(gtx C) D {
			c := u.btn(key + "go")
			return clickable(gtx, c, func(gtx C) D {
				w, h := gtx.Constraints.Max.X, gtx.Dp(42)
				gtx.Constraints.Min = image.Point{}
				fillRRect(gtx, image.Rect(0, 0, w, h), h/2, mix(p.Green, p.Text, 0.08*u.hover(gtx, c)))
				l := record(gtx, u.label(14.5, label, p.OnGreen, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
				l.at(gtx, (w-l.size.X)/2, (h-l.size.Y)/2)
				return D{Size: image.Pt(w, h)}
			})
		})
	})
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	dims = layout.Inset{Left: 16, Right: 12, Top: 10, Bottom: 14}.Layout(gtx, func(gtx C) D {
		children := make([]layout.FlexChild, len(parts))
		for i, w := range parts {
			children[i] = layout.Rigid(w)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := m.Stop()
	borderRRect(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(14), p.Dialog, p.PopupBorder)
	call.Add(gtx.Ops)
	return dims, sent, closed
}

// formQuestion are a question's rows in the form. more is set for one a pill
// asks.
func (u *UI) formQuestion(gtx C, key string, f *formFill, q *model.IxStep, more bool) []layout.Widget {
	p := u.pal
	size := unit.Sp(17)
	if more {
		size = 15
	}
	var parts []layout.Widget
	if l := trimSpace(q.Label); l != "" || !more {
		if l == "" {
			l = "Your question"
		}
		parts = append(parts, func(gtx C) D {
			return layout.Inset{Top: 8, Bottom: 6}.Layout(gtx, u.label(size, l, p.Text, labelOpts{weight: font.Medium, maxLines: 4}).Layout)
		})
	}
	if q.Kind == model.IxStepText {
		for i, l := range q.Fields {
			label := trimSpace(l.Label)
			if label == "" {
				label = "Field " + itoa(i+1)
			}
			if l.Required {
				label += " *"
			}
			ed := f.text(l.ID)
			parts = append(parts, func(gtx C) D { return u.formBox(gtx, ed, label) })
		}
		return parts
	}
	rows := q.Rows()
	pick := func(i int) {
		id, on := rows[i].ID, slices.Contains(f.picked[q.ID], rows[i].ID)
		switch {
		case !q.Multiple:
			f.picked[q.ID] = []string{id}
			f.text(q.ID).SetText("")
		case on:
			f.picked[q.ID] = slices.DeleteFunc(slices.Clone(f.picked[q.ID]), func(s string) bool { return s == id })
		default:
			f.picked[q.ID] = append(f.picked[q.ID], id)
		}
	}
	titles := make([]string, len(rows))
	for i, r := range rows {
		if titles[i] = r.Title; r.Title == "" {
			titles[i] = "Option " + itoa(i+1)
		}
		if u.btn(key + "q:" + q.ID + ":" + itoa(i)).Clicked(gtx) {
			pick(i)
		}
	}
	on := func(i int) bool { return slices.Contains(f.picked[q.ID], rows[i].ID) }
	if q.Kind == model.IxStepPills {
		parts = append(parts, func(gtx C) D {
			return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx C) D { return u.formPills(gtx, key+"q:"+q.ID+":", titles, on) })
		})
	} else {
		for i, t := range titles {
			c := u.btn(key + "q:" + q.ID + ":" + itoa(i))
			parts = append(parts, func(gtx C) D {
				return clickable(gtx, c, func(gtx C) D {
					return layout.Inset{Top: 9, Bottom: 9, Right: 6}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, u.label(15, t, p.Text, labelOpts{maxLines: 2}).Layout),
							layout.Rigid(layout.Spacer{Width: 10}.Layout),
							layout.Rigid(func(gtx C) D { return u.ixChoice(gtx, q.Multiple, on(i)) }))
					})
				})
			})
		}
	}
	if q.Custom {
		ed := f.text(q.ID)
		if !q.Multiple && trimSpace(ed.Text()) != "" {
			delete(f.picked, q.ID)
		}
		parts = append(parts, func(gtx C) D { return u.formBox(gtx, ed, "Your own answer") })
	}
	return parts
}

// formPills are a question's options in rows, those chosen filled in.
func (u *UI) formPills(gtx C, prefix string, titles []string, on func(i int) bool) D {
	p := u.pal
	w, gap, x, y := gtx.Constraints.Max.X, gtx.Dp(8), 0, 0
	h, pad := gtx.Dp(34), gtx.Dp(14)
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max.X = max(0, w-2*pad)
	for i, t := range titles {
		c := u.btn(prefix + itoa(i))
		bg, fg, line := p.Dialog, p.Text, p.PopupBorder
		if on(i) {
			bg = mix(p.Dialog, p.Green, 0.22)
			fg, line = p.Green, p.Green
		}
		l := record(gtx, u.label(14, t, fg, labelOpts{maxLines: 1}).Layout)
		sz := image.Pt(l.size.X+2*pad, h)
		if x > 0 && x+sz.X > w {
			x, y = 0, y+h+gap
		}
		tr := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		clickable(gtx, c, func(gtx C) D {
			borderRRect(gtx, image.Rectangle{Max: sz}, h/2, mix(bg, p.Text, 0.06*u.hover(gtx, c)), line)
			l.at(gtx, pad, (h-l.size.Y)/2)
			return D{Size: sz}
		})
		tr.Pop()
		x += sz.X + gap
	}
	return D{Size: image.Pt(w, y+h)}
}

// formBox is a text field of the form, outlined as phones draw theirs.
func (u *UI) formBox(gtx C, ed *widget.Editor, hint string) D {
	p := u.pal
	return layout.Inset{Top: 4, Bottom: 6, Right: 4}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		in := record(gtx, func(gtx C) D {
			return layout.Inset{Left: 12, Right: 12, Top: 10, Bottom: 10}.Layout(gtx, func(gtx C) D {
				e := u.editor(ed, hint)
				e.TextSize, e.Color, e.HintColor = 15, p.Text, p.TextSecondary
				return e.Layout(gtx)
			})
		})
		line := p.PopupBorder
		if gtx.Focused(ed) {
			line = p.Green
		}
		borderRRect(gtx, image.Rectangle{Max: in.size}, gtx.Dp(8), p.Dialog, line)
		in.at(gtx, 0, 0)
		return D{Size: in.size}
	})
}
