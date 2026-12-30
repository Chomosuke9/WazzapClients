package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// The attach menu's Interactive message: a builder for the messages bots
// and businesses send: buttons of any native flow, a list, a carousel, an
// offer, a form (ixform.go) or a payment (ixpay.go): model.IxTypes. What's
// written is on the left and, on the right, the message as the chat's own bubble draws
// it (model.InteractiveDraft.Preview), with what is still wrong under it.
// Few of them show on every WhatsApp app: what doesn't says so where it's
// chosen (ixLimits), and Who can see it sums the message up (ixReach).

// ixState is the message being built.
type ixState struct {
	header          model.IxHeaderKind
	title, subtitle widget.Editor
	file            string // a media header's file
	thumb           []byte // its picture, for the preview
	pic             int    // which picked file that is (UI.ixPics)
	want            int    // the pick it waits for; 0 once its kind changed
	picking         bool
	picked          chan ixPicked
	body, footer    widget.Editor
	buttons         []*ixButtonState
	form, side      widget.List // the form, and the preview beside it
	typ             model.IxType
	cards           []*ixCardState // a carousel's
	at              cardScroll     // where the preview shows them
	lat, lng        widget.Editor  // a location header's
	list            *ixButtonState // a list message's button
	// An offer's title, code and link, and how long it lasts (ixOfferFor).
	offer, offerCode, offerURL widget.Editor
	offerFor                   int
	forMac                     bool       // InteractiveDraft.CopyForMac
	ask                        ixAskState // a form's
	pay                        ixPayState // a payment's
}

// ixOfferFor are how long an offer can last.
var ixOfferFor = []struct {
	label string
	d     time.Duration
}{{"No end", 0}, {"1 hour", time.Hour}, {"1 day", 24 * time.Hour}, {"3 days", 72 * time.Hour}, {"7 days", 7 * 24 * time.Hour}}

// ixHeaders are the headers a type of message can have.
func ixHeaders(t model.IxType) []model.IxHeaderKind {
	if t == model.IxTypeButtons {
		return model.IxHeaderKinds
	}
	return []model.IxHeaderKind{model.IxHeaderNone, model.IxHeaderText}
}

// ixCardState is one of a carousel's cards.
type ixCardState struct {
	header       model.IxHeaderKind
	file         string
	thumb        []byte
	pic, want    int // as ixState's
	body, footer widget.Editor
	buttons      []*ixButtonState
}

func newIxCard() *ixCardState {
	c := &ixCardState{header: model.IxHeaderImage, buttons: []*ixButtonState{newIxButton(model.IxQuickReply)}}
	oneLine(&c.footer)
	return c
}

// ixCardKinds are the buttons a card can have: all but lists.
var ixCardKinds = []model.IxButtonKind{model.IxQuickReply, model.IxURL, model.IxCopy, model.IxCall}

// ixPicked is a header file picked in the background, and its picture.
type ixPicked struct {
	card  *ixCardState // nil for the message's own header
	pick  int          // UI.ixPics as it was asked for
	path  string
	thumb []byte
}

type ixButtonState struct {
	kind                        model.IxButtonKind
	label, id, url, code, phone widget.Editor
	flow, params                widget.Editor // another native flow's name and JSON
	sections                    []*ixSectionState
	made                        string // the ID it goes by while id is empty (model.IxMadeID)
}

type ixSectionState struct {
	title widget.Editor
	rows  []*ixRowState
}

type ixRowState struct {
	id, title, desc widget.Editor
	made            string // as ixButtonState's
}

// ixID puts an ID in its field, or in made when it was made up.
func ixID(ed *widget.Editor, made *string, id string) {
	if model.IxMadeID(id) > 0 {
		*made = id
		return
	}
	ed.SetText(id)
}

// ixIDOf is what ixID was given, or what was typed since.
func ixIDOf(ed *widget.Editor, made string) string {
	if s := ed.Text(); trimSpace(s) != "" || made == "" {
		return s
	}
	return made
}

func oneLine(eds ...*widget.Editor) {
	for _, ed := range eds {
		ed.SingleLine, ed.Submit = true, true
	}
}

func newIxRow() *ixRowState {
	r := &ixRowState{}
	oneLine(&r.id, &r.title, &r.desc)
	return r
}

func newIxSection() *ixSectionState {
	s := &ixSectionState{rows: []*ixRowState{newIxRow()}}
	oneLine(&s.title)
	return s
}

func newIxButton(k model.IxButtonKind) *ixButtonState {
	b := &ixButtonState{kind: k}
	oneLine(&b.label, &b.id, &b.url, &b.code, &b.phone, &b.flow)
	if k == model.IxSingleSelect {
		b.sections = []*ixSectionState{newIxSection()}
	}
	return b
}

// openInteractive opens the builder with one quick reply to start from.
func (u *UI) openInteractive() {
	u.dialog = dialogState{kind: dialogInteractive}
	ix := &u.dialog.ix
	u.ixInit(ix)
	u.requestFocus(&ix.body)
}

// ixInit makes an empty form with one quick reply.
func (u *UI) ixInit(ix *ixState) {
	ix.form.Axis = layout.Vertical
	ix.header = model.IxHeaderNone
	ix.side.Axis = layout.Vertical
	oneLine(&ix.title, &ix.subtitle, &ix.footer, &ix.lat, &ix.lng, &ix.offer, &ix.offerCode, &ix.offerURL)
	ix.list = newIxButton(model.IxSingleSelect)
	ix.buttons = []*ixButtonState{newIxButton(model.IxQuickReply)}
	oneLine(&ix.ask.button)
	ix.ask.steps = []*ixStepState{newIxStep(model.IxStepChoice)}
	ix.pay.init()
}

// setType makes it another type of message.
func (ix *ixState) setType(t model.IxType) {
	ix.typ = t
	if t == model.IxTypeCarousel && len(ix.cards) == 0 {
		ix.cards = []*ixCardState{newIxCard(), newIxCard()}
	}
}

// load fills the form with a message written before (draft undoes it).
func (ix *ixState) load(d *model.InteractiveDraft) {
	button := func(b model.IxButton) *ixButtonState {
		s := newIxButton(b.Kind)
		for ed, v := range map[*widget.Editor]string{&s.label: b.Label, &s.url: b.URL, &s.code: b.Code, &s.phone: b.Phone, &s.flow: b.Flow, &s.params: b.Params} {
			ed.SetText(v)
		}
		ixID(&s.id, &s.made, b.ID)
		if len(b.Sections) > 0 {
			s.sections = nil
		}
		for _, sec := range b.Sections {
			n := newIxSection()
			n.title.SetText(sec.Title)
			n.rows = nil
			for _, r := range sec.Rows {
				row := newIxRow()
				ixID(&row.id, &row.made, r.ID)
				row.title.SetText(r.Title)
				row.desc.SetText(r.Description)
				n.rows = append(n.rows, row)
			}
			s.sections = append(s.sections, n)
		}
		return s
	}
	buttons := func(bs []model.IxButton) []*ixButtonState {
		var out []*ixButtonState
		for _, b := range bs {
			out = append(out, button(b))
		}
		return out
	}
	ix.typ, ix.forMac = d.Type, d.CopyForMac
	ix.header, ix.file, ix.thumb = d.Header.Kind, d.Header.File, d.Header.Thumb
	for ed, v := range map[*widget.Editor]string{&ix.title: d.Header.Title, &ix.subtitle: d.Header.Subtitle, &ix.lat: d.Header.Lat, &ix.lng: d.Header.Lng,
		&ix.body: d.Body, &ix.footer: d.Footer, &ix.offer: d.Offer.Text, &ix.offerCode: d.Offer.Code, &ix.offerURL: d.Offer.URL} {
		ed.SetText(v)
	}
	for i, f := range ixOfferFor {
		if f.d == d.Offer.For {
			ix.offerFor = i
		}
	}
	ix.ask.load(&d.Form)
	ix.pay.load(&d.Payment)
	list := d.List
	list.Kind = model.IxSingleSelect
	ix.list, ix.buttons, ix.cards = button(list), buttons(d.Buttons), nil
	for _, c := range d.Cards {
		n := newIxCard()
		n.header, n.file, n.thumb = c.Header.Kind, c.Header.File, c.Header.Thumb
		n.body.SetText(c.Body)
		n.footer.SetText(c.Footer)
		n.buttons = buttons(c.Buttons)
		ix.cards = append(ix.cards, n)
	}
}

