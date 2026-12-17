package styledtext

import (
	"image"
	"image/color"
	"testing"

	"gioui.org/font"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"golang.org/x/image/math/fixed"
)

func TestCaretForGlyphDirection(t *testing.T) {
	tests := []struct {
		name       string
		glyph      text.Glyph
		wantX      int
		wantToward bool
	}{
		{
			name:  "LTR cluster end",
			glyph: text.Glyph{X: fixed.I(12), Advance: fixed.I(8), Flags: text.FlagClusterBreak},
			wantX: 20,
		},
		{
			name:       "RTL cluster end",
			glyph:      text.Glyph{X: fixed.I(12), Advance: fixed.I(8), Flags: text.FlagClusterBreak | text.FlagTowardOrigin},
			wantX:      12,
			wantToward: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := caretForGlyph(tt.glyph, 1, 3)
			if got.X != tt.wantX || got.TowardOrigin != tt.wantToward || got.Run != 3 {
				t.Fatalf("caretForGlyph() = %+v, want X=%d TowardOrigin=%t Run=3", got, tt.wantX, tt.wantToward)
			}
		})
	}
}

func TestStartCaretForGlyphDirection(t *testing.T) {
	tests := []struct {
		name       string
		glyph      text.Glyph
		wantX      int
		wantToward bool
	}{
		{
			name:  "LTR cluster start",
			glyph: text.Glyph{X: fixed.I(12), Advance: fixed.I(8)},
			wantX: 12,
		},
		{
			name:       "RTL cluster start",
			glyph:      text.Glyph{X: fixed.I(12), Advance: fixed.I(8), Flags: text.FlagTowardOrigin},
			wantX:      20,
			wantToward: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := startCaretForGlyph(tt.glyph, 0, 2)
			if got.X != tt.wantX || got.TowardOrigin != tt.wantToward || got.Run != 2 {
				t.Fatalf("startCaretForGlyph() = %+v, want X=%d TowardOrigin=%t Run=2", got, tt.wantX, tt.wantToward)
			}
		})
	}
}

func TestAssignVisualOffsetsBiDi(t *testing.T) {
	// RTL paragraph: logical [Arabic1(L1, w=30), English1(L2, w=20), Space(L2, w=5), English2(L2, w=25), Arabic2(L1, w=40)]
	// Expected visual left-to-right: Arabic2(0..40), English1(40..60), Space(60..65), English2(65..90), Arabic1(90..120).
	segs := []spanShape{
		{span: SpanStyle{Content: "مرحبا "}, level: 1, size: image.Pt(30, 20)},
		{span: SpanStyle{Content: "Hello"}, level: 2, size: image.Pt(20, 20)},
		{span: SpanStyle{Content: " "}, level: 2, size: image.Pt(5, 20)},
		{span: SpanStyle{Content: "World"}, level: 2, size: image.Pt(25, 20)},
		{span: SpanStyle{Content: " اليوم"}, level: 1, size: image.Pt(40, 20)},
	}
	total := assignVisualOffsets(segs, 1)
	if total != 120 {
		t.Fatalf("total width = %d, want 120", total)
	}
	wantX := []int{90, 40, 60, 65, 0}
	for i, want := range wantX {
		if segs[i].offset.X != want {
			t.Errorf("seg[%d] (%q) offset.X = %d, want %d", i, segs[i].span.Content, segs[i].offset.X, want)
		}
	}

	// LTR paragraph with adjacent RTL runs: logical [Hello(L0, w=20), Arabic1(L1, w=30), Arabic2(L1, w=40), World(L0, w=25)]
	// Expected visual left-to-right: Hello(0..20), Arabic2(20..60), Arabic1(60..90), World(90..115).
	ltrSegs := []spanShape{
		{span: SpanStyle{Content: "Hello "}, level: 0, size: image.Pt(20, 20)},
		{span: SpanStyle{Content: "مرحبا "}, level: 1, size: image.Pt(30, 20)},
		{span: SpanStyle{Content: "عالم"}, level: 1, size: image.Pt(40, 20)},
		{span: SpanStyle{Content: " World"}, level: 0, size: image.Pt(25, 20)},
	}
	if w := assignVisualOffsets(ltrSegs, 0); w != 115 {
		t.Fatalf("LTR total width = %d, want 115", w)
	}
	wantLtrX := []int{0, 60, 20, 90}
	for i, want := range wantLtrX {
		if ltrSegs[i].offset.X != want {
			t.Errorf("ltrSeg[%d] offset.X = %d, want %d", i, ltrSegs[i].offset.X, want)
		}
	}

	// UAX #9 Rule L1: trailing whitespace in an RTL paragraph resets to base level 1.
	l1Segs := []spanShape{
		{span: SpanStyle{Content: "مرحبا "}, level: 1, size: image.Pt(30, 20)},
		{span: SpanStyle{Content: "URL"}, level: 2, size: image.Pt(20, 20)},
		{span: SpanStyle{Content: " "}, level: 2, size: image.Pt(5, 20)},
	}
	assignVisualOffsets(l1Segs, 1)
	if l1Segs[2].offset.X != 0 || l1Segs[1].offset.X != 5 || l1Segs[0].offset.X != 25 {
		t.Errorf("Rule L1 trailing space offsets = [%d, %d, %d], want [25, 5, 0]",
			l1Segs[0].offset.X, l1Segs[1].offset.X, l1Segs[2].offset.X)
	}
}

