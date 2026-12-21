package ui

import (
	"image"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"golang.org/x/image/math/fixed"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

func TestHitCaretRTLAndMixedBiDi(t *testing.T) {
	// Line 0 (y=0..20): RTL run 0 (runes 0..2 at X 20..0)
	// Line 1 (y=20..40): RTL run 1 (runes 3..5 at X 60..40), LTR run 2 (runes 5..7 at X 20..40), RTL run 3 (runes 7..9 at X 20..0)
	carets := []styledtext.Caret{
		{Rune: 0, X: 20, Top: 0, Bottom: 20, TowardOrigin: true, Run: 0},
		{Rune: 1, X: 10, Top: 0, Bottom: 20, TowardOrigin: true, Run: 0},
		{Rune: 2, X: 0, Top: 0, Bottom: 20, TowardOrigin: true, Run: 0},

		{Rune: 3, X: 60, Top: 20, Bottom: 40, TowardOrigin: true, Run: 1},
		{Rune: 4, X: 50, Top: 20, Bottom: 40, TowardOrigin: true, Run: 1},
		{Rune: 5, X: 40, Top: 20, Bottom: 40, TowardOrigin: true, Run: 1},
		{Rune: 5, X: 20, Top: 20, Bottom: 40, TowardOrigin: false, Run: 2},
		{Rune: 6, X: 30, Top: 20, Bottom: 40, TowardOrigin: false, Run: 2},
		{Rune: 7, X: 40, Top: 20, Bottom: 40, TowardOrigin: false, Run: 2},
		{Rune: 7, X: 20, Top: 20, Bottom: 40, TowardOrigin: true, Run: 3},
		{Rune: 8, X: 10, Top: 20, Bottom: 40, TowardOrigin: true, Run: 3},
		{Rune: 9, X: 0, Top: 20, Bottom: 40, TowardOrigin: true, Run: 3},
	}
	for _, tt := range []struct {
		name string
		pt   image.Point
		want int
	}{
		{"line0 first RTL char", image.Pt(15, 10), 0},
		{"line0 second RTL char", image.Pt(5, 10), 1},
		{"line0 beyond left", image.Pt(-5, 10), 1},
		{"line0 beyond right", image.Pt(25, 10), 0},
		{"line1 beyond right snaps to line1 start rune 3", image.Pt(80, 30), 3},
		{"line1 embedded LTR char", image.Pt(25, 30), 5},
		{"line1 trailing RTL char", image.Pt(5, 30), 8},
		{"line1 beyond left snaps to last char", image.Pt(-10, 30), 8},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := hitCaret(carets, tt.pt, true); got != tt.want {
				t.Errorf("hitCaret(%v, true) = %d, want %d", tt.pt, got, tt.want)
			}
		})
	}

	// Selection across BiDi run boundaries must cover [10..50] without gaps
	// or over-extension beyond the selected clusters.
	got := selectionRects(carets, 4, 8)
	var union image.Rectangle
	for _, r := range got {
		union = union.Union(r)
	}
	wantUnion := image.Rect(10, 20, 50, 40)
	if union != wantUnion {
		t.Fatalf("selectionRects(4, 8) = %v (union %v), want union %v", got, union, wantUnion)
	}
	// Disjoint partial selection across non-adjacent runs stays separate.
	disjoint := selectionRects([]styledtext.Caret{
		{Rune: 0, X: 100, Top: 0, Bottom: 20, TowardOrigin: true, Run: 0},
		{Rune: 1, X: 80, Top: 0, Bottom: 20, TowardOrigin: true, Run: 0},
		{Rune: 1, X: 0, Top: 0, Bottom: 20, TowardOrigin: false, Run: 1},
		{Rune: 2, X: 20, Top: 0, Bottom: 20, TowardOrigin: false, Run: 1},
	}, 0, 2)
	wantDisjoint := []image.Rectangle{
		image.Rect(80, 0, 100, 20),
		image.Rect(0, 0, 20, 20),
	}
	if !reflect.DeepEqual(disjoint, wantDisjoint) {
		t.Fatalf("disjoint BiDi selectionRects = %v, want %v", disjoint, wantDisjoint)
	}
}