// draft is what the form holds.
func (ix *ixState) draft() *model.InteractiveDraft {
	d := &model.InteractiveDraft{
		Header: model.IxHeader{Kind: ix.header, Title: ix.title.Text(), Subtitle: ix.subtitle.Text(),
			File: ix.file, Thumb: ix.thumb, Lat: ix.lat.Text(), Lng: ix.lng.Text()},
		Type:   ix.typ,
		Body:   ix.body.Text(),
		Footer: ix.footer.Text(),
		Offer: model.IxOffer{Text: ix.offer.Text(), Code: ix.offerCode.Text(), URL: ix.offerURL.Text(),
			For: ixOfferFor[ix.offerFor].d},
	}
	d.Buttons = ixButtons(ix.buttons)
	if ix.list != nil {
		d.List = ixButtons([]*ixButtonState{ix.list})[0]
	}
	d.CopyForMac = ix.forMac && ixCopies(d)
	switch ix.typ {
	case model.IxTypeForm:
		d.Form = ix.ask.draft()
	case model.IxTypePayment:
		d.Payment = ix.pay.draft()
	}
	if !slices.Contains(ixHeaders(ix.typ), ix.header) {
		d.Header = model.IxHeader{}
	}
	if ix.typ == model.IxTypeCarousel {
		d.Header, d.Footer, d.Buttons = model.IxHeader{}, "", nil
		for _, c := range ix.cards {
			d.Cards = append(d.Cards, model.IxCard{Header: model.IxHeader{Kind: c.header, File: c.file, Thumb: c.thumb},
				Body: c.body.Text(), Footer: c.footer.Text(), Buttons: ixButtons(c.buttons)})
		}
	}
	return d
}

// ixCopies reports whether a draft copies a code in a form that differs
// between apps (CopyForMac).
func ixCopies(d *model.InteractiveDraft) bool {
	switch d.Type {
	case model.IxTypeOffer:
		return true
	case model.IxTypeButtons:
		return slices.ContainsFunc(d.Buttons, func(b model.IxButton) bool { return b.Name() == "cta_copy" })
	}
	return false
}

// ixButtons are the form's buttons as the draft's.
func ixButtons(buttons []*ixButtonState) []model.IxButton {
	var out []model.IxButton
	for _, b := range buttons {
		db := model.IxButton{Kind: b.kind, Label: b.label.Text(), ID: b.id.Text(), URL: b.url.Text(),
			Code: b.code.Text(), Phone: b.phone.Text(), Flow: b.flow.Text(), Params: b.params.Text()}
		if b.kind == model.IxQuickReply {
			db.ID = ixIDOf(&b.id, b.made)
		}
		for _, s := range b.sections {
			sec := model.ListSection{Title: s.title.Text()}
			for _, r := range s.rows {
				sec.Rows = append(sec.Rows, model.ListRow{ID: ixIDOf(&r.id, r.made), Title: r.title.Text(), Description: r.desc.Text()})
			}
			db.Sections = append(db.Sections, sec)
		}
		out = append(out, db)
	}
	return out
}

// pickHeaderFile opens the system's file dialog for a media header: card's,
// or the message's own when it's nil.
func (u *UI) pickHeaderFile(card *ixCardState, kind model.IxHeaderKind) {
	ix := &u.dialog.ix
	if ix.picking {
		return
	}
	var filters []filepick.Filter
	switch kind {
	case model.IxHeaderImage:
		filters = []filepick.Filter{{Name: "Images", Exts: photoExts}}
	case model.IxHeaderVideo:
		filters = []filepick.Filter{{Name: "Videos", Exts: videoExts}}
	}
	filters = append(filters, filepick.Filter{Name: "All files"})
	if ix.picked == nil {
		ix.picked = make(chan ixPicked, 1)
	}
	ix.picking = true
	u.ixPics++
	pick := u.ixPics
	if card != nil {
		card.want = pick
	} else {
		ix.want = pick
	}
	out, notify, img := ix.picked, u.images.invalidate, kind == model.IxHeaderImage
	go func() {
		paths, err := openFiles("Choose the header's file", false, filters...)
		r := ixPicked{card: card, pick: pick}
		if err == nil && len(paths) > 0 {
			r.path = paths[0]
			if img {
				r.thumb = smallJPEG(r.path, 480)
			}
		}
		out <- r
		if notify != nil {
			notify()
		}
	}()
}

// smallJPEG is a picture's file made at most px wide, or nil.
func smallJPEG(path string, px int) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > px {
		w, h = px, h*px/w
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(w, 1), max(h, 1)))
	for y := range dst.Bounds().Dy() {
		for x := range dst.Bounds().Dx() {
			dst.Set(x, y, src.At(b.Min.X+x*b.Dx()/dst.Bounds().Dx(), b.Min.Y+y*b.Dy()/dst.Bounds().Dy()))
		}
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}) != nil {
		return nil
	}
	return buf.Bytes()
}

