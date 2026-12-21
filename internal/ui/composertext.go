package ui

import (
	"image"
	"image/color"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/image/math/fixed"

	"github.com/chomosuke9/wazzapclients/internal/command"
)

// The composer shows WhatsApp formatting as you type: *bold*, _italic_,
// ~strike~ and code in their style, with the marks faded. widget.Editor
// paints all its text in one color and one font, so it paints none (its
// text is transparent) and paintComposerText draws the text, glyph for
// glyph where the editor placed it. Bold and italic must keep the regular
// glyphs' advances, or the caret and selection would no longer match the
// text: bold is the outline painted twice a fraction of a pixel apart, and
// italic the regular glyphs slanted.

// Per-byte flags of the composer text, beside the textStyle bits.
const (
	cCommand = 1 << 5 // a slash command's name
	cMark    = 1 << 6 // a formatting mark
	cMention = 1 << 7 // a picked @mention
)

// richEdit is what paintRichText keeps of an editor whose text it draws:
// the composer's, or another box that takes WhatsApp's formatting (the
// status reply box).
type richEdit struct {
	richFor      string
	richFlags    []uint8
	richGlyphs   []text.Glyph
	richRegions  []widget.Region
	richRun      []text.Glyph
	caretKey     [3]int // selection and length, to restart the blink
	caretSince   time.Time
	caretFocused bool
	// composer is set for the composer's, which also shows mentions and
	// slash commands.
	composer bool
	// The text's color and the marks', for the frame being drawn.
	col, mark color.NRGBA
}

// formatted reports whether txt has formatting to draw: marks, lists or
// quotes.
func formatted(txt string) bool {
	return strings.ContainsAny(txt, "*_~`") || strings.HasPrefix(txt, "- ") || strings.Contains(txt, "\n- ") ||
		strings.HasPrefix(txt, "> ") || strings.Contains(txt, "\n> ")
}

// composerRich reports whether the composer text needs paintComposerText.
func (u *UI) composerRich(txt string) bool {
	return formatted(txt) || len(u.mentionRanges(txt)) > 0 || u.commandName(txt) > 0 || linkRe.MatchString(txt)
}

// markLinks flags the links of txt outside code to show in green, as
// WhatsApp's composer does (with the mentions' flag: they share the color).
func markLinks(txt string, fl []uint8) {
	for _, loc := range linkRe.FindAllStringIndex(txt, -1) {
		end := loc[0] + len(trimLink(txt[loc[0]:loc[1]]))
		for j := loc[0]; j < end; j++ {
			if fl[j]&(uint8(styleMono)|uint8(styleCode)|cMark) == 0 {
				fl[j] |= cMention
			}
		}
	}
}

// quoteAt reports whether the byte at i of txt starts a quoted line: "> "
// at the start of a line, outside a code block.
func quoteAt(txt string, fl []uint8, i int) bool {
	return strings.HasPrefix(txt[i:], "> ") && (i == 0 || txt[i-1] == '\n') && fl[i]&uint8(styleMono) == 0
}

// layoutRichEditor lays out an editor other than the composer, drawing
// WhatsApp's formatting over it as the composer does: e's text color is
// the text's, its hint color the marks'.
func (u *UI) layoutRichEditor(gtx C, e material.EditorStyle, r *richEdit) D {
	txt := e.Editor.Text()
	if !formatted(txt) {
		return e.Layout(gtx)
	}
	r.col, r.mark = e.Color, e.HintColor
	e.Color = color.NRGBA{}
	d := e.Layout(gtx)
	u.paintRichText(gtx, r, e, txt, d.Size)
	return d
}

// bulletAt reports whether the byte at i of txt is a list item's "-" or
// "*": at the start of a line, before a space. fl are the text's flags
// (a line of a code block isn't a list).
func bulletAt(txt string, fl []uint8, i int) bool {
	return i+1 < len(txt) && (txt[i] == '-' || txt[i] == '*') && txt[i+1] == ' ' &&
		(i == 0 || txt[i-1] == '\n') && fl[i]&uint8(styleMono) == 0
}

// commandName returns the length in bytes of the "/name" of a slash
// command that can run in the open chat at the start of txt, or 0.
func (u *UI) commandName(txt string) int {
	c := u.selected
	if !u.slash.on || !strings.HasPrefix(txt, "/") || c == nil || u.postingStatus() {
		return 0
	}
	n := strings.IndexFunc(txt, unicode.IsSpace)
	if n < 0 {
		n = len(txt)
	}
	if cmd := command.Lookup(txt[1:n]); cmd == nil || cmd.Group && !c.IsGroup || !u.commandOn(cmd) {
		return 0
	}
	return n
}