func TestArabicDiacriticsAndLigatures(t *testing.T) {
	sh := newShaper()

	// 1. Lam-Alef ligatures must form single ligature glyphs (fewer glyphs than runes).
	ligatures := []string{"لا", "لأ", "لإ", "لآ"}
	for _, lig := range ligatures {
		sh.LayoutString(text.Parameters{
			Font:     font.Font{Typeface: typeface},
			PxPerEm:  fixed.I(24),
			MaxWidth: 400,
			Locale:   system.Locale{Language: "ar", Direction: system.RTL},
		}, lig)
		glyphCount := 0
		for _, ok := sh.NextGlyph(); ok; _, ok = sh.NextGlyph() {
			glyphCount++
		}
		if glyphCount != 1 {
			t.Errorf("ligature %q shaped into %d glyphs, want 1", lig, glyphCount)
		}
	}

	// 2. Diacritics (tashkeel) must attach via GPOS with zero advance and
	// positive XOffset placed within the base glyph's horizontal span.
	sh.LayoutString(text.Parameters{
		Font:     font.Font{Typeface: typeface},
		PxPerEm:  fixed.I(32),
		MaxWidth: 800,
		Locale:   system.Locale{Language: "ar", Direction: system.RTL},
	}, "الْحَمْدُ لِلَّهِ رَبِّ")
	var marks int
	var prevBase text.Glyph
	for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
		if g.Advance > 0 {
			prevBase = g
		} else if g.Bounds.Max.X > g.Bounds.Min.X {
			marks++
			// With the +g.Offset.X fix in Gio, the mark's drawn position
			// (prevBase.X + g.Offset.X) must fall near its base glyph.
			markMin := g.X + g.Offset.X + g.Bounds.Min.X
			markMax := g.X + g.Offset.X + g.Bounds.Max.X
			baseMin := prevBase.X - fixed.I(4)
			baseMax := prevBase.X + prevBase.Advance + fixed.I(4)
			if markMax < baseMin || markMin > baseMax {
				t.Errorf("diacritic mark [%v..%v] detached from base [%v..%v]",
					markMin, markMax, baseMin, baseMax)
			}
		}
	}
	if marks < 6 {
		t.Errorf("expected at least 6 shaped diacritic marks, got %d", marks)
	}
}

func TestArabicMultilineNarrowBubblesAndFormatting(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	now := testNow()

	cases := []struct {
		name string
		text string
	}{
		{"pure Arabic", "السلام عليكم ورحمة الله وبركاته"},
		{"pure English", "Hello world, this is a pure English message."},
		{"mixed paragraphs", "الأرقام: 12345 و ١٢٣٤٥ (ممتاز!)\nEnglish paragraph followed by Arabic: مرحبا world!"},
		{"formatted Arabic", "رسالة مع *نص عريض* و _نص مائل_ و ~مشطوب~ و `code` ورابط https://example.com/test 👋"},
		{"Arabic quote and list", "> اقتباس عربي طويل\n- العنصر الأول\n- العنصر الثاني"},
		{"diacritics and ligatures", "الْحَمْدُ لِلَّهِ رَبِّ الْعَالَمِينَ — لا، لأ، لإ، لآ"},
	}

	var ops op.Ops
	for _, maxW := range []int{160, 220, 320} {
		for _, tc := range cases {
			ops.Reset()
			gtx := layout.Context{
				Ops:         &ops,
				Now:         now,
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Constraints{Max: image.Pt(maxW, 1<<20)},
			}
			orig := tc.text
			dims := u.layoutRich(gtx, tc.text, 15, u.pal.Text, u.pal.TextSecondary, richOpts{links: "test"})
			if tc.text != orig {
				t.Fatalf("%s: layoutRich modified input string", tc.name)
			}
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Errorf("%s at width %d: empty dims %v", tc.name, maxW, dims.Size)
			}
			if dims.Size.X > maxW+4 {
				t.Errorf("%s at width %d: overflowed maxW (%d)", tc.name, maxW, dims.Size.X)
			}
		}
	}
}