// interactivePanel is the builder.
func (u *UI) interactivePanel(gtx C) D {
	d := &u.dialog
	ix := &d.ix
	p := u.pal
	open := d.isOpen()
	flow := d.flow // the message is a block's: nothing is sent, and IDs are given
	select {
	case r := <-ix.picked:
		ix.picking = false
		switch {
		case r.path == "":
		case r.card == nil && ix.want == r.pick:
			ix.file, ix.thumb, ix.pic = r.path, r.thumb, r.pick
		case r.card != nil && r.card.want == r.pick && slices.Contains(ix.cards, r.card):
			// The card may have moved since.
			r.card.file, r.card.thumb, r.card.pic = r.path, r.thumb, r.pick
		}
	default:
	}
	if u.btn("ix:close").Clicked(gtx) {
		if flow != nil {
			u.flowWritten(flow)
			return D{}
		}
		u.closeDialog()
	}
	for i, k := range model.IxHeaderKinds {
		if u.btn("ix:hk:"+itoa(i)).Clicked(gtx) && ix.header != k {
			ix.header, ix.file, ix.thumb, ix.want = k, "", nil, 0
		}
	}
	for i, t := range model.IxTypes {
		if u.btn("ix:type:"+itoa(i)).Clicked(gtx) && ix.typ != t {
			ix.setType(t)
			ix.form.Position, ix.side.Position = layout.Position{}, layout.Position{}
		}
	}
	for i := range ixOfferFor {
		if u.btn("ix:for:" + itoa(i)).Clicked(gtx) {
			ix.offerFor = i
		}
	}
	for i := range 2 {
		if u.btn("ix:mac:" + itoa(i)).Clicked(gtx) {
			ix.forMac = i == 1
		}
	}
	if u.btn("ix:file").Clicked(gtx) && open {
		u.pickHeaderFile(nil, ix.header)
	}
	if u.btn("ix:add").Clicked(gtx) && len(ix.buttons) < model.IxMaxButtons {
		ix.buttons = append(ix.buttons, newIxButton(model.IxQuickReply))
		u.requestFocus(&ix.buttons[len(ix.buttons)-1].label)
	}
	u.ixButtonClicks(gtx, "ix:b:", &ix.buttons, model.IxButtonKinds)
	list := []*ixButtonState{ix.list}
	u.ixButtonClicks(gtx, "ix:l:", &list, nil)
	u.ixCardClicks(gtx, ix)
	u.ixAskClicks(gtx, ix)
	u.ixPayClicks(gtx, ix)
	draft := ix.draft()
	problems := draft.Problems()
	if flow != nil {
		draft.Answers() // gives those without an ID theirs
		problems = draft.FlowProblems()
	}
	ready := draft.Ready()
	if u.btn("ix:send").Clicked(gtx) && open {
		if flow != nil {
			u.flowWritten(flow)
			return D{}
		}
		if !ready {
			u.toast(problems[0].Text)
		} else if u.selected != nil {
			if m := u.backend.SendInteractive(u.selected.ID, *draft); m != nil {
				u.upsertMessage(m)
				u.scrollMessages(layout.Position{})
				u.closeDialog()
			}
		}
	}

	w := min(gtx.Dp(1080), gtx.Constraints.Max.X-gtx.Dp(32))
	h := min(gtx.Dp(820), gtx.Constraints.Max.Y-gtx.Dp(48))
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	defer clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(16)).Push(gtx.Ops).Pop()
	rows := u.ixFormRows(ix, draft, problems)
	formW := w * 11 / 20
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.formHeader(gtx, "ix:close", "Interactive message") }),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints = layout.Exact(image.Pt(formW, gtx.Constraints.Max.Y))
					return u.scrollList(gtx, &ix.form, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
				}),
				layout.Rigid(func(gtx C) D {
					fillRect(gtx, image.Rect(0, 0, max(1, gtx.Dp(1)), gtx.Constraints.Max.Y), p.Divider)
					return D{Size: image.Pt(max(1, gtx.Dp(1)), gtx.Constraints.Max.Y)}
				}),
				layout.Flexed(1, func(gtx C) D { return u.ixPreview(gtx, ix, draft, problems) }),
			)
		}),
		layout.Rigid(func(gtx C) D {
			if flow == nil {
				return u.formSendGrey(gtx, "ix:send", ready)
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Top: 12, Bottom: 16, Left: 24, Right: 20}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, u.label(13, ixFlowNote(draft), p.TextSecondary, labelOpts{maxLines: 2}).Layout),
					layout.Rigid(layout.Spacer{Width: 16}.Layout),
					layout.Rigid(func(gtx C) D { return u.dialogButton(gtx, "ix:send", dialogButton{label: "Done", primary: true}) }))
			})
		}),
	)
}

// ixFlowNote says what a flow does with a message's answers.
func ixFlowNote(d *model.InteractiveDraft) string {
	switch d.Type {
	case model.IxTypeForm:
		return "The flow waits for the form, and keeps each answer under its name: {" + ixFirstAnswer(d) + "} in the blocks after it."
	case model.IxTypePayment:
		return "The flow goes on at once: WhatsApp doesn't say whether anyone paid."
	}
	return "Each quick reply, list row and location button gets a way on in the flow."
}

// ixFirstAnswer is what a form's first answer is called.
func ixFirstAnswer(d *model.InteractiveDraft) string {
	form := d.Clone().Form
	if qs := form.Questions(); len(qs) > 0 {
		return qs[0].ID
	}
	return "answer"
}

// ixVars are the variables a flow's message can have, which go into ed.
func (u *UI) ixVars(gtx C, ed *widget.Editor) D {
	f := u.dialog.flow
	if f == nil || f.block(f.writing) == nil {
		return D{}
	}
	vars := f.vars(f.block(f.writing))
	for i, v := range vars {
		if u.btn("ix:var:" + itoa(i)).Clicked(gtx) {
			ed.Insert("{" + v + "}")
			u.requestFocus(ed)
		}
		vars[i] = "{" + v + "}"
	}
	return layout.Inset{Left: 24, Right: 24, Top: 8}.Layout(gtx, func(gtx C) D {
		return u.ixPillsBy(gtx, func(i int) string { return "ix:var:" + itoa(i) }, vars, -1, 11.5)
	})
}

// ixButtonClicks handles each button card's own controls: its kind, moving
// it, taking it out, and its list's sections and rows.
func (u *UI) ixButtonClicks(gtx C, prefix string, list *[]*ixButtonState, kinds []model.IxButtonKind) {
	for i := 0; i < len(*list); i++ {
		buttons := *list
		b := buttons[i]
		key := prefix + itoa(i) + ":"
		for j, k := range kinds {
			if u.btn(key+"k:"+itoa(j)).Clicked(gtx) && b.kind != k {
				b.kind = k
				if k == model.IxSingleSelect && len(b.sections) == 0 {
					b.sections = []*ixSectionState{newIxSection()}
				}
			}
		}
		for _, f := range model.IxFlows {
			if u.btn(key + "f:" + f.Name).Clicked(gtx) {
				b.flow.SetText(f.Name)
			}
		}
		if u.btn(key+"up").Clicked(gtx) && i > 0 {
			buttons[i-1], buttons[i] = buttons[i], buttons[i-1]
		}
		if u.btn(key+"down").Clicked(gtx) && i+1 < len(buttons) {
			buttons[i+1], buttons[i] = buttons[i], buttons[i+1]
		}
		if u.btn(key + "del").Clicked(gtx) {
			*list = append(buttons[:i], buttons[i+1:]...)
			i--
			continue
		}
		if u.btn(key+"addsec").Clicked(gtx) && len(b.sections) < model.IxMaxSections {
			b.sections = append(b.sections, newIxSection())
		}
		for s := 0; s < len(b.sections); s++ {
			sec := b.sections[s]
			sk := key + "s:" + itoa(s) + ":"
			if u.btn(sk+"del").Clicked(gtx) && len(b.sections) > 1 {
				b.sections = append(b.sections[:s], b.sections[s+1:]...)
				s--
				continue
			}
			if u.btn(sk + "addrow").Clicked(gtx) {
				sec.rows = append(sec.rows, newIxRow())
				u.requestFocus(&sec.rows[len(sec.rows)-1].title)
			}
			for r := 0; r < len(sec.rows); r++ {
				if u.btn(sk+"r:"+itoa(r)+":del").Clicked(gtx) && len(sec.rows) > 1 {
					sec.rows = append(sec.rows[:r], sec.rows[r+1:]...)
					r--
				}
			}
		}
	}
}