// composerFlags returns the style of each byte of the composer's txt,
// cached for the last text.
func (u *UI) composerFlags(txt string) []uint8 { return u.richFlags(&u.conv.richEdit, txt) }

// richFlags returns the style of each byte of txt, cached in c for the
// last text.
func (u *UI) richFlags(c *richEdit, txt string) []uint8 {
	if c.richFor == txt && c.richFlags != nil {
		return c.richFlags
	}
	fl := make([]uint8, len(txt))
	parts := strings.Split(txt, "```")
	off := 0
	for i, p := range parts {
		if i > 0 {
			// The fence before part i opens a block (closed unless it's the
			// last) or closes one.
			if i%2 == 0 || i < len(parts)-1 {
				for j := off - 3; j < off; j++ {
					fl[j] = cMark
				}
			}
		}
		switch {
		case i%2 == 1 && i < len(parts)-1:
			for j := off; j < off+len(p); j++ {
				fl[j] = uint8(styleMono)
			}
		case i%2 == 1: // an unterminated block: the fence is text
			markInline(txt[off-3:off+len(p)], off-3, 0, fl)
		default:
			markInline(p, off, 0, fl)
		}
		off += len(p) + 3
	}
	if !c.composer {
		c.richFor, c.richFlags = txt, fl
		return fl
	}
	// Mentions, from rune to byte offsets.
	if rs := u.mentionRanges(txt); len(rs) > 0 {
		ri := 0
		for bi := range txt {
			for _, r := range rs {
				if ri >= r[0] && ri < r[1] {
					_, n := utf8.DecodeRuneInString(txt[bi:])
					for j := bi; j < bi+n; j++ {
						fl[j] |= cMention
					}
				}
			}
			ri++
		}
	}
	for i := range u.commandName(txt) {
		fl[i] |= cCommand
	}
	markLinks(txt, fl)
	c.richFor, c.richFlags = txt, fl
	return fl
}

// markInline flags the marks and styled text of s, at offset base of the
// whole text, the way parseInline parses it.
func markInline(s string, base int, style textStyle, fl []uint8) {
	fill := func(a, b int, st textStyle) {
		for j := a; j < b; j++ {
			fl[base+j] = uint8(st)
		}
	}
	start := 0
	for i := 0; i < len(s); i++ {
		st, ok := markerStyle[s[i]]
		if !ok || style&st != 0 {
			continue
		}
		if i > 0 {
			if r, _ := utf8.DecodeLastRuneInString(s[:i]); isWordRune(r) {
				continue
			}
		}
		if i+1 >= len(s) || s[i+1] == ' ' || s[i+1] == '\n' {
			continue
		}
		j := closingMarker(s, i)
		if j < 0 {
			continue
		}
		fill(start, i, style)
		fl[base+i] = cMark
		if st == styleCode {
			fill(i+1, j, style|st)
		} else {
			markInline(s[i+1:j], base+i+1, style|st, fl)
		}
		fl[base+j] = cMark
		start = j + 1
		i = j
	}
	fill(start, len(s), style)
}

// paintComposerText draws the composer's text with its formatting, and
// its caret, over the editor laid out with e in gtx, of size sz.
func (u *UI) paintComposerText(gtx C, e material.EditorStyle, txt string, sz image.Point) {
	c := &u.conv.richEdit
	c.composer, c.col, c.mark = true, u.pal.Text, u.pal.ComposerHint
	u.paintRichText(gtx, c, e, txt, sz)
}