func TestArabicTextSelectionAndCopyPreservesLogicalOrder(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	now := testNow()
	const msgText = "مرحبا بالعالم اختبار التحديد والنسخ"
	var ops op.Ops
	var r input.Router
	frame := func() {
		ops.Reset()
		u.Layout(layout.Context{
			Ops:         &ops,
			Now:         now,
			Source:      r.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1100, 700)),
		})
		r.Frame(&ops)
		now = now.Add(10 * time.Millisecond)
	}
	for range 20 {
		frame()
	}
	target := u.msgs[len(u.msgs)-1]
	target.Text = msgText
	for range 10 {
		frame()
	}

	// Click the last message bubble (matching TestSelectText's probe in "rina").
	start := now
	ev := func(k pointer.Kind, p f32.Point, b pointer.Buttons) {
		r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Position: p, Buttons: b, Time: now.Sub(start)})
		frame()
	}
	probe := f32.Pt(560, 590)
	ev(pointer.Press, probe, pointer.ButtonPrimary)
	ev(pointer.Release, probe, 0)
	if u.textSel.id != target.ID || len(u.textSel.carets) == 0 {
		t.Fatalf("failed to click Arabic message bubble (sel=%q, want=%q, plain=%q, carets=%d)", u.textSel.id, target.ID, string(u.textSel.plain), len(u.textSel.carets))
	}
	off := probe.Sub(pointF(u.textSel.lastPos))
	plain := string(u.textSel.plain)
	if plain != msgText {
		t.Fatalf("stored plain text = %q, want %q", plain, msgText)
	}

	// Drag from logical start of "بالعالم" to logical end of "اختبار".
	at := func(runeIdx int) f32.Point {
		for _, c := range u.textSel.carets {
			if c.Rune == runeIdx {
				return f32.Pt(float32(c.X), float32(c.Top+c.Bottom)/2).Add(off)
			}
		}
		t.Fatalf("no caret at rune %d", runeIdx)
		return f32.Point{}
	}
	startIdx := utf8.RuneCountInString("مرحبا ")
	endIdx := utf8.RuneCountInString("مرحبا بالعالم اختبار")
	now = now.Add(time.Second)
	from, to := at(startIdx), at(endIdx)
	// In RTL, logical end is visually to the LEFT of logical start.
	if to.X >= from.X {
		t.Errorf("expected RTL drag from right (%v) to left (%v)", from.X, to.X)
	}
	ev(pointer.Move, from, 0)
	ev(pointer.Press, from, pointer.ButtonPrimary)
	ev(pointer.Move, to, pointer.ButtonPrimary)
	ev(pointer.Release, to, 0)

	const wantSel = "بالعالم اختبار"
	if got := u.textSel.selected(target.ID); got != wantSel {
		t.Fatalf("selected Arabic text = %q, want %q", got, wantSel)
	}
	// Verify Ctrl+C copies the exact logical Arabic string without reversing.
	r.Queue(key.Event{Name: "C", Modifiers: key.ModShortcut, State: key.Press})
	frame()
	if u.textSel.selected(target.ID) != wantSel {
		t.Errorf("selection changed after Ctrl+C")
	}
}

