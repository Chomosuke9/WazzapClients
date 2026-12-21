package ui

import (
	"image"
	"image/color"
	"slices"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
)

// layoutChips draws the filter chips (chipItems: All, Unread, Favourites,
// Groups and the custom lists), each with the number of unread chats it
// holds, then, like WhatsApp's, a round ▾ chip whose menu lists the chips
// that don't fit and New list (chipMenuItems).
func (u *UI) layoutChips(gtx C) D {
	p := u.pal
	return layout.Inset{Left: 21, Right: 21, Bottom: 10}.Layout(gtx, func(gtx C) D {
		gap, more := gtx.Dp(8), gtx.Dp(38)
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		sel := &u.sidebar.chipSel
		items := u.chipItems()
		items = items[:len(items)-1] // New list is in ▾'s menu alone
		counts := u.chipCounts(items)
		sel.step(gtx, u.activeChip(items), durSwitch)
		parts := make([]part, len(items))
		for i, it := range items {
			active := sel.of(i)
			fg := mix(p.ChipText, p.ChipActiveText, active)
			parts[i] = record(cgtx, func(gtx C) D {
				return u.chip(gtx, u.btn("chip:"+itoa(i)), active, func(gtx C) D {
					return layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx C) D {
						name := u.label(15, it.name, fg, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout
						if counts[i] == 0 {
							return name(gtx)
						}
						return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
							layout.Rigid(name),
							layout.Rigid(layout.Spacer{Width: 6}.Layout),
							layout.Rigid(u.label(13, itoa(counts[i]), fg, labelOpts{maxLines: 1}).Layout))
					})
				})
			})
		}

		// As many chips as fit, keeping room for ▾.
		avail := gtx.Constraints.Max.X
		shown, x := 0, 0
		for i, pt := range parts {
			if x+pt.size.X+gap+more > avail && i >= 1 {
				break
			}
			x += pt.size.X + gap
			shown++
		}
		u.sidebar.chipHidden = shown
		// With a chip that didn't fit on, WhatsApp shows All and it alone.
		row := make([]int, 0, shown+1)
		if on := u.activeChip(items); on >= shown && on > 0 {
			row = append(row, 0, on)
		} else {
			for i := 0; i < shown; i++ {
				row = append(row, i)
			}
		}
		x, h := 0, 0
		for _, i := range row {
			parts[i].at(gtx, x, 0)
			x += parts[i].size.X + gap
			h = max(h, parts[i].size.Y)
		}
		var hiddenActive float32
		for i := shown; i < len(parts); i++ {
			if !slices.Contains(row, i) {
				hiddenActive = max(hiddenActive, sel.of(i))
			}
		}
		t := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		d := u.chip(cgtx, u.btn("chip:more"), hiddenActive, func(gtx C) D {
			gtx.Constraints.Min.X = more
			return layout.Center.Layout(gtx, func(gtx C) D {
				d := iconW(icDropDown, 22, p.ChipText)(gtx)
				withOpacity(gtx, hiddenActive, func() { iconW(icDropDown, 22, p.ChipActiveText)(gtx) })
				return d
			})
		})
		t.Pop()
		u.sidebar.chipMoreH = d.Size.Y
		x += d.Size.X
		h = max(h, d.Size.Y)
		return D{Size: image.Pt(min(x, avail), h)}
	})
}

// chipCounts counts the unread chats (archived ones aside) each chip
// holds; All shows none.
func (u *UI) chipCounts(items []chipItem) []int {
	counts := make([]int, len(items))
	var unread map[string]bool
	for _, c := range u.chats {
		if c.Unread == 0 || c.Archived || c.Locked {
			continue
		}
		if unread == nil {
			unread = make(map[string]bool)
		}
		unread[c.ID] = true
		for i, it := range items {
			switch {
			case it.add || it.filter == filterAll || it.filter == filterList:
			case it.filter == filterUnread,
				it.filter == filterFavorites && c.Favorite,
				it.filter == filterGroups && c.IsGroup,
				it.filter == filterCommunities && u.inCommunity[c.ID] != nil:
				counts[i]++
			}
		}
	}
	if unread == nil {
		return counts
	}
	for i, it := range items {
		if it.filter != filterList || it.add {
			continue
		}
		for _, l := range u.lists {
			if l.ID == it.list {
				for _, id := range l.Chats {
					if unread[id] {
						counts[i]++
					}
				}
			}
		}
	}
	return counts
}

// openChipMenu opens the menu of the chips that didn't fit, under ▾.
func (u *UI) openChipMenu() {
	at := u.mouse
	if h := u.btn("chip:more").History(); len(h) > 0 {
		// The chip's bottom left: the click, less where it was in it.
		at = at.Sub(h[len(h)-1].Position).Add(image.Pt(0, u.sidebar.chipMoreH))
	}
	u.ctx = ctxMenu{kind: ctxChips, at: at}
}

// chipMenuItems are the chips that didn't fit, the one on ticked, and New
// list.
func (u *UI) chipMenuItems() []menuItem {
	items := u.chipItems()
	on := u.activeChip(items)
	counts := u.chipCounts(items)
	// Like WhatsApp: the chips that didn't fit, or, with one of those on,
	// every chip (the row then shows All and it alone), each with its
	// count and the one on ticked at the left; then New list.
	from := u.sidebar.chipHidden
	if on >= from {
		from = 0
	}
	none := func(gtx C, col color.NRGBA) D { return D{} }
	var out []menuItem
	for i := from; i < len(items); i++ {
		it := items[i]
		mi := menuItem{key: "chip:" + itoa(i), label: it.name, glyph: none, run: func() { u.pickChip(it) }}
		switch {
		case it.add:
			mi.glyph, mi.ic = nil, icAdd
			out = append(out, menuItem{divider: true})
		case i == on:
			mi.glyph, mi.ic = nil, icTick
		}
		if counts[i] > 0 {
			mi.count = itoa(counts[i])
		}
		out = append(out, mi)
	}
	return out
}
