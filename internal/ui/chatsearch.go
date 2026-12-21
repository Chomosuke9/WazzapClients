package ui

import (
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/textdirection"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

// chatSearchState is the "Search messages" panel, which takes the info
// panel's place beside a conversation (the header's search button and
// the info panel's Search pill open it).
type chatSearchState struct {
	open     bool
	chatID   string
	query    widget.Editor
	ran      string // the query last sent to the backend
	got      string // the query results are for
	stale    bool   // the chat changed: run the query again
	results  []*model.Message
	list     widget.List
	closeBtn widget.Clickable
	anim     tween              // sliding in and out
	carets   []styledtext.Caret // reused by searchResultText
	// covers is set while the panel covers the whole conversation (a
	// narrow window), so a jump to a result closes it.
	covers bool
	// The date button's calendar (searchdate.go): whether it's open, the
	// month it shows, and when the chat's oldest stored message was sent.
	dateOpen bool
	month    time.Time
	oldest   time.Time
	dateIn   tween
}

// shown reports whether the panel is open or still sliding away.
func (s *chatSearchState) shown() bool { return s.open || s.anim.v > 0 }

// searchLimit is how many results a search lists, newest first.
const searchLimit = 200

// openChatSearch opens the search panel for the selected chat, in place
// of the info panel if that is open.
func (u *UI) openChatSearch() {
	if u.selected == nil {
		return
	}
	s := &u.search
	if u.info.open || u.msgInfo.open || u.themeUI.open {
		u.hideInfo()
		u.hideMsgInfo()
		u.hideChatTheme()
		s.anim.snap(true)
	}
	if s.chatID != u.selected.ID {
		s.query.SetText("")
		s.ran, s.got, s.results = "", "", nil
		s.list.Position = layout.Position{}
	}
	s.chatID = u.selected.ID
	s.open = true
	s.dateOpen = false
	_, s.oldest = u.backend.MessageAt(s.chatID, u.now())
	s.stale = true // messages may have changed while it was closed
	u.requestFocus(&s.query)
}

// hideChatSearch closes the panel at once, for when the chat or page
// changes under it.
func (u *UI) hideChatSearch() {
	u.search.open = false
	u.search.anim.snap(false)
}

// swapSearchForInfo closes the search panel at once when the info panel
// opens, so one replaces the other instead of sliding.
func (u *UI) swapSearchForInfo() {
	if u.search.open || u.msgInfo.open || u.themeUI.open {
		u.hideChatSearch()
		u.hideMsgInfo()
		u.hideChatTheme()
		u.info.anim.snap(true)
	}
}

// runChatSearch starts a search when the query changed since the last
// frame, or the chat's messages did. The results come as a SearchEvent
// (see searchResults); the last ones stay up until then.
func (u *UI) runChatSearch() {
	s := &u.search
	q := trimSpace(s.query.Text())
	if q == s.ran && !s.stale {
		return
	}
	if q != s.ran {
		s.list.Position = layout.Position{}
	}
	s.ran, s.stale = q, false
	if q == "" {
		s.got, s.results = "", nil
		return
	}
	u.backend.SearchMessages(s.chatID, q, searchLimit)
}

// searchResults takes a search's results, unless a newer one started.
func (u *UI) searchResults(e model.SearchEvent) {
	s := &u.search
	if e.ChatID == s.chatID && e.Query == s.ran {
		s.got, s.results = e.Query, e.Msgs
	}
}

// searchChatChanged marks the search of a chat whose messages changed
// as stale.
func (u *UI) searchChatChanged(chatID string) {
	if chatID == u.search.chatID {
		u.search.stale = true
	}
}

func (u *UI) layoutChatSearch(gtx C) D {
	p := u.pal
	s := &u.search
	if s.closeBtn.Clicked(gtx) {
		s.open = false
	}
	if s.open {
		u.runChatSearch()
	}
	dims := fill(gtx, p.Panel)
	c := u.chatByID(s.chatID)
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return vcenter(gtx, gtx.Dp(64), func(gtx C) D {
				return layout.Inset{Left: 11.5}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &s.closeBtn, icClose, 40, 25, p.IconStrong) }),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, u.label(16.5, "Search messages", p.Text, labelOpts{maxLines: 1}).Layout),
					)
				})
			})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 11.5, Right: 16, Top: 2, Bottom: 10}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(u.searchDateButton),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Flexed(1, func(gtx C) D { return u.searchField(gtx, &s.query, "Search") }),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			var hint string
			switch {
			case s.ran == "" && c != nil && c.IsGroup:
				hint = "Search for messages within " + c.Name + "."
			case s.ran == "" && c != nil:
				hint = "Search for messages with " + c.Name + "."
			case s.ran == "":
				hint = "Search for messages in this chat."
			case s.got != s.ran && len(s.results) == 0:
				return D{} // searching
			case len(s.results) == 0:
				hint = "No messages found"
			}
			if hint != "" {
				return layout.Inset{Left: 40, Right: 40, Top: 48}.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return u.label(15, hint, p.TextSecondary, labelOpts{align: text.Middle}).Layout(gtx)
				})
			}
			return u.scrollList(gtx, &s.list, len(s.results)+1, func(gtx C, i int) D {
				if i == len(s.results) {
					return u.searchFooter(gtx)
				}
				return u.searchResult(gtx, c, s.results[i], s.got)
			})
		}),
	)
	u.layoutSearchDate(gtx)
	return dims
}