func TestArabicEditorNavigationEditingPasteAndCaretHit(t *testing.T) {
	sh := newShaper()
	var ed widget.Editor
	ed.AutoDirection = true
	ed.SetText("مرحبا بالعالم\nHello world")

	var ops op.Ops
	var r input.Router
	now := testNow()
	wantFocus := true
	layoutEd := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Now:         now,
			Source:      r.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(300, 100)),
			Locale:      system.Locale{Language: "en-US", Direction: system.LTR},
		}
		if wantFocus {
			gtx.Execute(key.FocusCmd{Tag: &ed})
			wantFocus = false
		}
		var textMat, selMat op.CallOp
		ed.Layout(gtx, sh, font.Font{Typeface: typeface}, 16, textMat, selMat)
		r.Frame(&ops)
		now = now.Add(16 * time.Millisecond)
	}
	layoutEd()
	ed.SetCaret(0, 0)
	layoutEd()

	// Paragraph 1 is RTL ("مرحبا بالعالم"): caret 0 must be right-aligned.
	c0 := ed.CaretCoords()
	if c0.X < 250 {
		t.Errorf("RTL paragraph caret 0 X = %.1f, expected near right edge of 300px editor", c0.X)
	}

	// Pressing LeftArrow in an RTL paragraph moves logically forward (+1 rune, visually left).
	r.Queue(key.Event{Name: key.NameLeftArrow, State: key.Press})
	layoutEd()
	start, end := ed.Selection()
	if start != 1 || end != 1 {
		t.Fatalf("after LeftArrow in RTL paragraph: selection = (%d,%d), want (1,1)", start, end)
	}
	c1 := ed.CaretCoords()
	if c1.X >= c0.X {
		t.Errorf("caret should move visually left on LeftArrow in RTL: c0.X=%.1f c1.X=%.1f", c0.X, c1.X)
	}

	// Shift+LeftArrow extends selection logically forward; SelectedText preserves logical order.
	r.Queue(
		key.Event{Name: key.NameLeftArrow, Modifiers: key.ModShift, State: key.Press},
		key.Event{Name: key.NameLeftArrow, Modifiers: key.ModShift, State: key.Press},
	)
	layoutEd()
	if got := ed.SelectedText(); got != "رح" {
		t.Errorf("SelectedText after Shift+Left = %q, want %q", got, "رح")
	}

	// Paste/insert Arabic text replaces selection without reversing stored content.
	ed.Insert("س")
	layoutEd()
	if got := ed.Text(); !strings.HasPrefix(got, "مسبا بالعالم\nHello world") {
		t.Errorf("after edit Text() = %q", got)
	}

	// Backspace deletes logically before caret.
	r.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press})
	layoutEd()
	if got := ed.Text(); !strings.HasPrefix(got, "مبا بالعالم\nHello world") {
		t.Errorf("after Backspace Text() = %q", got)
	}

	// Move to paragraph 2 ("Hello world", LTR): RightArrow must move forward (+1).
	para2 := utf8.RuneCountInString("مبا بالعالم\n")
	ed.SetCaret(para2, para2)
	layoutEd()
	cLtr0 := ed.CaretCoords()
	if cLtr0.X > 10 {
		t.Errorf("LTR paragraph 2 caret start X = %.1f, want near left edge", cLtr0.X)
	}
	r.Queue(key.Event{Name: key.NameRightArrow, State: key.Press})
	layoutEd()
	if s, _ := ed.Selection(); s != para2+1 {
		t.Errorf("RightArrow in LTR paragraph 2 moved to %d, want %d", s, para2+1)
	}

	// Verify composerCaretAt maps right edge of RTL rune 0 to caret 0 and left edge to caret 1.
	ed.SetText("مرحبا")
	layoutEd()
	rs := ed.Regions(0, 1, nil)
	if len(rs) != 1 {
		t.Fatalf("expected 1 region for rune 0, got %d", len(rs))
	}
	midY := (rs[0].Bounds.Min.Y + rs[0].Bounds.Max.Y) / 2
	if got := composerCaretAt(&ed, image.Pt(rs[0].Bounds.Max.X, midY), image.Pt(300, 100)); got != 0 {
		t.Errorf("composerCaretAt(right edge of RTL rune 0) = %d, want 0", got)
	}
	if got := composerCaretAt(&ed, image.Pt(rs[0].Bounds.Min.X, midY), image.Pt(300, 100)); got != 1 {
		t.Errorf("composerCaretAt(left edge of RTL rune 0) = %d, want 1", got)
	}
}

func TestArabicNotificationPreservesText(t *testing.T) {
	nt := newNotifyTest(t)
	nt.n.setChats([]*model.Chat{
		{ID: "ar@lid", Name: "أحمد محمد"},
		{ID: "arg@g.us", Name: "فريق التطوير", IsGroup: true},
	})
	nt.receive("ar@lid", "", "مرحباً! هل وصلت الرسالة؟ 😊")
	nt.receive("arg@g.us", "سارة", "تم رفع التحديث بنجاح")
	got := nt.flush(t)
	if len(got) != 2 {
		t.Fatalf("got %d notifications, want 2", len(got))
	}
	if got[0].Title != "أحمد محمد" || got[0].Body != "مرحباً! هل وصلت الرسالة؟ 😊" {
		t.Errorf("1:1 Arabic notification = %+v", got[0])
	}
	if got[1].Title != "فريق التطوير" || got[1].Body != "سارة: تم رفع التحديث بنجاح" {
		t.Errorf("group Arabic notification = %+v", got[1])
	}
}