// paintRichText draws an editor's text with its formatting, and its caret,
// over the editor laid out with e in gtx, of size sz.
func (u *UI) paintRichText(gtx C, c *richEdit, e material.EditorStyle, txt string, sz image.Point) {
	ed := e.Editor
	fl := u.richFlags(c, txt)
	sh := u.th.Shaper
	em := float32(gtx.Sp(e.TextSize))
	sh.LayoutString(text.Parameters{
		Font:             e.Font,
		PxPerEm:          fixed.I(gtx.Sp(e.TextSize)),
		Alignment:        e.Editor.Alignment,
		MaxWidth:         gtx.Constraints.Max.X,
		MinWidth:         gtx.Constraints.Min.X,
		Locale:           gtx.Locale,
		LineHeight:       fixed.I(gtx.Sp(e.LineHeight)),
		LineHeightScale:  e.LineHeightScale,
		DisableSpaceTrim: true,
		AutoDirection:    e.Editor.AutoDirection,
	}, txt)
	// Shape it all first: the editor may be scrolled, which shows in
	// where it puts the caret compared to where the caret's rune is here.
	caret, _ := ed.Selection()
	glyphs := c.richGlyphs[:0]
	caretAt := image.Point{-1, -1}
	ri := 0
	for {
		g, ok := sh.NextGlyph()
		if !ok {
			break
		}
		if ri >= caret && caretAt.Y < 0 {
			caretAt = image.Pt(g.X.Round(), int(g.Y))
		}
		glyphs = append(glyphs, g)
		if g.Flags&text.FlagClusterBreak != 0 {
			ri += int(g.Runes)
		}
	}
	c.richGlyphs = glyphs
	if len(glyphs) == 0 {
		return
	}
	viewY := ed.CaretCoords().Round().Y
	if caretAt.Y < 0 { // after the last rune
		g := glyphs[len(glyphs)-1]
		caretAt = image.Pt((g.X + g.Advance).Round(), int(g.Y))
		if strings.HasSuffix(txt, "\n") {
			// The caret is on the empty line after it: compare the
			// line break itself instead.
			if rs := ed.Regions(ri-1, ri, c.richRegions[:0]); len(rs) > 0 {
				c.richRegions = rs
				viewY = rs[0].Bounds.Max.Y - rs[0].Baseline
			}
		}
	}
	scroll := caretAt.Y - viewY
	asc, desc := glyphs[0].Ascent.Ceil(), glyphs[0].Descent.Ceil()
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()

	run := c.richRun[:0]
	var runFl uint8
	var runQuote, quote bool
	flush := func() {
		if len(run) > 0 {
			u.paintComposerRun(gtx, c, run, runFl, runQuote, scroll, em)
		}
		run = run[:0]
	}
	bi := 0 // byte offset of the cluster's first rune
	cs := 0 // index of the cluster's first glyph
	for i, g := range glyphs {
		if g.Flags&text.FlagClusterBreak == 0 {
			continue
		}
		f := uint8(0)
		if bi < len(fl) {
			f = fl[bi]
		}
		if bi < len(txt) && (bi == 0 || txt[bi-1] == '\n') {
			quote = quoteAt(txt, fl, bi)
		}
		if len(run) > 0 && (f != runFl || quote != runQuote || run[0].Y != g.Y || (run[0].Flags&text.FlagTowardOrigin) != (g.Flags&text.FlagTowardOrigin)) {
			flush()
		}
		if quote && bi < len(txt) && txt[bi] == '>' && (bi == 0 || txt[bi-1] == '\n') {
			// A quote's ">" shows as the bar it will be sent with.
			flush()
			g0 := glyphs[cs]
			x := (g0.X + (g.X+g.Advance-g0.X)/2).Round()
			bw := max(2, gtx.Dp(3))
			y := int(g.Y) - scroll
			fillRRect(gtx, image.Rect(x-bw/2, y-int(em*0.85+0.5), x-bw/2+bw, y+int(em*0.25+0.5)), bw/2, c.mark)
		} else if bulletAt(txt, fl, bi) {
			// A list item's dash shows as the bullet it will be sent as.
			flush()
			g0 := glyphs[cs]
			x := (g0.X + (g.X+g.Advance-g0.X)/2).Round()
			fillCircle(gtx, image.Pt(x, int(g.Y)-scroll-int(em*0.34+0.5)), max(1, int(em*0.15+0.5)), c.col)
		} else {
			runFl, runQuote = f, quote
			run = append(run, glyphs[cs:i+1]...)
		}
		cs = i + 1
		for range g.Runes {
			if bi < len(txt) {
				_, n := utf8.DecodeRuneInString(txt[bi:])
				bi += n
			}
		}
	}
	flush()
	c.richRun = run

	u.paintComposerCaret(gtx, c, ed, asc, desc)
}

