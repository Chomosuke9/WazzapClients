package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

type emoji struct {
	char, name, codes string
}

var emojis = func() []emoji {
	lines := strings.Split(strings.TrimSpace(emojiTable), "\n")
	out := make([]emoji, len(lines))
	for i, l := range lines {
		f := strings.SplitN(l, "\t", 3)
		out[i] = emoji{char: f[0], name: f[1]}
		if len(f) > 2 {
			out[i].codes = f[2]
		}
	}
	return out
}()

// emojiCategory is a tab of the picker. WhatsApp puts Activities before
// Travel, unlike Unicode.
type emojiCategory struct {
	name   string
	ic     *icon.Icon
	start  int // range in emojis
	end    int
	recent bool
}

var emojiCategories = func() []emojiCategory {
	g := emojiGroupStarts
	end := func(i int) int {
		if i+1 < len(g) {
			return g[i+1]
		}
		return len(emojis)
	}
	span := func(name string, ic *icon.Icon, i int) emojiCategory {
		return emojiCategory{name: name, ic: ic, start: g[i], end: end(i)}
	}
	return []emojiCategory{
		{name: "Recent", ic: icClock, recent: true},
		span("Smileys & People", icEmojiPeople, 0),
		span("Animals & Nature", icEmojiNature, 1),
		span("Food & Drink", icEmojiFood, 2),
		span("Activity", icEmojiSport, 4),
		span("Travel & Places", icEmojiTravel, 3),
		span("Objects", icEmojiObjects, 5),
		span("Symbols", icEmojiSymbols, 6),
		span("Flags", icEmojiFlags, 7),
	}
}()

type pickMode int

const (
	pickComposer pickMode = iota
	pickReaction
	pickMedia         // an emoji or sticker to put on a photo in the send view
	pickAudience      // an audience of your own's emoji (statusprivacy.go)
	pickStatus        // an emoji for the text status being written (statuspost.go)
	pickGroupReaction // one of a group's default reactions (infopages.go)
	pickField         // an emoji for a text field of a form (emojiField)
)

type pickTab int

const (
	tabEmoji pickTab = iota
	tabGIF
	tabSticker
)

// emojiPicker is the panel above the composer (or for "+" reactions).
type emojiPicker struct {
	open   bool
	mode   pickMode
	target *model.Message // message to react to
	field  *widget.Editor // pickField's text field
	tab    pickTab
	// composerTab is the tab the composer's panel opens at: the emoji or
	// sticker tab, whichever was used last. Its button shows it.
	composerTab pickTab
	search      widget.Editor
	list        widget.List
	scrim       widget.Clickable
	active      int // highlighted category
	recent      []string
	loaded      bool

	// tone is the skin tone of the emojis it lists (0 for yellow), and
	// tones the menu of tones over them (skintone.go). panelMouse is the
	// pointer's last position in the panel (the picker may be drawn
	// under a transform, so u.mouse can't be turned into it), and
	// toneAnchor the tone button's bottom right corner in the panel.
	tone   int
	tones  toneMenu
	openAt image.Point // the pointer as it opened, which a reaction picker opens beside
	// fromBar is set when the reaction bar's "+" opened it: the bar
	// stays, its bottom middle at barTop, and the panel hangs under it,
	// as on WhatsApp Web.
	fromBar bool
	barTop  image.Point
	// focusSearch focuses the search field on the first frame that draws
	// it: an opening picker draws nothing at first, and Gio drops a focus
	// on a tag it doesn't see in the frame.
	focusSearch bool
	panelMouse  image.Point
	mouseTag    int
	toneAnchor  image.Point

	// stickerSet is the sticker tab's open tab: a StickerSet, or past
	// them the packs added to the picker (packs[stickerSet-3]).
	stickerSet  model.StickerSet
	stickers    [3][]*model.Message // per StickerSet
	stickersOK  [3]bool             // stickers[i] is loaded
	stickerSel  switcher[int]
	stickerLine follower
	packs       []*model.StickerPack        // packs added to the picker
	packsOK     bool                        // packs is loaded
	packSt      map[string][]*model.Message // their stickers, by pack, once shown
	tabScroll   int                         // px the sticker tabs are scrolled sideways
	tabSeek     bool                        // scroll them to the open one
	lastTab     string                      // prefStickerTab, read once
	lastTabOK   bool

	anim      tween // opening and closing
	catSel    switcher[int]
	underline follower // x of the active category's underline
	tabSel    switcher[pickTab]
}