func TestArabicWindowsDisplayScales(t *testing.T) {
	now := testNow()
	for _, scale := range []float32{1.0, 1.25, 1.5, 2.0} {
		t.Run(strings.TrimRight(strings.TrimRight(
			func() string {
				switch scale {
				case 1.0:
					return "100pct"
				case 1.25:
					return "125pct"
				case 1.5:
					return "150pct"
				default:
					return "200pct"
				}
			}(), ""), ""), func(t *testing.T) {
			u := New(mock.New())
			u.Start(func() {})
			arChat := &model.Chat{
				ID:   "scale-ar@lid",
				Name: "أحمد محمد",
				Last: &model.Message{ID: "s-last", ChatID: "scale-ar@lid", Text: "مرحباً بالعالم! 123 😊", Time: now},
			}
			u.chats = append([]*model.Chat{arChat}, u.chats...)
			u.selected = arChat
			u.msgs = []*model.Message{
				{ID: "s-1", ChatID: arChat.ID, Time: now, Text: "الْحَمْدُ لِلَّهِ — *عريض* و _مائل_ و https://example.com"},
				{ID: "s-2", ChatID: arChat.ID, FromMe: true, Receipt: model.Read, Time: now, Text: "مرحبا\nHello world!"},
			}
			u.conv.composer.SetText("اختبار الكتابة مع English 123")

			w, h := int(1000*scale), int(640*scale)
			win, err := headless.NewWindow(w, h)
			if err != nil {
				t.Skipf("headless window unavailable: %v", err)
			}
			defer win.Release()
			var ops op.Ops
			for range 4 {
				ops.Reset()
				u.Layout(layout.Context{
					Ops:         &ops,
					Now:         now,
					Metric:      unit.Metric{PxPerDp: scale, PxPerSp: scale},
					Constraints: layout.Exact(image.Pt(w, h)),
				})
				now = now.Add(20 * time.Millisecond)
			}
			if err := win.Frame(&ops); err != nil {
				t.Fatalf("scale %.2f Frame failed: %v", scale, err)
			}
			img := image.NewRGBA(image.Rect(0, 0, w, h))
			if err := win.Screenshot(img); err != nil {
				t.Fatalf("scale %.2f Screenshot failed: %v", scale, err)
			}
			// Sanity check: rendered frame is non-blank.
			nonZero := 0
			for i := 0; i < len(img.Pix); i += 64 {
				if img.Pix[i] != 0 || img.Pix[i+1] != 0 || img.Pix[i+2] != 0 {
					nonZero++
				}
			}
			if nonZero == 0 {
				t.Errorf("scale %.2f rendered blank image", scale)
			}
		})
	}
}

func TestArabicSearchNormalizationAndHighlight(t *testing.T) {
	if got, want := model.SearchKey("أحمد السَّلامُ سارة مصطفى كبـــير"), model.SearchKey("احمد السلام ساره مصطفي كبير"); got != want {
		t.Errorf("SearchKey Arabic normalization mismatch:\n got: %q\nwant: %q", got, want)
	}

	txt := []rune("مرحباً سَلَامٌ يا أحمد")
	rgs := matchRanges(txt, []rune("سلام"))
	if len(rgs) != 1 {
		t.Fatalf("matchRanges for 'سلام' on vocalized Arabic = %v, want 1 match", rgs)
	}
	matched := string(txt[rgs[0][0]:rgs[0][1]])
	if matched != "سَلَامٌ" {
		t.Errorf("matched highlight slice = %q, want %q (including trailing tanwin)", matched, "سَلَامٌ")
	}

	rgs2 := matchRanges(txt, []rune("احمد"))
	if len(rgs2) != 1 || string(txt[rgs2[0][0]:rgs2[0][1]]) != "أحمد" {
		t.Errorf("matchRanges for 'احمد' = %v, want match on 'أحمد'", rgs2)
	}

	if nameScore("أحمد محمود", foldRunes("احمد")) <= 0 {
		t.Error("nameScore failed to match 'أحمد محمود' with query 'احمد'")
	}
	if nameScore("سارة علي", foldRunes("ساره")) <= 0 {
		t.Error("nameScore failed to match 'سارة علي' with query 'ساره'")
	}
	if nameScore("سَلَامٌ", foldRunes("سلام")) <= 0 {
		t.Error("nameScore failed to match vocalized 'سَلَامٌ' with query 'سلام'")
	}
}