func TestLayoutMultiSpanRTLOrderAndBounds(t *testing.T) {
	sh := text.NewShaper()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(400, 400)},
		Locale:      system.Locale{Language: "en-US", Direction: system.LTR},
	}
	col := color.NRGBA{A: 255}
	st := Text(sh,
		SpanStyle{Font: font.Font{}, Size: 16, Color: col, Content: "مرحبا "},
		SpanStyle{Font: font.Font{Weight: font.Bold}, Size: 16, Color: col, Content: "بالعالم"},
		SpanStyle{Font: font.Font{}, Size: 16, Color: col, Content: " https://example.com اليوم"},
	)
	var carets []Caret
	st.Carets = &carets
	st.LineHeight, st.LineHeightScale = 22, 1

	spanX := map[int]int{}
	dims := st.Layout(gtx, func(gtx layout.Context, idx int, d layout.Dimensions) {
		spanX[idx] = d.Size.X
	})
	if dims.Size.X <= 0 || dims.Size.X > 400 {
		t.Fatalf("unexpected dims.Size = %v", dims.Size)
	}
	// Carets must stay strictly within [0, dims.Size.X] (regression for firstX bug)
	// and RTL first span must start to the right of the second span.
	for i, c := range carets {
		if c.X < -2 || c.X > dims.Size.X+2 {
			t.Errorf("caret[%d] X=%d outside [0, %d]", i, c.X, dims.Size.X)
		}
	}
	if len(carets) < 2 {
		t.Fatalf("expected carets, got %d", len(carets))
	}
	if !carets[0].TowardOrigin {
		t.Errorf("first caret in Arabic paragraph should be TowardOrigin")
	}
	if carets[0].X <= carets[len(carets)-1].X {
		t.Errorf("RTL paragraph should progress right-to-left: start X=%d, end X=%d", carets[0].X, carets[len(carets)-1].X)
	}
}

func TestSplitParagraphsAndMultiDirectionAlignment(t *testing.T) {
	sh := text.NewShaper()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Min: image.Pt(300, 0), Max: image.Pt(300, 400)},
		Locale:      system.Locale{Language: "en-US", Direction: system.LTR},
	}
	col := color.NRGBA{A: 255}
	st := Text(sh, SpanStyle{Font: font.Font{}, Size: 16, Color: col, Content: "Hello\nمرحبا"})
	var carets []Caret
	st.Carets = &carets
	st.LineHeight, st.LineHeightScale = 22, 1
	st.Layout(gtx, nil)

	var ltrStartX, rtlStartX int
	foundLTR, foundRTL := false, false
	for _, c := range carets {
		if c.Rune == 0 && !foundLTR {
			ltrStartX, foundLTR = c.X, true
		}
		if c.Rune == 6 && !foundRTL {
			rtlStartX, foundRTL = c.X, true
		}
	}
	if !foundLTR || !foundRTL {
		t.Fatalf("missing paragraph start carets: %+v", carets)
	}
	if ltrStartX > 10 {
		t.Errorf("English paragraph should be left-aligned, start X=%d", ltrStartX)
	}
	if rtlStartX < 250 {
		t.Errorf("Arabic paragraph should be right-aligned in 300px box, start X=%d", rtlStartX)
	}
}