// paintComposerRun draws glyphs of one line that share their flags f.
func (u *UI) paintComposerRun(gtx C, c *richEdit, run []text.Glyph, f uint8, quote bool, scroll int, em float32) {
	p := u.pal
	sh := u.th.Shaper
	g0 := run[0]
	origin := float32(g0.X) / 64
	left, right := g0.X.Floor(), (g0.X + g0.Advance).Ceil()
	for _, g := range run[1:] {
		left = min(left, g.X.Floor())
		right = max(right, (g.X + g.Advance).Ceil())
	}
	base := int(g0.Y) - scroll
	col := c.col
	switch {
	case f&cMark != 0:
		col = c.mark
	case quote:
		col = mix(c.col, c.mark, 0.45) // a quote's text is grayed, as WhatsApp shows it
	case f&cMention != 0:
		col = p.Green
	}
	st := textStyle(f &^ (cMark | cMention | cCommand))
	if f&cMark != 0 {
		st = 0
	}
	if f&cCommand != 0 {
		// A command's name is bold, on a chip.
		st = styleBold
		pad := gtx.Dp(3)
		r := image.Rect(left-pad, base-int(em*0.98+0.5), right+pad, base+int(em*0.3+0.5))
		fillRRect(gtx, r, gtx.Dp(5), p.CodeBg)
	}
	if st&(styleCode|styleMono) != 0 {
		r := image.Rect(left, base-int(em*0.98+0.5), right, base+int(em*0.26+0.5))
		fillRRect(gtx, r, gtx.Dp(4), p.CodeBg)
	}
	path := sh.Shape(run)
	draw := func(dx float32) {
		tr := f32.AffineId().Offset(f32.Pt(origin+dx, float32(base)))
		if st&styleItalic != 0 {
			// Slant around the baseline: x moves right as y goes up.
			tr = f32.AffineId().Shear(f32.Point{}, -0.2, 0).Offset(f32.Pt(origin+dx, float32(base)))
		}
		t := op.Affine(tr).Push(gtx.Ops)
		cl := clip.Outline{Path: path}.Op().Push(gtx.Ops)
		paint.ColorOp{Color: col}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		cl.Pop()
		if dx == 0 {
			if call := sh.Bitmaps(run); call != (op.CallOp{}) {
				call.Add(gtx.Ops)
			}
		}
		t.Pop()
	}
	draw(0)
	if st&styleBold != 0 {
		draw(max(0.7, em*0.045))
	}
	if st&styleStrike != 0 {
		y := base - int(em*0.3+0.5)
		fillRect(gtx, image.Rect(left, y, right, y+max(1, gtx.Dp(1))), col)
	}
}

// paintComposerCaret draws the caret the editor's transparent text color
// hides, blinking as the editor's would: steadily for 10 s after it moves.
func (u *UI) paintComposerCaret(gtx C, c *richEdit, ed *widget.Editor, asc, desc int) {
	if !gtx.Focused(ed) {
		c.caretFocused = false
		return
	}
	a, b := ed.Selection()
	key := [3]int{a, b, ed.Len()}
	if key != c.caretKey || !c.caretFocused {
		c.caretKey, c.caretSince = key, gtx.Now
	}
	c.caretFocused = true
	const blink = time.Second
	dt := gtx.Now.Sub(c.caretSince)
	if dt < 10*time.Second {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(blink/2 - dt%(blink/2))})
	}
	if dt < 10*time.Second && dt%blink >= blink/2 {
		return
	}
	pt := ed.CaretCoords().Round()
	hw := max(gtx.Dp(1)/2, 1)
	fillRect(gtx, image.Rect(pt.X-hw, pt.Y-asc, pt.X+hw, pt.Y+desc), c.col)
}

// A list in the composer: Shift+Enter (or Enter, when it adds a line) on a
// list item's line starts the next item, "- " or the next number, as
// WhatsApp does; on an item still empty it ends the list instead.

// listMarker returns the list marker line starts with ("- ", "* " or
// "12. ") and the marker of the item after it, or "".
func listMarker(line string) (marker, next string) {
	if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
		return line[:2], line[:2]
	}
	if m := numberedRe.FindString(line); m != "" {
		n := 0
		for _, d := range m[:len(m)-2] {
			n = n*10 + int(d-'0')
		}
		return m, itoa(n+1) + ". "
	}
	return "", ""
}

// listKeys reads the keys that add a line to the composer before it does.
func (u *UI) listKeys(gtx C) {
	ed := &u.conv.composer
	f := key.Filter{Focus: ed, Name: key.NameReturn, Required: key.ModShift}
	if !ed.Submit {
		f.Required, f.Optional = 0, key.ModShift
	}
	g := f
	g.Name = key.NameEnter
	for {
		ev, ok := gtx.Event(f, g)
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			u.composerNewLine()
		}
	}
}

// composerNewLine adds a line at the composer's caret, continuing or
// ending the list it is in.
func (u *UI) composerNewLine() {
	ed := &u.conv.composer
	a, b := ed.Selection()
	rs := []rune(ed.Text())
	if a != b || a > len(rs) {
		ed.Insert("\n")
		return
	}
	start, end := a, a
	for start > 0 && rs[start-1] != '\n' {
		start--
	}
	for end < len(rs) && rs[end] != '\n' {
		end++
	}
	line := string(rs[start:end])
	marker, next := listMarker(line)
	inCode := strings.Count(string(rs[:start]), "```")%2 == 1
	switch {
	case marker == "" || inCode || a-start < len(marker):
		ed.Insert("\n")
	case trimSpace(line[len(marker):]) == "":
		ed.SetCaret(start, end) // an empty item: the list ends here
		ed.Insert("")
	default:
		ed.Insert("\n" + next)
	}
}