// searchFooter ends the results as WhatsApp's do: a line, and how far back
// they go.
func (u *UI) searchFooter(gtx C) D {
	p := u.pal
	s := &u.search
	if s.oldest.IsZero() {
		return D{}
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			fillRect(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, max(1, gtx.Dp(1))), p.Divider)
			return D{Size: image.Pt(gtx.Constraints.Max.X, max(1, gtx.Dp(1)))}
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 22, Right: 22, Top: 18, Bottom: 18}.Layout(gtx, func(gtx C) D {
				l := u.label(15, "Use WhatsApp on your phone to search messages from before "+shortDate(s.oldest), p.TextSecondary, labelOpts{})
				l.MaxLines = 0
				return l.Layout(gtx)
			})
		}),
	)
}

// searchResult is one found message: its date, then the text (after the
// sender's name in a group) with the matches in green.
func (u *UI) searchResult(gtx C, c *model.Chat, m *model.Message, q string) D {
	p := u.pal
	btn := u.btn("search:" + m.ID)
	if btn.Clicked(gtx) {
		if u.search.covers {
			u.search.open = false
		}
		u.jumpTo(m.ID)
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	d := layout.Inset{Left: 8, Right: 14}.Layout(gtx, func(gtx C) D {
		return clickable(gtx, btn, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			bg := mix(p.Panel, p.RowHover, u.hover(gtx, btn))
			return background(gtx, bg, 10, func(gtx C) D {
				return layout.Inset{Left: 14, Right: 14, Top: 11, Bottom: 12}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(u.label(13.5, listTime(m.Time, u.now()), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
						layout.Rigid(layout.Spacer{Height: 4}.Layout),
						layout.Rigid(func(gtx C) D { return u.searchResultText(gtx, c, m, q, 1, true) }),
					)
				})
			})
		})
	})
	return d
}