func TestArabicLinkTrimmingAndFormattingWithDiacritics(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"https://example.com،", "https://example.com"},
		{"https://example.com؟", "https://example.com"},
		{"https://example.com؛", "https://example.com"},
		{"https://example.com/a،؟", "https://example.com/a"},
		{"https://example.com.", "https://example.com"},
	}
	for _, tc := range cases {
		if got := trimLink(tc.in); got != tc.want {
			t.Errorf("trimLink(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Formatting around Arabic words with diacritics must work, while a marker
	// attached right after a vocalized letter must not open inline formatting.
	runs := parseFormatting("*مرحباً* _السَّلام_")
	var boldFound, italicFound bool
	for _, r := range runs {
		if r.text == "مرحباً" && r.style&styleBold != 0 {
			boldFound = true
		}
		if r.text == "السَّلام" && r.style&styleItalic != 0 {
			italicFound = true
		}
	}
	if !boldFound || !italicFound {
		t.Errorf("parseFormatting missed Arabic styles: %+v", runs)
	}
	mid := parseFormatting("سَلَامٌ*مهم*كلام")
	for _, r := range mid {
		if r.style&styleBold != 0 {
			t.Errorf("marker after vocalized Arabic letter should not trigger bold: %+v", mid)
		}
	}
}

func TestArabicIndicDigitsAndBracketsAndEllipsis(t *testing.T) {
	sh := newShaper()
	plain := font.Font{Typeface: typeface}

	// 1. Arabic-Indic digits stay left-to-right inside an RTL sentence.
	{
		s := "لدي ٤٥ رسالة"
		var carets []styledtext.Caret
		st := styledtext.Text(sh, styledtext.SpanStyle{Font: plain, Size: 15, Color: rgb(0xffffff), Content: s})
		st.Carets = &carets
		var ops op.Ops
		st.Layout(layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(400, 100)},
		}, nil)
		// Rune indices: "لدي " = 0..3 (RTL), '٤' = 4, '٥' = 5 (LTR run).
		// Filter !c.TowardOrigin so we inspect the LTR digit run itself rather
		// than the trailing end-caret of the preceding RTL span.
		var x4, x5 int
		var ok4, ok5 bool
		for _, c := range carets {
			if c.TowardOrigin {
				continue
			}
			if c.Rune == 4 && !ok4 {
				x4, ok4 = c.X, true
			}
			if c.Rune == 5 && !ok5 {
				x5, ok5 = c.X, true
			}
		}
		if !ok4 || !ok5 {
			t.Fatalf("missing carets for Arabic-Indic digits in %q: %+v", s, carets)
		}
		if x4 >= x5 {
			t.Errorf("Arabic-Indic digits '٤٥' should progress LTR: x('٤')=%d >= x('٥')=%d", x4, x5)
		}
	}

	// 2. Brackets around Arabic text place '(' visually to the right of ')' in RTL.
	{
		s := "مرحبا (عالم)"
		var carets []styledtext.Caret
		st := styledtext.Text(sh, styledtext.SpanStyle{Font: plain, Size: 15, Color: rgb(0xffffff), Content: s})
		st.Carets = &carets
		var ops op.Ops
		st.Layout(layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(400, 100)},
		}, nil)
		// Runes: "مرحبا " = 0..5, '(' = 6, "عالم" = 7..10, ')' = 11.
		var xOpen, xClose int
		var okOpen, okClose bool
		for _, c := range carets {
			if c.Rune == 6 && !okOpen {
				xOpen, okOpen = c.X, true
			}
			if c.Rune == 11 && !okClose {
				xClose, okClose = c.X, true
			}
		}
		if !okOpen || !okClose {
			t.Fatalf("missing carets for brackets in %q: %+v", s, carets)
		}
		if xOpen <= xClose {
			t.Errorf("RTL opening bracket '(' should be visually right of ')': x('(')=%d <= x(')')=%d", xOpen, xClose)
		}
	}

	// 3. Single-line RTL truncation puts the ellipsis on the visual left edge.
	{
		s := "هذه رسالة عربية طويلة جداً يجب أن يتم اختصارها بعلامة الحذف"
		sh.LayoutString(text.Parameters{
			Font:      plain,
			PxPerEm:   fixed.I(15),
			MaxWidth:  120,
			MaxLines:  1,
			Locale:    system.Locale{Direction: system.RTL},
			Truncator: "…",
		}, s)
		var minX, ellX fixed.Int26_6
		first := true
		foundEll := false
		var gs []text.Glyph
		for {
			g, ok := sh.NextGlyph()
			if !ok {
				break
			}
			gs = append(gs, g)
			if first || g.X < minX {
				minX = g.X
				first = false
			}
		}
		if len(gs) == 0 {
			t.Fatal("truncated Arabic line produced no glyphs")
		}
		// In RTL truncation, the truncator glyph is placed at the visual left edge.
		ellX = gs[len(gs)-1].X
		if ellX != minX {
			// Also check if any glyph at minX is the truncator (go-text emits truncator at logical end = visual left).
			t.Errorf("RTL truncated line last glyph X=%v != minX=%v (expected ellipsis at visual left)", ellX, minX)
		}
		_ = foundEll
	}
}