// ixFormRows are the form's rows, top to bottom.
func (u *UI) ixFormRows(ix *ixState, d *model.InteractiveDraft, problems []model.IxProblem) []layout.Widget {
	p := u.pal
	heading := func(s, aside string) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 20, Bottom: 6}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Flexed(1, u.label(16, s, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
					layout.Rigid(u.label(13, aside, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
				)
			})
		}
	}
	field := func(ed *widget.Editor, hint string) layout.Widget {
		return func(gtx C) D { return u.pollField(gtx, ed, hint) }
	}
	pills := func(prefix string, labels []string, on int) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Bottom: 4}.Layout(gtx, func(gtx C) D {
				return u.ixPills(gtx, prefix, labels, on)
			})
		}
	}
	limits := func(r model.IxReach) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D { return u.ixLimits(gtx, r) })
		}
	}
	types := make([]string, len(model.IxTypes))
	for i, t := range model.IxTypes {
		types[i] = t.Label()
	}
	rows := []layout.Widget{layout.Spacer{Height: 14}.Layout, pills("ix:type:", types, slices.Index(model.IxTypes[:], ix.typ))}
	if ix.typ == model.IxTypePayment {
		kinds := make([]string, len(model.IxPayKinds))
		for i, k := range model.IxPayKinds {
			kinds[i] = k.Label()
		}
		rows = append(rows, heading("Payment", ""), pills("ix:pk:", kinds, slices.Index(model.IxPayKinds, ix.pay.kind)), func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 4}.Layout(gtx, u.label(13, ixPayAbout(ix.pay.kind), p.TextSecondary, labelOpts{maxLines: 2}).Layout)
		})
	} else {
		reach := model.TypeReach(ix.typ)
		if ix.typ == model.IxTypeForm {
			reach = (&model.InteractiveDraft{Type: ix.typ}).Reach(u.ixGroup())
		}
		rows = append(rows, limits(reach))
	}
	switch {
	case ix.typ == model.IxTypeCarousel:
		return append(rows, u.ixCarouselRows(ix, problems, heading)...)
	case !ix.typ.Offered():
		// A flow saved before may still have one.
		return append(rows, func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 14, Bottom: 16}.Layout(gtx,
				u.label(14.5, "Messages like this one aren't made any more. Choose another type: what it says stays.", p.TextSecondary, labelOpts{maxLines: 4}).Layout)
		})
	}
	rows = append(rows, heading("Header", "optional"), func(gtx C) D {
		kinds := ixHeaders(ix.typ)
		labels := make([]string, len(kinds))
		on := 0
		for i, k := range kinds {
			labels[i] = k.Label()
			if k == ix.header {
				on = i
			}
		}
		return layout.Inset{Left: 24, Right: 24, Bottom: 4}.Layout(gtx, func(gtx C) D {
			return u.ixPills(gtx, "ix:hk:", labels, on)
		})
	})
	switch d.Header.Kind {
	case model.IxHeaderText:
		rows = append(rows, field(&ix.title, "Header text"))
	case model.IxHeaderLocation:
		rows = append(rows, field(&ix.title, "Place's name"), func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, &ix.lat, "Latitude, like -6.1754", false) }),
					layout.Rigid(layout.Spacer{Width: 12}.Layout),
					layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, &ix.lng, "Longitude, like 106.8272", false) }),
				)
			})
		}, limits(headerReach(d)))
	case model.IxHeaderImage, model.IxHeaderVideo, model.IxHeaderDocument:
		label := "Choose " + strings.ToLower(ix.header.Label()) + "…"
		if ix.file != "" {
			label = bot.Base(ix.file)
		}
		if ix.picking {
			label = "Choosing…"
		}
		rows = append(rows, func(gtx C) D {
			return u.formRow(gtx, "ix:file", label, iconW(icAttachLine(ix.header), 22, p.Green))
		})
	}
	rows = append(rows,
		heading("Body", ""),
		func(gtx C) D {
			return u.descBoxField(gtx, "ix:emoji:body", &ix.body, "Message text (*bold*, _italic_ work)")
		},
		func(gtx C) D { return u.ixVars(gtx, &ix.body) },
		heading("Footer", "optional"),
		field(&ix.footer, "Small grey text under the message"),
	)
	switch ix.typ {
	case model.IxTypeForm:
		return append(rows, u.ixAskRows(ix, d, problems, heading)...)
	case model.IxTypePayment:
		return append(rows, u.ixPayRows(ix, problems, heading)...)
	case model.IxTypeList:
		return append(rows, heading("List", ""), func(gtx C) D {
			return u.ixButtonCard(gtx, d, []*ixButtonState{ix.list}, 0, "ix:l:", nil, "button:", problems)
		}, layout.Spacer{Height: 16}.Layout)
	}
	aside := ""
	if ix.typ == model.IxTypeOffer {
		aside = "optional · "
		rows = append(rows, heading("Offer", ""),
			field(&ix.offer, "Offer's title, like 20% off"),
			field(&ix.offerCode, "Code to copy"),
			field(&ix.offerURL, "or a link to open, https://…"),
			layout.Spacer{Height: 10}.Layout,
			func(gtx C) D {
				labels := make([]string, len(ixOfferFor))
				for i, f := range ixOfferFor {
					labels[i] = f.label
				}
				return pills("ix:for:", labels, ix.offerFor)(gtx)
			})
	}
	if ixCopies(d) {
		on := 0
		if ix.forMac {
			on = 1
		}
		rows = append(rows, heading("Show the code on", ""), pills("ix:mac:", []string{"Phones & Web", "Phones & Mac"}, on))
	}
	rows = append(rows, heading("Buttons", aside+itoa(len(ix.buttons))+" / "+itoa(model.IxMaxButtons)))
	for i := range ix.buttons {
		rows = append(rows, func(gtx C) D {
			return u.ixButtonCard(gtx, d, ix.buttons, i, "ix:b:", model.IxButtonKinds, "button:", problems)
		})
	}
	if len(ix.buttons) < model.IxMaxButtons {
		rows = append(rows, func(gtx C) D { return u.formRow(gtx, "ix:add", "Add button", iconW(icAdd, 24, p.Green)) })
	}
	rows = append(rows, layout.Spacer{Height: 16}.Layout)
	return rows
}

// icAttachLine is a media header's icon.
func icAttachLine(k model.IxHeaderKind) *icon.Icon {
	switch k {
	case model.IxHeaderVideo:
		return icVideo
	case model.IxHeaderDocument:
		return icDocument
	}
	return icImage
}