// stickerReacts reports whether the picker reacts to a message that takes
// a sticker as a reaction (stickerreact.go): it then has a Sticker tab.
func (u *UI) stickerReacts() bool {
	e := &u.picker
	return e.mode == pickReaction && e.target != nil && u.takesStickers(e.target)
}

// compactPicker reports whether the picker is WhatsApp's small reaction
// picker: beside the message, with no Recent row or skin tone button. A
// message that takes sticker reactions (stickerreact.go) keeps its tabs.
func (u *UI) compactPicker() bool {
	return u.picker.mode == pickReaction
}

// shown reports whether the picker is open or still fading out.
func (e *emojiPicker) shown() bool { return e.open || e.anim.v > 0 }

const recentEmojiMax = 36

func (u *UI) openPicker(mode pickMode, target *model.Message) {
	e := &u.picker
	e.open, e.mode, e.target, e.tab = true, mode, target, tabEmoji
	e.openAt, e.fromBar = u.mouse, false
	if mode == pickComposer {
		e.tab = e.composerTab
	}
	e.search.SetText("")
	e.search.SingleLine = true
	e.list.Axis = layout.Vertical
	e.list.Position = layout.Position{}
	e.catSel, e.underline, e.tabSel = switcher[int]{}, follower{}, switcher[pickTab]{} // no sliding from last time
	e.stickerSel, e.stickerLine, e.tabSeek = switcher[int]{}, follower{}, true
	e.tones = toneMenu{}
	if e.tab == tabSticker {
		e.stickerSet = u.lastStickerSet()
	}
	u.loadPickerPrefs()
	e.focusSearch = mode != pickComposer
}

func (u *UI) closePicker() { u.picker.open = false }

// loadPickerPrefs reads the recent emojis and the skin tone once.
func (u *UI) loadPickerPrefs() {
	e := &u.picker
	if !e.loaded {
		e.loaded = true
		e.recent = strings.Fields(u.backend.Pref("recent_emoji"))
		e.tone = u.loadTone()
	}
}

// rememberEmoji puts ch first among the recent emojis.
func (u *UI) rememberEmoji(ch string) {
	e := &u.picker
	rec := []string{ch}
	for _, r := range e.recent {
		if r != ch && len(rec) < recentEmojiMax {
			rec = append(rec, r)
		}
	}
	e.recent = rec
	u.backend.SetPref("recent_emoji", strings.Join(rec, " "))
}

// pickEmoji inserts or sends the chosen emoji and remembers it as recent.
func (u *UI) pickEmoji(ch string) {
	e := &u.picker
	u.rememberEmoji(ch)
	switch e.mode {
	case pickReaction:
		if e.target != nil {
			u.backend.React(e.target, ch)
			u.reacted(ch)
		}
		u.closePicker()
		return
	case pickMedia:
		u.placeEmoji(ch)
		u.closePicker()
		return
	case pickAudience:
		u.status.privacy.emoji = ch
		u.closePicker()
		return
	case pickGroupReaction:
		u.info.reactions.set(ch)
		u.closePicker()
		return
	}
	if e.mode == pickField && e.field != nil {
		e.field.Insert(ch)
		u.requestFocus(e.field)
		u.closePicker()
		return
	}
	if e.mode == pickStatus {
		u.status.text.ed.Insert(ch)
		u.requestFocus(&u.status.text.ed)
		u.closePicker()
		return
	}
	u.conv.composer.Insert(ch)
	u.requestFocus(&u.conv.composer)
}

// pickerRow is one line of the emoji list: a heading or up to cols emoji.
type pickerRow struct {
	label string
	items []string // in the picker's skin tone
	bases []string // items without it, for their menu of tones
	cat   int      // category the row belongs to
}