func TestArabicPinnedBarAndSearchRowLayout(t *testing.T) {
	u := New(mock.New())
	now := testNow()
	pinned := &model.Message{
		ID:     "pin-1",
		ChatID: "ar-grp@g.us",
		Sender: "سارة",
		Text:   "We'd really appreciate feedback on سَلَامٌ يا أحمد",
		Time:   now,
	}
	grp := &model.Chat{
		ID:      "ar-grp@g.us",
		Name:    "فريق العمل",
		IsGroup: true,
		Last:    pinned,
	}
	u.chats = append([]*model.Chat{grp}, u.chats...)
	u.selected = grp
	u.msgs = []*model.Message{pinned}
	u.conv.pins.chat = grp.ID
	u.conv.pins.list = []*model.Message{pinned}
	u.conv.pins.at = 0
	u.search.open = true
	u.search.chatID = grp.ID
	u.search.query.SetText("سلام")
	u.search.got = "سلام"
	u.search.results = []*model.Message{pinned}

	var ops op.Ops
	dims := u.Layout(layout.Context{
		Ops:         &ops,
		Now:         now,
		Metric:      unit.Metric{PxPerDp: 1.25, PxPerSp: 1.25},
		Constraints: layout.Exact(image.Pt(1200, 760)),
	})
	if dims.Size != image.Pt(1200, 760) {
		t.Fatalf("unexpected layout size: %v", dims.Size)
	}
}

// A group's search result wraps back under the sender's name when both read
// left to right, as before RTL support: the name is part of the wrapped
// text. A right-to-left name stays a label of its own beside the text.
func TestSearchResultWrapsUnderSender(t *testing.T) {
	u := New(mock.New())
	now := testNow()
	grp := &model.Chat{ID: "grp@g.us", Name: "Team", IsGroup: true}
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Now:         now,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(260, 1<<20)},
	}
	const long = "can you check the release notes before the demo starts this afternoon"
	// lay returns the runes the wrapped text holds and where its second
	// line starts.
	lay := func(sender string) (runes, secondX int) {
		ops.Reset()
		m := &model.Message{ID: "m", ChatID: grp.ID, Sender: sender, Text: long, Time: now}
		u.searchResultText(gtx, grp, m, "the", 4, false)
		cs := u.search.carets
		if len(cs) == 0 {
			t.Fatalf("%s: no carets", sender)
		}
		secondX = -1
		for _, c := range cs {
			runes = max(runes, c.Rune)
			if secondX < 0 && c.Top > cs[0].Top {
				secondX = c.X
			}
		}
		if secondX < 0 {
			t.Fatalf("%s: text didn't wrap", sender)
		}
		return runes, secondX
	}
	runes, x := lay("Clara")
	if want := utf8.RuneCountInString("Clara: " + long); runes != want {
		t.Errorf("Latin sender: wrapped text holds %d runes, want %d (the name with the text)", runes, want)
	}
	if x > 2 {
		t.Errorf("Latin sender: second line starts at %d, want the left edge", x)
	}
	if runes, _ := lay("سارة"); runes != utf8.RuneCountInString(long) {
		t.Errorf("Arabic sender: wrapped text holds %d runes, want the text's %d alone", runes, utf8.RuneCountInString(long))
	}
}