// ixButtonCard is one button's card: its kind, its fields, and for a
// list its sections and rows.
func (u *UI) ixButtonCard(gtx C, d *model.InteractiveDraft, buttons []*ixButtonState, i int, prefix string, kinds []model.IxButtonKind, field string, problems []model.IxProblem) D {
	p := u.pal
	b := buttons[i]
	key := prefix + itoa(i) + ":"
	line := func(ed *widget.Editor, hint string) layout.FlexChild {
		return layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, ed, hint, false) })
	}
	idHint, rowHint := "Reply ID", "ID"
	if u.dialog.flow != nil {
		idHint, rowHint = "Reply ID (optional)", "ID (optional)"
	}
	gap := layout.Rigid(layout.Spacer{Width: 12}.Layout)
	pair := func(a, b layout.FlexChild) layout.Widget {
		return func(gtx C) D { return layout.Flex{}.Layout(gtx, a, gap, b) }
	}
	var parts []layout.Widget
	labels := make([]string, len(kinds))
	on := 0
	for j, k := range kinds {
		labels[j] = k.Label()
		if k == b.kind {
			on = j
		}
	}
	if len(kinds) > 0 { // a list message's button is always a list, and alone
		parts = append(parts, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(u.label(13, itoa(i+1), p.TextSecondary, labelOpts{weight: font.Medium}).Layout),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Flexed(1, func(gtx C) D { return u.ixPills(gtx, key+"k:", labels, on) }),
				layout.Rigid(func(gtx C) D { return u.ixUp(gtx, key+"up") }),
				layout.Rigid(func(gtx C) D {
					return u.iconButton(gtx, u.btn(key+"down"), icChevron, 30, 20, p.TextSecondary)
				}),
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn(key+"del"), icDelete, 30, 20, p.Danger) }),
			)
		})
	}
	switch b.kind {
	case model.IxSendLocation:
		parts = append(parts, func(gtx C) D { return u.pollLine(gtx, &b.label, "Button text (optional)", false) })
	case model.IxNative:
		var names []string
		on := -1
		for j, f := range model.IxFlows {
			names = append(names, f.Name)
			if f.Name == trimSpace(b.flow.Text()) {
				on = j
			}
		}
		parts = append(parts, func(gtx C) D { return u.pollLine(gtx, &b.flow, "Native flow name, like cta_catalog", false) },
			func(gtx C) D {
				return u.pollLine(gtx, &b.params, `Parameters as JSON, like {"display_text":"Open"}`, false)
			},
			layout.Spacer{Height: 8}.Layout,
			func(gtx C) D {
				return u.ixPillsBy(gtx, func(i int) string { return key + "f:" + names[i] }, names, on, 11.5)
			})
	case model.IxQuickReply:
		parts = append(parts, pair(line(&b.label, "Button text"), line(&b.id, idHint)))
	case model.IxURL:
		parts = append(parts, pair(line(&b.label, "Button text"), line(&b.url, "https://…")))
	case model.IxCopy:
		parts = append(parts, pair(line(&b.label, "Button text"), line(&b.code, "Code to copy")))
	case model.IxCall:
		parts = append(parts, pair(line(&b.label, "Button text"), line(&b.phone, "+62 812…")))
	case model.IxSingleSelect:
		parts = append(parts, func(gtx C) D { return u.pollLine(gtx, &b.label, "List button text, like Select", false) })
		for s, sec := range b.sections {
			sk := key + "s:" + itoa(s) + ":"
			parts = append(parts, func(gtx C) D {
				return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(iconW(icList, 18, p.Green)),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Flexed(1, func(gtx C) D {
							return u.pollLine(gtx, &sec.title, "Section "+itoa(s+1)+" title", false)
						}),
						layout.Rigid(func(gtx C) D {
							if len(b.sections) < 2 {
								return D{}
							}
							return u.iconButton(gtx, u.btn(sk+"del"), icClose, 28, 18, p.TextSecondary)
						}),
					)
				})
			})
			for r, row := range sec.rows {
				rk := sk + "r:" + itoa(r) + ":"
				parts = append(parts, func(gtx C) D {
					return layout.Inset{Left: 26}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(3, func(gtx C) D { return u.pollLine(gtx, &row.title, "Row title", false) }),
							gap,
							layout.Flexed(2, func(gtx C) D { return u.pollLine(gtx, &row.id, rowHint, false) }),
							gap,
							layout.Flexed(4, func(gtx C) D { return u.pollLine(gtx, &row.desc, "Description (optional)", false) }),
							layout.Rigid(func(gtx C) D {
								if len(sec.rows) < 2 {
									return layout.Spacer{Width: 28}.Layout(gtx)
								}
								return u.iconButton(gtx, u.btn(rk+"del"), icClose, 28, 18, p.TextSecondary)
							}),
						)
					})
				})
			}
			parts = append(parts, func(gtx C) D {
				return layout.Inset{Left: 26}.Layout(gtx, func(gtx C) D { return u.ixLink(gtx, sk+"addrow", "Add row") })
			})
		}
		parts = append(parts, func(gtx C) D { return u.ixLink(gtx, key+"addsec", "Add section") })
	}
	if len(kinds) > 0 {
		parts = append(parts, func(gtx C) D {
			return u.ixLimits(gtx, d.ButtonReach(ixButtons([]*ixButtonState{b})[0], u.ixGroup()))
		})
	}
	for _, pr := range problems {
		if pr.Field != field+itoa(i) {
			continue
		}
		parts = append(parts, u.ixProblem(pr))
		break
	}
	return u.ixCard(gtx, parts)
}

// ixPills are choices, labels[on] picked, as many to a row as fit; a click
// on pill i is u.btn(prefix+itoa(i)).
func (u *UI) ixPills(gtx C, prefix string, labels []string, on int) D {
	return u.ixPillsBy(gtx, func(i int) string { return prefix + itoa(i) }, labels, on, 13.5)
}

func (u *UI) ixPillsBy(gtx C, key func(i int) string, labels []string, on int, size unit.Sp) D {
	p := u.pal
	w, gap := gtx.Constraints.Max.X, gtx.Dp(6)
	h, pad := gtx.Dp(unit.Dp(size)+16), gtx.Dp(12)
	gtx.Constraints.Min = image.Point{}
	x, y := 0, 0
	for i, l := range labels {
		c := u.btn(key(i))
		bg, fg := mix(p.Dialog, p.Hover, 1), p.TextSecondary
		if i == on {
			bg, fg = mix(p.Dialog, p.Green, 0.22), p.Green
		}
		lb := record(gtx, u.label(size, l, fg, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		sz := image.Pt(lb.size.X+2*pad, h)
		if x > 0 && x+sz.X > w {
			x, y = 0, y+h+gap
		}
		t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		clickable(gtx, c, func(gtx C) D {
			fillRRect(gtx, image.Rectangle{Max: sz}, sz.Y/2, mix(bg, p.Text, 0.06*u.hover(gtx, c)))
			lb.at(gtx, pad, (sz.Y-lb.size.Y)/2)
			return D{Size: sz}
		})
		t.Pop()
		x += sz.X + gap
	}
	return D{Size: image.Pt(w, y+h)}
}

// ixGroup reports whether the message goes to a group, which some buttons
// show differently in.
func (u *UI) ixGroup() bool { return u.selected != nil && u.selected.IsGroup }

// headerReach is which apps show the draft's header, without its buttons.
func headerReach(d *model.InteractiveDraft) model.IxReach {
	return (&model.InteractiveDraft{Header: d.Header}).Reach(false)
}

// ixLimits says which apps don't show something, or nothing when all do.
func (u *UI) ixLimits(gtx C, r model.IxReach) D {
	if r.Full() && len(r.Notes) == 0 {
		return D{}
	}
	var children []layout.FlexChild
	for _, n := range r.Notes {
		children = append(children, layout.Rigid(func(gtx C) D { return u.ixWarning(gtx, n) }))
	}
	return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

// ixWarning is a line about what an app doesn't show.
func (u *UI) ixWarning(gtx C, text string) D {
	p := u.pal
	return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return layout.Inset{Top: 1}.Layout(gtx, iconW(icInfo, 15, p.AdminBadge)) }),
			layout.Rigid(layout.Spacer{Width: 7}.Layout),
			layout.Flexed(1, u.label(12.5, text, p.TextSecondary, labelOpts{maxLines: 5}).Layout),
		)
	})
}

// ixReach is Who can see it: each WhatsApp app with whether it shows the
// message, and why some don't.
func (u *UI) ixReach(gtx C, r model.IxReach) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	title := "Shows on every WhatsApp app"
	switch {
	case r.Full():
	case r.Worst() == model.IxUnsure:
		title = "May not show on every WhatsApp app"
	default:
		title = "Doesn't show on every WhatsApp app"
	}
	app := func(gtx C, a model.IxApp) D {
		ic, col, what := icTick, p.Green, "Shows"
		switch r.Apps[a] {
		case model.IxHidden:
			ic, col, what = icClose, p.Danger, "Hidden"
		case model.IxDegraded:
			ic, col, what = icInfo, p.AdminBadge, "Only partly"
		case model.IxUnsure:
			ic, col, what = icHelp, p.TextSecondary, "Not sure"
		}
		return layout.Inset{Top: 3}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(iconW(ic, 16, col)),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Flexed(1, u.label(13, a.Label(), p.Text, labelOpts{maxLines: 1}).Layout),
				layout.Rigid(u.label(13, what, col, labelOpts{maxLines: 1}).Layout),
			)
		})
	}
	children := []layout.FlexChild{
		layout.Rigid(u.label(14, title, p.Text, labelOpts{weight: font.Medium}).Layout),
		layout.Rigid(layout.Spacer{Height: 4}.Layout),
	}
	for a := range r.Apps {
		children = append(children, layout.Rigid(func(gtx C) D { return app(gtx, model.IxApp(a)) }))
	}
	children = append(children, layout.Rigid(func(gtx C) D { return u.ixLimits(gtx, r) }))
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Left: 20, Right: 20, Top: 12, Bottom: 10}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := m.Stop()
	fillRect(gtx, image.Rectangle{Max: dims.Size}, p.Dialog)
	fillRect(gtx, image.Rect(0, 0, dims.Size.X, max(1, gtx.Dp(1))), p.Divider)
	call.Add(gtx.Ops)
	return dims
}