func (u *UI) pickerRows(cols int) []pickerRow {
	e := &u.picker
	var rows []pickerRow
	grid := func(bases []string, cat int) {
		toned := bases
		if e.tone > 0 {
			toned = make([]string, len(bases))
			for i, ch := range bases {
				toned[i] = withTone(ch, e.tone)
			}
		}
		for i := 0; i < len(bases); i += cols {
			j := min(i+cols, len(bases))
			rows = append(rows, pickerRow{items: toned[i:j], bases: bases[i:j], cat: cat})
		}
	}
	if q := strings.ToLower(trimSpace(e.search.Text())); q != "" {
		var hits []string
		for _, em := range emojis {
			if strings.Contains(em.name, q) || strings.Contains(em.codes, q) {
				hits = append(hits, em.char)
			}
		}
		if len(hits) == 0 {
			return []pickerRow{{label: "No emoji found"}}
		}
		grid(hits, 0)
		return rows
	}
	for ci, c := range emojiCategories {
		var chars []string
		if c.recent && u.compactPicker() {
			continue
		}
		if c.recent {
			// As they were picked, in their tones.
			for i := 0; i < len(e.recent); i += cols {
				j := min(i+cols, len(e.recent))
				if i == 0 {
					rows = append(rows, pickerRow{label: c.name, cat: ci})
				}
				rows = append(rows, pickerRow{items: e.recent[i:j], bases: e.recent[i:j], cat: ci})
			}
			continue
		}
		for _, em := range emojis[c.start:c.end] {
			chars = append(chars, em.char)
		}
		if len(chars) == 0 {
			continue
		}
		rows = append(rows, pickerRow{label: c.name, cat: ci})
		grid(chars, ci)
	}
	return rows
}

