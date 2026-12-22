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

	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// The attach menu's Interactive message: a builder for the messages bots
// and businesses send: buttons of any native flow, a list, a carousel, an
// offer, a location request or a template (model.IxTypes). The form is on
// the left and, on the right, the message as the chat's own bubble draws
// it (model.InteractiveDraft.Preview), with what is still wrong under it.
// Few of them show on every WhatsApp app: what doesn't says so where it's
// chosen (ixLimits), and Who can see it sums the message up (ixReach).

// ixState is the message being built.
type ixState struct {
	header          model.IxHeaderKind
	title, subtitle widget.Editor
	file            string // a media header's file
	thumb           []byte // its picture, for the preview
	picking         bool
	picked          chan ixPicked
	body, footer    widget.Editor
	buttons         []*ixButtonState
	form, side      widget.List // the form, and the preview beside it
	typ             model.IxType
	cards           []*ixCardState // a carousel's
	page            int            // the first of them the preview shows
	lat, lng        widget.Editor  // a location header's
	list            *ixButtonState // a list message's button
	// An offer's title, code and link, and how long it lasts (ixOfferFor).
	offer, offerCode, offerURL widget.Editor
	offerFor                   int
	forMac                     bool // InteractiveDraft.CopyForMac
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

// ixKinds are the buttons a type of message can have.
func ixKinds(t model.IxType) []model.IxButtonKind {
	if t == model.IxTypeTemplate {
		return []model.IxButtonKind{model.IxQuickReply, model.IxURL, model.IxCall}
	}
	return model.IxButtonKinds
}

// ixCardState is one of a carousel's cards.
type ixCardState struct {
	header       model.IxHeaderKind
	file         string
	thumb        []byte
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
	card  int // -1 for the message's own header
	path  string
	thumb []byte
}

type ixButtonState struct {
	kind                        model.IxButtonKind
	label, id, url, code, phone widget.Editor
	flow, params                widget.Editor // another native flow's name and JSON
	sections                    []*ixSectionState
}

type ixSectionState struct {
	title widget.Editor
	rows  []*ixRowState
}

type ixRowState struct {
	id, title, desc widget.Editor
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
	ix.form.Axis = layout.Vertical
	ix.header = model.IxHeaderNone
	ix.side.Axis = layout.Vertical
	oneLine(&ix.title, &ix.subtitle, &ix.footer, &ix.lat, &ix.lng, &ix.offer, &ix.offerCode, &ix.offerURL)
	ix.list = newIxButton(model.IxSingleSelect)
	ix.buttons = []*ixButtonState{newIxButton(model.IxQuickReply)}
	u.requestFocus(&ix.body)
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
		return slices.ContainsFunc(d.Buttons, func(b model.IxButton) bool { return b.Kind == model.IxCopy })
	}
	return false
}

// ixButtons are the form's buttons as the draft's.
func ixButtons(buttons []*ixButtonState) []model.IxButton {
	var out []model.IxButton
	for _, b := range buttons {
		db := model.IxButton{Kind: b.kind, Label: b.label.Text(), ID: b.id.Text(), URL: b.url.Text(),
			Code: b.code.Text(), Phone: b.phone.Text(), Flow: b.flow.Text(), Params: b.params.Text()}
		for _, s := range b.sections {
			sec := model.ListSection{Title: s.title.Text()}
			for _, r := range s.rows {
				sec.Rows = append(sec.Rows, model.ListRow{ID: r.id.Text(), Title: r.title.Text(), Description: r.desc.Text()})
			}
			db.Sections = append(db.Sections, sec)
		}
		out = append(out, db)
	}
	return out
}