// ixLink is a small green "+ text" button.
func (u *UI) ixLink(gtx C, key, text string) D {
	p := u.pal
	c := u.btn(key)
	return layout.Inset{Top: 6, Bottom: 2}.Layout(gtx, func(gtx C) D {
		return clickable(gtx, c, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(iconW(icAdd, 18, p.Green)),
				layout.Rigid(layout.Spacer{Width: 4}.Layout),
				layout.Rigid(u.label(13.5, text, mix(p.Green, p.Text, 0.15*u.hover(gtx, c)), labelOpts{weight: font.Medium}).Layout),
			)
		})
	})
}

// ixPreview is the message on the chat's wallpaper as the recipient will
// see it, and what is still wrong with it.
func (u *UI) ixPreview(gtx C, ix *ixState, d *model.InteractiveDraft, problems []model.IxProblem) D {
	c := u.selected
	if c == nil {
		c = &model.Chat{ID: "preview"}
	}
	size := gtx.Constraints.Max
	wgtx := gtx
	wgtx.Constraints = layout.Exact(size)
	u.layoutWallpaper(wgtx)
	gtx.Constraints.Min = image.Point{}
	// Who can see it stays in sight at the bottom, the preview scrolling
	// over it.
	who := d.Reach(u.ixGroup())
	if d.Type == model.IxTypeForm {
		who.Notes = nil // they're under the types, and the form wants the room
	}
	var notes []string // why, scrolling with the preview when there's no room
	reach := record(gtx, func(gtx C) D { return u.ixReach(gtx, who) })
	if reach.size.Y > size.Y*3/5 {
		who, notes = model.IxReach{Apps: who.Apps}, who.Notes
		reach = record(gtx, func(gtx C) D { return u.ixReach(gtx, who) })
	}
	reach.at(gtx, 0, size.Y-reach.size.Y)
	pgtx := gtx
	pgtx.Constraints = layout.Exact(image.Pt(size.X, max(0, size.Y-reach.size.Y)))
	defer clip.Rect{Max: pgtx.Constraints.Max}.Push(gtx.Ops).Pop()
	u.scrollList(pgtx, &ix.side, 1, func(gtx C, _ int) D { return u.ixPreviewBody(gtx, ix, c, d, problems, notes) })
	return D{Size: size}
}

// ixPreviewBody is what scrolls in the preview.
func (u *UI) ixPreviewBody(gtx C, ix *ixState, c *model.Chat, d *model.InteractiveDraft, problems []model.IxProblem, notes []string) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	gtx.Constraints.Min = image.Point{}
	var m *model.Message
	var cards []*model.Message
	if d.Type == model.IxTypeCarousel {
		m, cards = d.CarouselPreview("ixpreview")
		for i, cm := range cards {
			cm.ID = model.CardID("ixpreview"+itoa(ix.cards[i].pic), i)
		}
	} else {
		// The picture shown is cached by the message's ID.
		m = d.Preview("ixpreview"+itoa(ix.pic), u.now())
	}
	m.ChatID = c.ID
	m.Time = u.now()
	m.Receipt = model.Read
	if trimSpace(d.Body) == "" && m.Media == model.MediaNone && !strings.Contains(m.Text, "*") {
		m.Text = "Your message's text shows here."
	}
	pad := gtx.Dp(20)
	maxW := min(w-2*pad, gtx.Dp(380))
	bgtx := gtx.Disabled()
	bgtx.Constraints = layout.Constraints{Max: image.Pt(maxW, gtx.Dp(3000))}
	bub := record(bgtx, func(gtx C) D { return u.layoutBubble(gtx, c, m, true, maxW) })
	cap := record(gtx, func(gtx C) D {
		return layout.Inset{Left: unit.Dp(20), Top: unit.Dp(14)}.Layout(gtx,
			u.label(13, "PREVIEW", p.TextSecondary, labelOpts{weight: font.Medium}).Layout)
	})
	cap.at(gtx, 0, 0)
	y := cap.size.Y + gtx.Dp(12)
	bub.at(gtx, w-pad-bub.size.X, y)
	y += bub.size.Y + gtx.Dp(16)
	if len(cards) > 0 {
		y = u.carouselRow(gtx, "ix:", &ix.at, c, cards, gtx.Dp(20), y, w, false) + gtx.Dp(16)
	}
	if d.Type == model.IxTypeForm {
		// The form as its button opens it, which can be clicked through.
		f := &ix.ask.fill
		f.set(&d.Form)
		sheet := record(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = min(w-2*pad, gtx.Dp(360))
			sz, sent, closed := u.formSheet(gtx, "ix:form:", f)
			if sent || closed {
				f.step = 0
			}
			return sz
		})
		sheet.at(gtx, (w-sheet.size.X)/2, y)
		y += sheet.size.Y + gtx.Dp(16)
	}
	var listRows []model.ListRow
	for _, b := range m.Buttons {
		if b.Kind == model.ButtonList {
			for _, s := range b.Sections {
				listRows = append(listRows, s.Rows...)
			}
		}
	}
	if len(listRows) > 0 {
		note := record(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = w - 2*pad
			return u.ixNote(gtx, icList, p.TextSecondary, "The list opens with "+itoa(len(listRows))+" row"+plural(len(listRows))+".")
		})
		note.at(gtx, pad, y)
		y += note.size.Y
	}
	for _, pr := range problems {
		ic, col := icInfo, p.TextSecondary
		if pr.Blocking {
			ic, col = icUnsupported, p.Danger
		}
		note := record(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = w - 2*pad
			return u.ixNote(gtx, ic, col, pr.Text)
		})
		note.at(gtx, pad, y)
		y += note.size.Y
	}
	for _, n := range notes {
		note := record(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = w - 2*pad
			return u.ixNote(gtx, icInfo, p.TextSecondary, n)
		})
		note.at(gtx, pad, y)
		y += note.size.Y
	}
	return D{Size: image.Pt(w, y+gtx.Dp(12))}
}