// searchResultText is a result's receipt or media glyph and its text, at
// most lines lines, starting a little before the first match when that is
// far into the message, unless fromStart (a chat's search shows each
// message from its start, as WhatsApp's does).
func (u *UI) searchResultText(gtx C, c *model.Chat, m *model.Message, q string, lines int, fromStart bool) D {
	p := u.pal
	const size = unit.Sp(15.5)
	var row []layout.FlexChild
	glyph := func(w layout.Widget) {
		row = append(row, layout.Rigid(func(gtx C) D { return layout.Inset{Right: 4, Top: 1}.Layout(gtx, w) }))
	}
	if m.FromMe {
		ic, col := receiptIcon(m.Receipt, p, false)
		glyph(iconW(ic, 18, col))
	}
	if m.Media != model.MediaNone {
		glyph(iconW(mediaIcon(m.Media), 18, p.TextSecondary))
	}
	plain := font.Font{Typeface: typeface}
	var who string
	if c != nil && c.IsGroup && !m.FromMe && m.Sender != "" {
		who = shortName(displayText(m.Sender))
	}
	txt := []rune(strings.Join(strings.Fields(displayText(plainText(m.Text))), " "))
	ranges := matchRanges(txt, []rune(q))
	if len(ranges) > 0 && ranges[0][0] > 40 && !fromStart {
		// Start at a word near 25 runes before the match.
		cut := ranges[0][0] - 25
		for i := cut; i < ranges[0][0]-10; i++ {
			if txt[i-1] == ' ' {
				cut = i
				break
			}
		}
		txt = append([]rune("…"), txt[cut:]...)
		for i := range ranges {
			ranges[i][0] -= cut - 1
			ranges[i][1] -= cut - 1
		}
	}
	// When the name and the text both read left to right, the name is
	// part of the wrapped text, so a second line starts under the name,
	// as on WhatsApp. A right-to-left name or text would turn the whole
	// paragraph around (the colon on the wrong side), so then the name
	// stays a label of its own beside the text.
	var prefix string
	if who != "" {
		if textdirection.ParagraphDirection(who, system.LTR) == system.LTR &&
			textdirection.ParagraphDirection(string(txt), system.LTR) == system.LTR {
			prefix = who + ": "
		} else {
			row = append(row,
				layout.Rigid(u.label(size, who, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
				layout.Rigid(u.label(size, ": ", p.TextSecondary, labelOpts{maxLines: 1}).Layout),
			)
		}
	}
	// The ranges count the prefix too, as carets do.
	base := len([]rune(prefix))
	for i := range ranges {
		ranges[i][0] += base
		ranges[i][1] += base
	}
	spans := func(col color.NRGBA) []styledtext.SpanStyle {
		return []styledtext.SpanStyle{
			{Font: plain, Size: size, Color: p.TextSecondary, Content: prefix},
			{Font: plain, Size: size, Color: col, Content: string(txt)},
		}
	}
	row = append(row, layout.Flexed(1, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		const lineH = 21
		// The matches are the same text drawn again in green, clipped to
		// each match: one span keeps words whole when lines wrap.
		st := styledtext.Text(u.th.Shaper, spans(p.Text)...)
		st.LineHeight, st.LineHeightScale = lineH, 1
		carets := u.search.carets[:0]
		st.Carets = &carets
		body := record(gtx, func(gtx C) D { return st.Layout(gtx, nil) })
		u.search.carets = carets
		st.Styles, st.Carets = spans(p.Green), nil
		green := record(gtx, func(gtx C) D { return st.Layout(gtx, nil) })
		h := min(body.size.Y, gtx.Sp(unit.Sp(lines)*lineH))
		defer clip.Rect{Max: image.Pt(body.size.X, h)}.Push(gtx.Ops).Pop()
		body.at(gtx, 0, 0)
		for _, r := range matchRects(carets, ranges) {
			cl := clip.Rect(r).Push(gtx.Ops)
			green.at(gtx, 0, 0)
			cl.Pop()
		}
		return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
	}))
	return layout.Flex{}.Layout(gtx, row...)
}

// matchRects returns the boxes of the text between rune ranges, one per
// contiguous visual run a range covers, from the text's carets.
func matchRects(cs []styledtext.Caret, ranges [][2]int) []image.Rectangle {
	var out []image.Rectangle
	for _, rg := range ranges {
		for i := 0; i+1 < len(cs); i++ {
			a, b := cs[i], cs[i+1]
			if a.Top != b.Top || a.Run != b.Run || a.Rune >= b.Rune || a.Rune >= rg[1] || b.Rune <= rg[0] {
				continue
			}
			x0, x1 := min(a.X, b.X), max(a.X, b.X)
			if x1 <= x0 {
				continue
			}
			r := image.Rect(x0, a.Top, x1, a.Bottom)
			if n := len(out); n > 0 && out[n-1].Min.Y == r.Min.Y && out[n-1].Max.Y == r.Max.Y &&
				out[n-1].Min.X <= r.Max.X && r.Min.X <= out[n-1].Max.X {
				out[n-1] = out[n-1].Union(r)
				continue
			}
			out = append(out, r)
		}
	}
	return out
}

// matchRanges finds every place q appears in s, ignoring case and Arabic
// diacritics/tatweel like message search (model.SearchKey), as rune index
// ranges in s.
func matchRanges(s, q []rune) [][2]int {
	qf := make([]rune, 0, len(q))
	for _, r := range q {
		if !model.IsArabicSearchIgnored(r) {
			qf = append(qf, model.FoldRune(r))
		}
	}
	if len(qf) == 0 {
		return nil
	}
	type foldedRune struct {
		r   rune
		idx int
	}
	sf := make([]foldedRune, 0, len(s))
	for i, r := range s {
		if !model.IsArabicSearchIgnored(r) {
			sf = append(sf, foldedRune{r: model.FoldRune(r), idx: i})
		}
	}
	var out [][2]int
	for i := 0; i+len(qf) <= len(sf); {
		j := 0
		for j < len(qf) && sf[i+j].r == qf[j] {
			j++
		}
		if j == len(qf) {
			start := sf[i].idx
			end := sf[i+len(qf)-1].idx + 1
			for end < len(s) && model.IsArabicSearchIgnored(s[end]) {
				end++
			}
			out = append(out, [2]int{start, end})
			i += len(qf)
			continue
		}
		i++
	}
	return out
}

// membersHeaderRow is the group info's member count with a search
// button, which turns the row into a search field that filters the
// member list.
func (u *UI) membersHeaderRow(gtx C, count string) D {
	p := u.pal
	s := &u.info
	open, closeBtn := u.btn("info:membersearch"), u.btn("info:membersearch-close")
	if open.Clicked(gtx) {
		s.memberSearch = true
		s.memberQuery.SingleLine = true
		s.memberQuery.SetText("")
		u.requestFocus(&s.memberQuery)
	}
	if closeBtn.Clicked(gtx) {
		s.memberSearch = false
	}
	if !s.memberSearch {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, u.label(15, count, p.TextSecondary, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, open, icSearch, 40, 28, p.IconStrong) }),
		)
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D { return u.searchField(gtx, &s.memberQuery, "Search members") }),
		layout.Rigid(layout.Spacer{Width: 6}.Layout),
		layout.Rigid(func(gtx C) D { return u.iconButton(gtx, closeBtn, icClose, 40, 24, p.IconStrong) }),
	)
}

// filterMembers returns the members whose name contains q, ignoring case, or
// whose phone number matches it.
func filterMembers(ms []model.Member, q string) []model.Member {
	qr := []rune(trimSpace(q))
	if len(qr) == 0 {
		return ms
	}
	var out []model.Member
	for _, m := range ms {
		if len(matchRanges([]rune(plainText(memberTitle(m))), qr)) > 0 || phoneScore(m.Phone, q) > 0 {
			out = append(out, m)
		}
	}
	return out
}