// layoutPicker draws the open picker with its bottom-left corner at
// anchor (content coordinates).
func (u *UI) layoutPicker(gtx C, anchor image.Point, maxW int) {
	e := &u.picker
	if e.open {
		if noFocus(&e.scrim).Clicked(gtx) {
			u.closePicker()
		}
		for {
			ev, ok := gtx.Event(key.Filter{Focus: &e.search, Name: key.NameEscape},
				key.Filter{Focus: &u.gifs.search, Name: key.NameEscape})
			if !ok {
				break
			}
			if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
				u.closePicker()
			}
		}
	}
	v := e.anim.step(gtx, e.open, popDur(e.open))
	if v == 0 {
		return
	}
	p := u.pal
	sz := gtx.Constraints.Max
	if e.open {
		sgtx := gtx
		sgtx.Constraints = layout.Exact(sz)
		if e.mode == pickField {
			focusTrap(gtx)
		}
		noFocus(&e.scrim).Layout(sgtx, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	} else {
		var done func()
		gtx, done = fadeOut(gtx)
		defer done()
	}

	w := min(gtx.Dp(614), maxW)
	h := min(gtx.Dp(604), anchor.Y-gtx.Dp(8))
	if e.mode != pickComposer {
		// Centered in the window: anchor isn't used.
		h = min(gtx.Dp(604), sz.Y-gtx.Dp(16))
	}
	if w < gtx.Dp(200) || h < gtx.Dp(200) {
		return
	}
	x, y := anchor.X, anchor.Y-h
	if e.mode != pickComposer {
		x, y = (sz.X-w)/2, (sz.Y-h)/2
	}
	if u.compactPicker() {
		// WhatsApp's reaction picker: small, beside the message, under
		// the pointer that opened it. Where it doesn't fit there it opens
		// above the pointer, never over it, shorter if neither side has
		// its full height.
		// WhatsApp Web's is 434x360dp, eight columns of emojis; this one
		// is a little bigger, still eight across.
		margin, gap, full := gtx.Dp(8), gtx.Dp(16), gtx.Dp(420)
		w = min(gtx.Dp(460), maxW)
		x = max(margin, min(e.openAt.X-w/2, sz.X-margin-w))
		below := sz.Y - margin - (e.openAt.Y + gap)
		above := e.openAt.Y - gap - margin
		switch {
		case e.fromBar:
			// Under the bar, 6dp from it, centered on it. Near the
			// window's bottom both move up until the panel fits.
			gap, barH := gtx.Dp(6), gtx.Dp(43)
			y = min(e.barTop.Y+gap, sz.Y-margin-full)
			y = max(y, margin+barH+gap)
			h = min(full, sz.Y-margin-y)
			x = max(margin, min(e.barTop.X-w/2, sz.X-margin-w))
			// The bar stays as it was while the panel opens, and fades
			// with it as it closes.
			o := float32(1)
			if !e.open {
				o = easeOut(v)
			}
			fx := pushFx(gtx, o, f32.Affine2D{})
			u.reactionBar(gtx, e.target, image.Pt(e.barTop.X, y-gap), true)
			fx.Pop()
		case below >= full || below >= above && below >= gtx.Dp(200):
			h = min(full, below)
			y = e.openAt.Y + gap
		case above >= gtx.Dp(200):
			h = min(full, above)
			y = e.openAt.Y - gap - h
		default: // a tiny window: as much as fits
			h = min(full, sz.Y-2*margin)
			y = max(margin, min(e.openAt.Y+gap, sz.Y-margin-h))
		}
	}
	rect := image.Rectangle{Max: image.Pt(w, h)}.Add(image.Pt(x, y))
	// Above the composer it rises into place; for reactions it grows from
	// the middle.
	ev := easeOut(v)
	if e.mode != pickComposer {
		defer pushFx(gtx, ev, scaleAt(rect.Min.Add(rect.Size().Div(2)), lerp(0.92, 1, ev))).Pop()
	} else {
		defer pushFx(gtx, ev, moveBy(0, float32(gtx.Dp(16))*(1-ev))).Pop()
	}
	r := gtx.Dp(16)
	fillRRect(gtx, rect.Add(image.Pt(0, gtx.Dp(3))).Inset(-gtx.Dp(2)), r+gtx.Dp(2), p.Shadow)
	borderRRect(gtx, rect, r, p.Picker, p.PopupBorder)
	defer op.Offset(rect.Min).Push(gtx.Ops).Pop()
	defer clip.UniformRRect(image.Rectangle{Max: rect.Size()}, r).Push(gtx.Ops).Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &e.mouseTag, Kinds: pointer.Move | pointer.Press | pointer.Drag})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok {
			e.panelMouse = pe.Position.Round()
		}
	}
	pg := gtx
	pg.Constraints = layout.Exact(rect.Size())
	// Swallow clicks so they don't reach the scrim.
	noFocus(u.btn("picker:panel")).Layout(pg, func(gtx C) D { return D{Size: gtx.Constraints.Max} })

	switch e.tab {
	case tabEmoji:
		u.layoutEmojiTab(pg)
		u.layoutToneMenu(pg)
		if e.focusSearch && e.open {
			gtx.Execute(key.FocusCmd{Tag: &e.search})
		}
		e.focusSearch = false
	case tabGIF:
		u.layoutGIFTab(pg)
	case tabSticker:
		u.layoutStickerTab(pg)
	}
	if e.mode == pickComposer || u.stickerReacts() {
		u.pickerTabs(pg)
	}
	// On top of everything in the panel, passing events through, so it
	// sees the presses its buttons take.
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &e.mouseTag)
	pass.Pop()
}

func (u *UI) pickerMessage(gtx C, msg string) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(320))
		return u.label(15, msg, u.pal.TextSecondary, labelOpts{maxLines: 3, align: text.Middle}).Layout(gtx)
	})
}