// ixNote is a line under the preview, on a panel so it reads on the
// wallpaper.
func (u *UI) ixNote(gtx C, ic *icon.Icon, col color.NRGBA, text string) D {
	p := u.pal
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Left: 10, Right: 12, Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(iconW(ic, 16, col)),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Flexed(1, u.label(13, text, col, labelOpts{maxLines: 5}).Layout),
		)
	})
	call := m.Stop()
	fillRRect(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(8), faded(p.Dialog, 0.92))
	call.Add(gtx.Ops)
	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D { return dims })
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// ixDemo fills the builder with an example, for screenshots.
func (u *UI) ixDemo() {
	ix := &u.dialog.ix
	ix.header = model.IxHeaderText
	ix.title.SetText("Pesanan #1024 siap")
	ix.body.SetText("Halo Rey! Pesananmu sudah *siap diambil* di Toko Rey.\nPilih jam ambil atau lacak paketnya di bawah.")
	ix.footer.SetText("Toko Rey · balas STOP untuk berhenti")
	set := func(b *ixButtonState, label, v string) *ixButtonState {
		b.label.SetText(label)
		switch b.kind {
		case model.IxQuickReply:
			b.id.SetText(v)
		case model.IxURL:
			b.url.SetText(v)
		case model.IxCopy:
			b.code.SetText(v)
		case model.IxCall:
			b.phone.SetText(v)
		}
		return b
	}
	list := newIxButton(model.IxSingleSelect)
	list.label.SetText("Pilih jam ambil")
	list.sections[0].title.SetText("Hari ini")
	list.sections[0].rows[0].title.SetText("15:00")
	list.sections[0].rows[0].id.SetText("t15")
	r := newIxRow()
	r.title.SetText("17:00")
	r.id.SetText("t17")
	r.desc.SetText("Biasanya ramai")
	list.sections[0].rows = append(list.sections[0].rows, r)
	ix.buttons = []*ixButtonState{
		set(newIxButton(model.IxQuickReply), "Ambil sekarang", "pickup"),
		set(newIxButton(model.IxURL), "Lacak paket", "https://example.com/t/1024"),
		set(newIxButton(model.IxCopy), "Salin voucher", "HEMAT10"),
		set(newIxButton(model.IxCall), "Telepon toko", "+62 812 0000 0000"),
		list,
	}
}

// ixDemoType fills the builder with an example of another type, for
// screenshots.
func (u *UI) ixDemoType(name string) {
	ix := &u.dialog.ix
	ix.body.SetText("Pilih menu hari ini 🍜")
	switch name {
	case "interactivelist":
		ix.typ = model.IxTypeList
		ix.list.label.SetText("Lihat menu")
		ix.list.sections[0].title.SetText("Makanan")
		ix.list.sections[0].rows[0].title.SetText("Nasi goreng")
		ix.list.sections[0].rows[0].id.SetText("nasgor")
	case "interactiveoffer":
		ix.typ = model.IxTypeOffer
		ix.buttons = nil
		ix.header = model.IxHeaderText
		ix.title.SetText("Promo akhir tahun")
		ix.footer.SetText("Toko Rey")
		ix.offer.SetText("Diskon 20%")
		ix.offerCode.SetText("HEMAT20")
		ix.offerFor = 2
	case "interactiveform", "interactivesteps":
		if name == "interactivesteps" {
			ix.form.Position = layout.Position{First: 9, BeforeEnd: true}
		}
		ix.typ = model.IxTypeForm
		ix.body.SetText("Mau pesan apa hari ini? Isi formulirnya ya 🍜")
		ix.ask.load(&model.IxForm{Button: "Pesan sekarang", Steps: []model.IxStep{
			{Kind: model.IxStepPills, Label: "Mau makan apa?", Options: []model.IxOption{
				{Title: "Nasi goreng", Default: true, Follow: []model.IxStep{{Label: "Seberapa pedas?", Options: []model.IxOption{{Title: "Tidak pedas"}, {Title: "Sedang", Default: true}, {Title: "Pedas"}}}}},
				{Title: "Mi ayam"}, {Title: "Soto"}}},
			{Label: "Tambahan", Multiple: true, Custom: true, Options: []model.IxOption{{Title: "Kerupuk"}, {Title: "Telur"}}},
			{Kind: model.IxStepText, Label: "Data kamu", Button: "Kirim pesanan", Fields: []model.IxField{{Label: "Nama", Required: true}, {Label: "Alamat", Required: true}}},
		}})
	case "interactivepayment", "interactiveways", "interactivepix", "interactiverequest", "interactiveupdate", "interactivereminder":
		ix.typ = model.IxTypePayment
		ix.body.SetText("Terima kasih sudah pesan! Ini rinciannya.")
		switch name {
		case "interactivepayment", "interactiveways":
			if name == "interactiveways" {
				ix.form.Position = layout.Position{First: 12, BeforeEnd: true}
			}
			ix.pay.load(&model.IxPayment{Ref: "REY-1042", Currency: "IDR", Items: []model.IxItem{{Name: "Nasi goreng", Price: "25.000", Count: "2"}, {Name: "Es teh", Price: "5.000"}},
				Shipping: "10.000", Methods: []model.IxMethod{{Kind: model.IxPayAccount, Bank: "BCA", Name: "Toko Rey", Number: "0123456789", Account: "bank_account", NumberKind: "account_number"},
					{URL: "https://example.com/pay/1042"}}})
		case "interactivepix":
			ix.pay.load(&model.IxPayment{Kind: model.IxPayPix, Methods: []model.IxMethod{{Kind: model.IxPayPixKey, Name: "Loja Azul", Key: "pix@example.com"}}})
		case "interactiverequest":
			ix.pay.load(&model.IxPayment{Kind: model.IxPayRequest, Button: "Bayar sekarang", Total: "65.000", Currency: "IDR", Methods: []model.IxMethod{{URL: "https://example.com/pay/1042"}}})
		case "interactiveupdate":
			ix.pay.load(&model.IxPayment{Kind: model.IxPayUpdate, Ref: "REY-1042", Status: "out_for_delivery", Paid: "captured"})
		default:
			ix.pay.load(&model.IxPayment{Kind: model.IxPayReminder, Button: "Bayar", URL: "https://example.com/pay/1042", Title: "Pesanan 1042", Total: "Rp 65.000", Due: "15 Januari"})
		}
	case "interactiveflow":
		b := newIxButton(model.IxNative)
		b.flow.SetText("cta_catalog")
		b.params.SetText(`{"business_phone_number":"628120000000"}`)
		ix.buttons = []*ixButtonState{b}
	}
}

// ixDemoMedia gives the example a media header, for screenshots: an
// image from $IX_DEMO_IMAGE, a video, or a document.
func (u *UI) ixDemoMedia(name string) {
	ix := &u.dialog.ix
	ix.title.SetText("")
	switch name {
	case "interactiveimage":
		ix.header, ix.file = model.IxHeaderImage, os.Getenv("IX_DEMO_IMAGE")
		ix.thumb = smallJPEG(ix.file, 480)
	case "interactivevideo":
		ix.header, ix.file = model.IxHeaderVideo, "/home/rey/Videos/promo.mp4"
		ix.thumb = smallJPEG(os.Getenv("IX_DEMO_IMAGE"), 480)
	default:
		ix.header, ix.file = model.IxHeaderDocument, "/home/rey/Documents/Invoice-1024.pdf"
	}
}

// ixCardClicks handles the carousel's cards: adding, moving and taking
// them out, their header, file and buttons.
func (u *UI) ixCardClicks(gtx C, ix *ixState) {
	if ix.typ != model.IxTypeCarousel {
		return
	}
	if u.btn("ix:addcard").Clicked(gtx) && len(ix.cards) < model.IxMaxCards {
		c := newIxCard()
		if len(ix.cards) > 0 {
			// The same buttons as the first card, as carousels have.
			c.buttons = nil
			for _, b := range ix.cards[0].buttons {
				c.buttons = append(c.buttons, newIxButton(b.kind))
			}
		}
		ix.cards = append(ix.cards, c)
		ix.at.show(len(ix.cards) - 1)
	}
	for i := 0; i < len(ix.cards); i++ {
		c := ix.cards[i]
		key := "ix:c:" + itoa(i) + ":"
		for j, k := range []model.IxHeaderKind{model.IxHeaderImage, model.IxHeaderVideo} {
			if u.btn(key+"hk:"+itoa(j)).Clicked(gtx) && c.header != k {
				c.header, c.file, c.thumb, c.want = k, "", nil, 0
			}
		}
		if u.btn(key+"file").Clicked(gtx) && u.dialog.isOpen() {
			u.pickHeaderFile(c, c.header)
			ix.at.show(i)
		}
		if u.btn(key+"left").Clicked(gtx) && i > 0 {
			ix.cards[i-1], ix.cards[i] = ix.cards[i], ix.cards[i-1]
		}
		if u.btn(key+"right").Clicked(gtx) && i+1 < len(ix.cards) {
			ix.cards[i+1], ix.cards[i] = ix.cards[i], ix.cards[i+1]
		}
		if u.btn(key + "del").Clicked(gtx) {
			ix.cards = append(ix.cards[:i], ix.cards[i+1:]...)
			i--
			continue
		}
		if u.btn(key+"addbtn").Clicked(gtx) && len(c.buttons) < model.IxMaxCardButtons {
			c.buttons = append(c.buttons, newIxButton(model.IxURL))
		}
		u.ixButtonClicks(gtx, key+"b:", &c.buttons, ixCardKinds)
	}
}