// pickHeaderFile opens the system's file dialog for a media header.
func (u *UI) pickHeaderFile(card int, kind model.IxHeaderKind) {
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
	out, notify, img := ix.picked, u.images.invalidate, kind == model.IxHeaderImage
	go func() {
		paths, err := openFiles("Choose the header's file", false, filters...)
		r := ixPicked{card: card}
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
	select {
	case r := <-ix.picked:
		ix.picking = false
		switch {
		case r.path == "":
		case r.card < 0:
			ix.file, ix.thumb = r.path, r.thumb
		case r.card < len(ix.cards):
			ix.cards[r.card].file, ix.cards[r.card].thumb = r.path, r.thumb
		}
	default:
	}
	if u.btn("ix:close").Clicked(gtx) {
		u.closeDialog()
	}
	for i, k := range model.IxHeaderKinds {
		if u.btn("ix:hk:"+itoa(i)).Clicked(gtx) && ix.header != k {
			ix.header, ix.file, ix.thumb = k, "", nil
		}
	}
	for i, t := range model.IxTypes {
		if u.btn("ix:type:"+itoa(i)).Clicked(gtx) && ix.typ != t {
			ix.typ = t
			if t == model.IxTypeCarousel && len(ix.cards) == 0 {
				ix.cards = []*ixCardState{newIxCard(), newIxCard()}
			}
			if kinds := ixKinds(t); t == model.IxTypeTemplate {
				for _, b := range ix.buttons {
					if !slices.Contains(kinds, b.kind) {
						b.kind = kinds[0]
					}
				}
			}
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
		u.pickHeaderFile(-1, ix.header)
	}
	if u.btn("ix:add").Clicked(gtx) && len(ix.buttons) < model.IxMaxButtons {
		ix.buttons = append(ix.buttons, newIxButton(model.IxQuickReply))
		u.requestFocus(&ix.buttons[len(ix.buttons)-1].label)
	}
	u.ixButtonClicks(gtx, "ix:b:", &ix.buttons, ixKinds(ix.typ))
	list := []*ixButtonState{ix.list}
	u.ixButtonClicks(gtx, "ix:l:", &list, nil)
	u.ixCardClicks(gtx, ix)
	if u.btn("ix:pprev").Clicked(gtx) {
		ix.page = max(ix.page-1, 0)
	}
	if u.btn("ix:pnext").Clicked(gtx) {
		ix.page = min(ix.page+1, max(len(ix.cards)-1, 0))
	}
	draft := ix.draft()
	problems := draft.Problems()
	ready := draft.Ready()
	if u.btn("ix:send").Clicked(gtx) && open {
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
		layout.Rigid(func(gtx C) D { return u.formSendGrey(gtx, "ix:send", ready) }),
	)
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
	rows := []layout.Widget{layout.Spacer{Height: 14}.Layout, pills("ix:type:", types, int(ix.typ)), limits(model.TypeReach(ix.typ))}
	switch ix.typ {
	case model.IxTypeCarousel:
		return append(rows, u.ixCarouselRows(ix, problems, heading)...)
	case model.IxTypeLocation:
		return append(rows, func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 14, Bottom: 16}.Layout(gtx,
				u.label(14.5, "Asks the chat for a location, with a button to send it. WhatsApp words the message itself, so there is nothing to write.", p.TextSecondary, labelOpts{maxLines: 4}).Layout)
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
			label = filepath.Base(ix.file)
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
		heading("Footer", "optional"),
		field(&ix.footer, "Small grey text under the message"),
	)
	if ix.typ == model.IxTypeList {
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
			return u.ixButtonCard(gtx, d, ix.buttons, i, "ix:b:", ixKinds(ix.typ), "button:", problems)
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
				layout.Rigid(func(gtx C) D {
					// The chevron turned over points up.
					sz := gtx.Dp(30)
					c := f32.Pt(float32(sz)/2, float32(sz)/2)
					defer op.Affine(f32.Affine2D{}.Rotate(c, math.Pi)).Push(gtx.Ops).Pop()
					return u.iconButton(gtx, u.btn(key+"up"), icChevron, 30, 20, p.TextSecondary)
				}),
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
		parts = append(parts, pair(line(&b.label, "Button text"), line(&b.id, "Reply ID")))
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
							layout.Flexed(2, func(gtx C) D { return u.pollLine(gtx, &row.id, "ID", false) }),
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
	} else {
		m = d.Preview("ixpreview", u.now())
	}
	m.ChatID = c.ID
	m.Time = u.now()
	m.Receipt = model.Read
	if trimSpace(d.Body) == "" && !m.LocationRequest && m.Media == model.MediaNone && !strings.Contains(m.Text, "*") {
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
		y = u.carouselRow(gtx, "ix:", &ix.page, c, cards, gtx.Dp(20), y, w, false, model.Read) + gtx.Dp(12)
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
	case "interactivelocation":
		ix.typ = model.IxTypeLocation
	case "interactivetemplate":
		ix.typ = model.IxTypeTemplate
		ix.buttons[0].label.SetText("Pesan")
		ix.buttons[0].id.SetText("order")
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
		ix.page = len(ix.cards) - 1
	}
	for i := 0; i < len(ix.cards); i++ {
		c := ix.cards[i]
		key := "ix:c:" + itoa(i) + ":"
		for j, k := range []model.IxHeaderKind{model.IxHeaderImage, model.IxHeaderVideo} {
			if u.btn(key+"hk:"+itoa(j)).Clicked(gtx) && c.header != k {
				c.header, c.file, c.thumb = k, "", nil
			}
		}
		if u.btn(key+"file").Clicked(gtx) && u.dialog.isOpen() {
			u.pickHeaderFile(i, c.header)
			ix.page = i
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
	ix.page = min(max(ix.page, 0), max(len(ix.cards)-1, 0))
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
		file = filepath.Base(c.file)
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
		if i == ix.page {
			// The card the preview starts at.
			fillRect(gtx, image.Rect(0, gtx.Dp(12), gtx.Dp(3), dims.Size.Y-gtx.Dp(12)), p.Green)
		}
		call.Add(gtx.Ops)
		return dims
	})
}

// carouselRow draws a carousel's cards in a row from y, pad from the left,
// the card at page first and the next one peeking in, with arrows (their
// keys after prefix) to page through them. live cards take
// clicks and show receipt, their message's. It returns where the row ends.
func (u *UI) carouselRow(gtx C, prefix string, page *int, c *model.Chat, cards []*model.Message, pad, y, w int, live bool, receipt model.Receipt) int {
	p := u.pal
	*page = min(max(*page, 0), len(cards)-1)
	cardW := min(gtx.Dp(250), w-pad)
	gap := gtx.Dp(10)
	var parts []part
	rowH := 0
	for i, cm := range cards {
		bgtx := gtx
		if live {
			cm.Receipt = receipt
		} else {
			cm.ChatID, cm.Time, cm.FromMe, cm.Receipt = c.ID, u.now(), true, model.Read
			if trimSpace(cm.Text) == "" && cm.Kind == model.KindText {
				cm.Text = "Card " + itoa(i+1)
			}
			bgtx = gtx.Disabled()
		}
		bgtx.Constraints = layout.Constraints{Min: image.Pt(cardW, 0), Max: image.Pt(cardW, gtx.Dp(3000))}
		pt := record(bgtx, func(gtx C) D { return u.layoutBubble(gtx, c, cm, false, cardW) })
		parts = append(parts, pt)
		rowH = max(rowH, pt.size.Y)
	}
	func() {
		defer clip.Rect{Min: image.Pt(0, y), Max: image.Pt(w, y+rowH)}.Push(gtx.Ops).Pop()
		x := pad
		for i := *page; i < len(parts) && x < w; i++ {
			parts[i].at(gtx, x, y)
			x += parts[i].size.X + gap
		}
	}()
	// The arrows, over the row's middle, while there is a card that way.
	arrow := func(key string, x int, turn float32, show bool) {
		if !show {
			return
		}
		sz := gtx.Dp(36)
		t := op.Offset(image.Pt(x, y+(rowH-sz)/2)).Push(gtx.Ops)
		defer t.Pop()
		bt := u.btn(key)
		fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(p.Dialog, p.Hover, 0.4+0.4*u.hover(gtx, bt)))
		ctr := f32.Pt(float32(sz)/2, float32(sz)/2)
		func() {
			defer op.Affine(f32.Affine2D{}.Rotate(ctr, turn)).Push(gtx.Ops).Pop()
			centerIn(gtx, sz, iconW(icChevron, 24, p.Text))
		}()
		bgtx := gtx
		bgtx.Constraints = layout.Exact(image.Pt(sz, sz))
		clickable(bgtx, bt, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	}
	arrow(prefix+"pprev", gtx.Dp(6), math.Pi/2, *page > 0)
	arrow(prefix+"pnext", w-gtx.Dp(42), -math.Pi/2, *page+1 < len(cards))
	// Dots under the row: which card the row starts at.
	dot, dgap := gtx.Dp(6), gtx.Dp(6)
	total := len(cards)*dot + (len(cards)-1)*dgap
	x := (w - total) / 2
	for i := range cards {
		col := faded(p.Text, 0.3)
		if i == *page {
			col = p.Green
		}
		fillCircle(gtx, image.Pt(x+dot/2, y+rowH+gtx.Dp(10)), dot/2, col)
		x += dot + dgap
	}
	return y + rowH + gtx.Dp(20)
}

// layoutCarousel draws a chat's message, msg, with its carousel's cards
// under it.
func (u *UI) layoutCarousel(gtx C, c *model.Chat, m *model.Message, msg part, maxW int) D {
	prefix := "cards:" + m.ID + ":"
	if u.conv.cardPage == nil {
		u.conv.cardPage = map[string]int{}
	}
	page := u.conv.cardPage[m.ID]
	if u.btn(prefix + "pprev").Clicked(gtx) {
		page--
	}
	if u.btn(prefix + "pnext").Clicked(gtx) {
		page++
	}
	w := max(msg.size.X, min(maxW, len(m.Cards)*gtx.Dp(260)-gtx.Dp(10)))
	x := 0
	if m.FromMe {
		x = w - msg.size.X
	}
	msg.at(gtx, x, 0)
	end := u.carouselRow(gtx, prefix, &page, c, m.Cards, 0, msg.size.Y+gtx.Dp(6), w, true, m.Receipt)
	u.conv.cardPage[m.ID] = page
	return D{Size: image.Pt(w, end)}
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