func (u *UI) layoutEmojiTab(gtx C) D {
	e := &u.picker
	p := u.pal
	w := gtx.Constraints.Max.X
	pitch := gtx.Dp(48.7)
	cols := max(4, (w-gtx.Dp(24))/pitch)
	cellW := (w - gtx.Dp(24)) / cols // spread the columns across the panel
	rows := u.pickerRows(cols)
	// Category tabs jump to their heading.
	for ci := range emojiCategories {
		if u.btn("cat:"+itoa(ci+1)).Clicked(gtx) || ci > 0 && u.btn("rcat:"+itoa(ci)).Clicked(gtx) {
			e.search.SetText("")
			rows = u.pickerRows(cols)
			for i, r := range rows {
				if r.label != "" && r.cat == ci {
					e.list.Position = layout.Position{First: i}
					break
				}
			}
			e.active = ci
		}
	}
	for _, r := range rows {
		for _, ch := range r.items {
			if u.btn("emoji:" + ch).Clicked(gtx) {
				u.pickEmoji(ch) // may close it; it keeps drawing as it fades
			}
		}
	}
	e.toneAnchor = image.Pt(w-gtx.Dp(15), gtx.Dp(57+6+46))
	if len(rows) > 0 && e.list.Position.First < len(rows) && trimSpace(e.search.Text()) == "" {
		e.active = rows[e.list.Position.First].cat
	}
	if u.compactPicker() {
		e.catSel.step(gtx, max(0, e.active-1), durSwitch)
	} else {
		e.catSel.step(gtx, e.active, durSwitch)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			ics := make([]*icon.Icon, len(emojiCategories))
			for i, c := range emojiCategories {
				ics[i] = c.ic
			}
			if u.compactPicker() {
				// No Recent tab: Smileys first.
				return u.pickerHeader(gtx, "rcat:", ics[1:], max(0, e.active-1), &e.catSel, &e.underline)
			}
			return u.pickerHeader(gtx, "cat:", ics, e.active, &e.catSel, &e.underline)
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 15, Right: 15, Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
				if u.compactPicker() {
					return u.pickerSearch(gtx, &e.search, "Search reaction")
				}
				// The tone button sits after the search field.
				w := gtx.Constraints.Max.X
				tb := record(gtx, u.toneButton)
				hgt := gtx.Dp(46)
				sg := gtx
				sg.Constraints.Max.X = w - tb.size.X - gtx.Dp(8)
				dims := u.pickerSearch(sg, &e.search, "Search emoji")
				tb.at(gtx, w-tb.size.X, (hgt-tb.size.Y)/2)
				return D{Size: image.Pt(w, dims.Size.Y)}
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &e.list, len(rows)+1, func(gtx C, i int) D {
				if i == len(rows) {
					return D{Size: image.Pt(0, gtx.Dp(56))} // room for the tabs
				}
				r := rows[i]
				if r.label != "" {
					top := unit.Dp(22)
					if i == 0 {
						top = 12
					}
					return layout.Inset{Left: 17, Top: top, Bottom: 10}.Layout(gtx,
						u.label(15.5, r.label, p.TextSecondary, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout)
				}
				return layout.Inset{Left: 12}.Layout(gtx, func(gtx C) D {
					var children []layout.FlexChild
					for k, ch := range r.items {
						ch, base := ch, r.bases[k]
						children = append(children, layout.Rigid(func(gtx C) D {
							cl := u.btn("emoji:" + ch)
							dims := clickable(gtx, cl, func(gtx C) D {
								if h := u.hover(gtx, cl); h > 0 {
									fillRRect(gtx, image.Rect(0, 0, cellW, pitch), gtx.Dp(8), faded(p.PopupHover, h))
								}
								if u.layoutEmojiImage(gtx, ch, gtx.Sp(29), image.Pt(cellW, pitch), animateIn(emojiPanel)) {
									return D{Size: image.Pt(cellW, pitch)}
								}
								return centerIn2(gtx, cellW, pitch, u.label(29, ch, p.Text).Layout)
							})
							// A right click offers its tones.
							if emojiTakesTone[base] && u.rightClick(gtx, "emoji:"+ch, dims.Size) {
								u.openToneMenu(base, e.panelMouse)
							}
							return dims
						}))
					}
					return layout.Flex{}.Layout(gtx, children...)
				})
			})
		}),
	)
}