// ixCarouselRows are the form's rows for a carousel: its text, then a
// block for each card.
func (u *UI) ixCarouselRows(ix *ixState, problems []model.IxProblem, heading func(s, aside string) layout.Widget) []layout.Widget {
	p := u.pal
	rows := []layout.Widget{
		heading("Body", ""),
		func(gtx C) D {
			return u.descBoxField(gtx, "ix:emoji:body", &ix.body, "Text over the cards (*bold*, _italic_ work)")
		},
		func(gtx C) D { return u.ixVars(gtx, &ix.body) },
		heading("Cards", itoa(len(ix.cards))+" / "+itoa(model.IxMaxCards)),
	}
	for i := range ix.cards {
		rows = append(rows, func(gtx C) D { return u.ixCardBlock(gtx, ix, i, problems) })
	}
	if len(ix.cards) < model.IxMaxCards {
		rows = append(rows, func(gtx C) D { return u.formRow(gtx, "ix:addcard", "Add card", iconW(icAdd, 24, p.Green)) })
	}
	return append(rows, layout.Spacer{Height: 16}.Layout)
}

// ixCardBlock is one card's part of the form: its header, its text and
// footer, and its buttons.
func (u *UI) ixCardBlock(gtx C, ix *ixState, i int, problems []model.IxProblem) D {
	p := u.pal
	c := ix.cards[i]
	key := "ix:c:" + itoa(i) + ":"
	on := 0
	if c.header == model.IxHeaderVideo {
		on = 1
	}
	file := "Choose " + strings.ToLower(c.header.Label()) + "…"
	if c.file != "" {
		file = bot.Base(c.file)
	}
	parts := []layout.Widget{
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(u.label(15, "Card "+itoa(i+1), p.Text, labelOpts{weight: font.Medium}).Layout),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Flexed(1, func(gtx C) D { return u.ixPills(gtx, key+"hk:", []string{"Image", "Video"}, on) }),
				layout.Rigid(func(gtx C) D {
					// The chevron turned a quarter: left, then right.
					sz := gtx.Dp(30)
					ctr := f32.Pt(float32(sz)/2, float32(sz)/2)
					defer op.Affine(f32.Affine2D{}.Rotate(ctr, math.Pi/2)).Push(gtx.Ops).Pop()
					return u.iconButton(gtx, u.btn(key+"left"), icChevron, 30, 20, p.TextSecondary)
				}),
				layout.Rigid(func(gtx C) D {
					sz := gtx.Dp(30)
					ctr := f32.Pt(float32(sz)/2, float32(sz)/2)
					defer op.Affine(f32.Affine2D{}.Rotate(ctr, -math.Pi/2)).Push(gtx.Ops).Pop()
					return u.iconButton(gtx, u.btn(key+"right"), icChevron, 30, 20, p.TextSecondary)
				}),
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn(key+"del"), icDelete, 30, 20, p.Danger) }),
			)
		},
		func(gtx C) D {
			c2 := u.btn(key + "file")
			return layout.Inset{Top: 6, Bottom: 2}.Layout(gtx, func(gtx C) D {
				return clickable(gtx, c2, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(iconW(icAttachLine(c.header), 20, p.Green)),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Flexed(1, u.label(14.5, file, mix(p.Text, p.Green, 0.3*u.hover(gtx, c2)), labelOpts{maxLines: 1}).Layout),
					)
				})
			})
		},
		func(gtx C) D { return u.pollLine(gtx, &c.body, "Card text", false) },
		func(gtx C) D { return u.pollLine(gtx, &c.footer, "Footer (optional)", false) },
	}
	for j := range c.buttons {
		parts = append(parts, func(gtx C) D {
			return layout.Inset{Left: -16, Right: -16}.Layout(gtx, func(gtx C) D {
				return u.ixButtonCard(gtx, &model.InteractiveDraft{Type: model.IxTypeCarousel}, c.buttons, j, key+"b:", ixCardKinds, "card:"+itoa(i)+":button:", problems)
			})
		})
	}
	if len(c.buttons) < model.IxMaxCardButtons {
		parts = append(parts, func(gtx C) D { return u.ixLink(gtx, key+"addbtn", "Add button") })
	}
	for _, pr := range problems {
		if pr.Field != "card:"+itoa(i) {
			continue
		}
		col := p.Danger
		if !pr.Blocking {
			col = p.TextSecondary
		}
		parts = append(parts, func(gtx C) D {
			return layout.Inset{Top: 4}.Layout(gtx, u.label(13, pr.Text, col, labelOpts{maxLines: 2}).Layout)
		})
		break
	}
	return layout.Inset{Left: 16, Right: 16, Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		m := op.Record(gtx.Ops)
		dims := layout.UniformInset(14).Layout(gtx, func(gtx C) D {
			children := make([]layout.FlexChild, len(parts))
			for j, w := range parts {
				children[j] = layout.Rigid(w)
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
		call := m.Stop()
		r := image.Rectangle{Max: dims.Size}
		fillRRect(gtx, r, gtx.Dp(12), mix(p.Dialog, p.Hover, 0.35))
		if i == ix.at.first {
			// The card the preview starts at.
			fillRect(gtx, image.Rect(0, gtx.Dp(12), gtx.Dp(3), dims.Size.Y-gtx.Dp(12)), p.Green)
		}
		call.Add(gtx.Ops)
		return dims
	})
}

// ixDemoCarousel fills the builder with an example carousel, for
// screenshots, its pictures card1.png… from $IX_DEMO_DIR.
func (u *UI) ixDemoCarousel() {
	ix := &u.dialog.ix
	ix.typ = model.IxTypeCarousel
	ix.body.SetText("Paket internet *Desember* 🎉 geser untuk lihat semua pilihan:")
	plans := []struct{ name, text, price string }{
		{"Hemat", "10 GB · 30 hari", "Rp25.000"},
		{"Santai", "25 GB · 30 hari", "Rp50.000"},
		{"Sultan", "Unlimited · 30 hari", "Rp120.000"},
	}
	ix.cards = nil
	for i, pl := range plans {
		c := newIxCard()
		c.file = filepath.Join(os.Getenv("IX_DEMO_DIR"), "card"+itoa(i+1)+".png")
		c.thumb = smallJPEG(c.file, 480)
		c.body.SetText("*" + pl.name + "*\n" + pl.text)
		c.footer.SetText(pl.price)
		c.buttons[0].label.SetText("Pilih " + pl.name)
		c.buttons[0].id.SetText("plan_" + strings.ToLower(pl.name))
		link := newIxButton(model.IxURL)
		link.label.SetText("Detail")
		link.url.SetText("https://example.com/paket/" + strings.ToLower(pl.name))
		c.buttons = append(c.buttons, link)
		ix.cards = append(ix.cards, c)
	}
}