// pickerTabs is the Emoji / GIF / Sticker switch floating at the bottom.
// A reaction has no GIF tab.
func (u *UI) pickerTabs(gtx C) {
	e := &u.picker
	p := u.pal
	tabs := []pickTab{tabEmoji, tabGIF, tabSticker}
	if e.mode != pickComposer {
		tabs = []pickTab{tabEmoji, tabSticker}
	}
	for _, i := range tabs {
		if u.btn("ptab:" + itoa(int(i)+1)).Clicked(gtx) {
			e.tab = i
			if e.tab != tabGIF && e.mode == pickComposer {
				e.composerTab = e.tab
			}
			if e.tab == tabSticker {
				e.stickerSet = u.lastStickerSet()
				e.list.Position = layout.Position{}
			}
		}
	}
	e.tabSel.step(gtx, e.tab, durSwitch)
	segW, h := gtx.Dp(77), gtx.Dp(33)
	w := len(tabs) * segW
	sz := gtx.Constraints.Max
	x, y := (sz.X-w)/2, sz.Y-h-gtx.Dp(10)
	defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
	borderRRect(gtx, image.Rect(0, 0, w, h), h/2, p.Picker, p.PickerTabBorder)
	for n, i := range tabs {
		t := op.Offset(image.Pt(n*segW, 0)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Exact(image.Pt(segW, h))
		cl := u.btn("ptab:" + itoa(int(i)+1))
		clickable(cg, cl, func(gtx C) D {
			r := image.Rect(1, 1, segW-1, h-1)
			a := max(e.tabSel.of(i), 0.5*u.hover(gtx, cl))
			if a > 0 {
				rr := clip.RRect{Rect: r}
				switch n {
				case 0:
					rr.NW, rr.SW = h/2, h/2
				case len(tabs) - 1:
					rr.NE, rr.SE = h/2, h/2
				}
				paintRRect(gtx, rr, faded(p.PickerTab, a))
			}
			a = e.tabSel.of(i)
			glyph := func(col color.NRGBA) {
				switch i {
				case tabEmoji:
					centerIn2(gtx, segW, h, iconW(icEmoji, 22, col))
				case tabGIF:
					centerIn2(gtx, segW, h, u.label(12.5, "GIF", col, labelOpts{weight: font.Bold, maxLines: 1}).Layout)
				case tabSticker:
					centerIn2(gtx, segW, h, iconW(icSticker, 21, col))
				}
			}
			glyph(p.TextSecondary)
			withOpacity(gtx, a, func() { glyph(p.Text) })
			return D{Size: image.Pt(segW, h)}
		})
		t.Pop()
		if n > 0 {
			fillRect(gtx, image.Rect(n*segW, 0, n*segW+max(1, gtx.Dp(1)), h), p.PickerTabBorder)
		}
	}
}

// pickerHeader draws a row of icon tabs with a green underline that slides
// to the active one. Tab i is the button prefix+(i+1).
func (u *UI) pickerHeader(gtx C, prefix string, ics []*icon.Icon, active int, sel *switcher[int], under *follower) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	gtx.Constraints.Min.X = w
	tabW := w / len(emojiCategories) // the same pitch on every tab
	if prefix == "rcat:" {
		tabW = w / len(ics) // the reaction picker's, across it
	}
	h, cy, line := u.pickerHeadGeom(gtx)
	for i, ic := range ics {
		t := op.Offset(image.Pt(i*tabW, 0)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Exact(image.Pt(tabW, h))
		cl := u.btn(prefix + itoa(i+1))
		clickable(cg, cl, func(gtx C) D {
			isz := gtx.Dp(26)
			icT := op.Offset(image.Pt((tabW-isz)/2, cy-isz/2)).Push(gtx.Ops)
			// Icon colors are cached per color: cross-fade two icons
			// instead of animating the color.
			drawIcon(gtx, ic, 26, p.Icon)
			withOpacity(gtx, max(u.hover(gtx, cl), sel.of(i)), func() { drawIcon(gtx, ic, 26, p.Text) })
			icT.Pop()
			return D{Size: gtx.Constraints.Max}
		})
		t.Pop()
	}
	x := int(under.step(gtx, float32(active*tabW), durSlide))
	bw := gtx.Dp(27)
	fillRRect(gtx, image.Rect(x+(tabW-bw)/2, line, x+(tabW+bw)/2, line+gtx.Dp(3)), gtx.Dp(2), p.Green)
	return D{Size: image.Pt(w, h)}
}

// pickerHeadGeom is the picker's row of tabs: its height, the middle of
// its icons and the top of the green underline, in px. WhatsApp Web's
// reaction picker has a shorter row than the composer's panel.
func (u *UI) pickerHeadGeom(gtx C) (h, cy, line int) {
	if u.compactPicker() {
		return gtx.Dp(51), gtx.Dp(25), gtx.Dp(45)
	}
	return gtx.Dp(57), gtx.Dp(29), gtx.Dp(49)
}

// stickerSets are the sticker tab's own tabs, in model.StickerSet order.
// Stickers received in chats (model.StickersReceived) have no tab: like
// WhatsApp, the picker holds the stickers you chose.
var stickerSets = []struct {
	ic    *icon.Icon
	empty string
}{
	{icClock, "Stickers you send show up here."},
	{icStar, "Stickers you favourite in WhatsApp show up here."},
}

// prefStickerTab is the Pref key of the sticker tab last opened: "recent",
// "favorite" or "pack:" and the pack's ID. The sticker tab opens on it.
const prefStickerTab = "sticker_tab"

// lastStickerSet is the tab the sticker tab opens on: the one last opened
// while it's still there, or else the first with stickers.
func (u *UI) lastStickerSet() model.StickerSet {
	e := &u.picker
	if !e.lastTabOK {
		e.lastTab, e.lastTabOK = u.backend.Pref(prefStickerTab), true
	}
	switch t := e.lastTab; {
	case t == "recent":
		return model.StickersRecent
	case t == "favorite":
		return model.StickersFavorite
	case strings.HasPrefix(t, "pack:"):
		for i, p := range u.pickerPacks() {
			if p.ID == t[len("pack:"):] {
				return model.StickerSet(len(stickerSets) + i)
			}
		}
	}
	return u.defaultStickerSet()
}

// openStickerSet opens a tab of the sticker tab and remembers it.
func (u *UI) openStickerSet(set model.StickerSet) {
	e := &u.picker
	e.stickerSet, e.tabSeek = set, true
	e.list.Position = layout.Position{}
	name := "recent"
	switch {
	case set == model.StickersFavorite:
		name = "favorite"
	case int(set) >= len(stickerSets):
		if packs := u.pickerPacks(); int(set)-len(stickerSets) < len(packs) {
			name = "pack:" + packs[int(set)-len(stickerSets)].ID
		}
	}
	if name != e.lastTab {
		e.lastTab, e.lastTabOK = name, true
		u.backend.SetPref(prefStickerTab, name)
	}
}

// stickerList returns a sticker set or an added pack, loading it on first
// use.
func (u *UI) stickerList(set model.StickerSet) []*model.Message {
	e := &u.picker
	if int(set) >= len(stickerSets) {
		packs := u.pickerPacks()
		i := int(set) - len(stickerSets)
		if i >= len(packs) {
			return nil
		}
		return u.packStickers(packs[i].ID)
	}
	if !e.stickersOK[set] {
		e.stickers[set], e.stickersOK[set] = u.backend.Stickers(set), true
	}
	return e.stickers[set]
}

// defaultStickerSet is the first non-empty set, like WhatsApp opening on
// recents.
func (u *UI) defaultStickerSet() model.StickerSet {
	for set := range model.StickerSet(len(stickerSets)) {
		if len(u.stickerList(set)) > 0 {
			return set
		}
	}
	return model.StickersRecent
}

func (u *UI) layoutStickerTab(gtx C) D {
	e := &u.picker
	p := u.pal
	tabs := len(stickerSets) + len(u.pickerPacks())
	if int(e.stickerSet) >= tabs {
		e.stickerSet = u.defaultStickerSet() // its pack was taken off
	}
	for i := range tabs {
		if u.btn("stset:"+itoa(i+1)).Clicked(gtx) && e.stickerSet != model.StickerSet(i) {
			u.openStickerSet(model.StickerSet(i))
		}
	}
	stickers := u.stickerList(e.stickerSet)
	for _, s := range stickers {
		if e.mode == pickMedia && u.btn("sticker:"+s.ChatID+"/"+s.ID).Clicked(gtx) {
			u.placeSticker(gtx, s)
			u.closePicker()
			return D{}
		}
		if e.mode == pickReaction && u.btn("sticker:"+s.ChatID+"/"+s.ID).Clicked(gtx) {
			if e.target != nil {
				u.backend.ReactSticker(e.target, s)
			}
			// Each person may react with several stickers; an emoji
			// reaction is one, so its tab closes the picker regardless.
			if !perf.keepPicker {
				u.closePicker()
				return D{}
			}
		}
		if u.btn("sticker:"+s.ChatID+"/"+s.ID).Clicked(gtx) && u.selected != nil {
			u.backend.SendSticker(u.selected.ID, s, u.conv.reply)
			u.conv.reply = nil
			if !perf.keepPicker {
				u.closePicker()
				return D{}
			}
		}
	}
	e.stickerSel.step(gtx, int(e.stickerSet), durSwitch)
	// About 110dp a sticker, the columns spread across the panel: four in
	// the reaction picker, five above the composer.
	w := gtx.Constraints.Max.X
	cols := max(2, (w-gtx.Dp(24)+gtx.Dp(55))/gtx.Dp(110))
	cell := (w - gtx.Dp(24)) / cols
	// Create comes first among the recent ones, as on WhatsApp Web.
	lead := 0
	if e.mode == pickComposer && e.stickerSet == model.StickersRecent && u.selected != nil {
		lead = 1
	}
	n := (lead + len(stickers) + cols - 1) / cols
	searching := u.stickerSearching(gtx)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.stickerTabs),
		layout.Rigid(func(gtx C) D {
			if !u.stickerSearchOn() {
				return D{}
			}
			return u.layoutStickerSearch(gtx)
		}),
		layout.Flexed(1, func(gtx C) D {
			if searching {
				return u.layoutFoundStickers(gtx)
			}
			if len(stickers)+lead == 0 {
				gtx.Constraints.Max.Y -= gtx.Dp(56) // above the tabs
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
				empty := "This pack has no stickers."
				if int(e.stickerSet) < len(stickerSets) {
					empty = stickerSets[e.stickerSet].empty
				}
				return u.pickerMessage(gtx, empty)
			}
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
				return u.scrollList(gtx, &e.list, n+1, func(gtx C, row int) D {
					if row == n {
						return D{Size: image.Pt(0, gtx.Dp(56))}
					}
					var children []layout.FlexChild
					for i := row * cols; i < min((row+1)*cols, lead+len(stickers)); i++ {
						if i < lead {
							children = append(children, layout.Rigid(func(gtx C) D { return u.createTile(gtx, cell) }))
							continue
						}
						s := stickers[i-lead]
						children = append(children, layout.Rigid(func(gtx C) D {
							cl := u.btn("sticker:" + s.ChatID + "/" + s.ID)
							return clickable(gtx, cl, func(gtx C) D {
								if h := u.hover(gtx, cl); h > 0 {
									fillRRect(gtx, image.Rect(0, 0, cell, cell), gtx.Dp(10), faded(p.PopupHover, h))
								}
								img := u.messageImage(s, cell*2)
								if img != nil && img.state == imgReady {
									pic, size := u.pickerFrame(s, img, cell*2, cl.Hovered())
									pad := gtx.Dp(8)
									in := cell - 2*pad
									sc := min(float32(in)/float32(size.X), float32(in)/float32(size.Y))
									iw, ih := int(float32(size.X)*sc), int(float32(size.Y)*sc)
									min := image.Pt((cell-iw)/2, (cell-ih)/2)
									paintCover(gtx, pic, size, image.Rectangle{Min: min, Max: min.Add(image.Pt(iw, ih))})
									if s.Sound {
										t := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
										u.soundMark(gtx, in, markPicker)
										t.Pop()
									}
								}
								return D{Size: image.Pt(cell, cell)}
							})
						}))
					}
					return layout.Inset{Left: 12}.Layout(gtx, func(gtx C) D { return layout.Flex{}.Layout(gtx, children...) })
				})
			})
		}),
	)
}

// centerIn2 draws w centered in a w×h px box.
func centerIn2(gtx C, w, h int, wd layout.Widget) D {
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	return layout.Center.Layout(gtx, wd)
}
