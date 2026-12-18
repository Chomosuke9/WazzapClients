package ui

import (
	"fmt"
	"image"
	"os"
	"strings"
	"testing"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/go-text/typesetting/fontscan"
)

// TestEmojiSpace checks that a space after an emoji is an ordinary space,
// not the emoji font's wide one.
func TestEmojiSpace(t *testing.T) {
	u := New(nil)
	checkEmojiSpaces(t, u)
}

// Linux commonly has an unpatched Noto Color Emoji installed. Gio loads system
// fonts before our collection, so simulate that order without depending on the
// test machine's installed fonts.
func TestEmojiSpaceWithSystemNoto(t *testing.T) {
	data, err := os.ReadFile(testEmojiFont)
	if err != nil {
		t.Fatal(err)
	}
	systemEmoji, err := opentype.ParseCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	// Give each font its own location, as Gio does for installed fonts.
	// WithCollection alone gives duplicate families the same location and
	// replaces their cached face, which would hide the system-font collision.
	fm := fontscan.NewFontMap(nil)
	for i, f := range append(systemEmoji, bundledFonts()...) {
		fm.AddFace(f.Face.Face(), fontscan.Location{File: fmt.Sprintf("font-%d", i)},
			opentype.FontToDescription(f.Font))
	}
	fm.SetQuery(fontscan.Query{
		Families: strings.Split(string(typeface), ", "),
		Aspect:   opentype.FontToDescription(font.Font{}).Aspect,
	})
	normal := fm.ResolveFace('x')
	emoji := fm.ResolveFace('🎓')
	normalGlyph, normalOK := normal.NominalGlyph(' ')
	emojiGlyph, emojiOK := emoji.NominalGlyph(' ')
	if !normalOK || !emojiOK {
		t.Fatal("missing space glyph")
	}
	space := normal.HorizontalAdvance(normalGlyph) / float32(normal.Upem())
	emojiSpace := emoji.HorizontalAdvance(emojiGlyph) / float32(emoji.Upem())
	if emojiSpace <= 0 || emojiSpace > space*1.5 {
		t.Errorf("space in selected emoji font is %.2fem, want about %.2fem", emojiSpace, space)
	}
}

// TestDigitsWithoutSegoe checks that without Segoe UI (Linux, macOS)
// digits, # and * come from a text font, not the emoji font's keycap
// parts, which comes next in typeface.
func TestDigitsWithoutSegoe(t *testing.T) {
	fm := fontscan.NewFontMap(nil)
	for i, f := range bundledFonts() {
		fm.AddFace(f.Face.Face(), fontscan.Location{File: fmt.Sprintf("font-%d", i)},
			opentype.FontToDescription(f.Font))
	}
	fm.SetQuery(fontscan.Query{
		Families: strings.Split(string(typeface), ", "),
		Aspect:   opentype.FontToDescription(font.Font{}).Aspect,
	})
	emoji := fm.ResolveFace('🎓')
	for _, r := range "09#*" {
		if fm.ResolveFace(r) == emoji {
			t.Errorf("%c is drawn with the emoji font", r)
		}
	}
	if _, ok := emoji.NominalGlyph(' '); !ok {
		t.Error("the emoji font lost its space")
	}
}

// TestFallbackAnywhere checks that a character none of the query's fonts
// has comes from whichever font has it, of another family and weight
// (patches/typesetting.patch): fancy letters, Thai and others drew as boxes
// where fonts of theirs were installed.
func TestFallbackAnywhere(t *testing.T) {
	data, err := os.ReadFile(testEmojiFont)
	if err != nil {
		t.Fatal(err)
	}
	other, err := opentype.ParseCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	bold := parseInPlace(robotoBold)
	fm := fontscan.NewFontMap(nil)
	for i, f := range append(bold, other...) {
		fm.AddFace(f.Face.Face(), fontscan.Location{File: fmt.Sprintf("font-%d", i)},
			opentype.FontToDescription(f.Font))
	}
	fm.SetQuery(fontscan.Query{Families: []string{"Roboto"},
		Aspect: opentype.FontToDescription(font.Font{Weight: font.Bold}).Aspect})
	if _, ok := fm.ResolveFace('🎓').NominalGlyph('🎓'); !ok {
		t.Error("a character only a font of another family has is drawn as a box")
	}
	// U+FE4E5 is private use, and only the emoji font has it.
	for _, r := range "x\U000FE4E5" {
		if family, _ := fm.FontMetadata(fm.ResolveFace(r).Font); family != "roboto" {
			t.Errorf("%U is drawn with %s", r, family)
		}
	}
}

// TestTajawalDefaultArabicFont checks that Arabic letters, diacritics,
// punctuation and Arabic-Indic digits always resolve to the bundled Tajawal
// font at Regular (400), Medium (500) and Bold (700) weights while Latin,
// Western digits and emoji keep their existing fonts.
func TestTajawalDefaultArabicFont(t *testing.T) {
	sh := newShaper()
	fm := fontscan.NewFontMap(nil)
	if err := fm.UseSystemFonts(""); err != nil {
		t.Logf("system fonts unavailable: %v", err)
	}
	for i, f := range bundledFonts() {
		fm.AddFace(f.Face.Face(), fontscan.Location{File: fmt.Sprintf("bundled-%d", i)},
			opentype.FontToDescription(f.Font))
	}
	families := strings.Split(string(typeface), ", ")
	wantArabic := strings.ReplaceAll(strings.ToLower(string(arabicTypeface)), " ", "")

	for _, w := range []struct {
		name   string
		weight font.Weight
		wantW  float32
	}{
		{"regular", font.Normal, 400},
		{"medium", font.Medium, 500},
		{"bold", font.Bold, 700},
	} {
		t.Run(w.name, func(t *testing.T) {
			fm.SetQuery(fontscan.Query{
				Families: families,
				Aspect:   opentype.FontToDescription(font.Font{Weight: w.weight}).Aspect,
			})
			for _, r := range "مرحباَُِّْـ،؛؟٠٥٩" {
				face := fm.ResolveFace(r)
				if face == nil {
					t.Fatalf("no face for %U", r)
				}
				fam, asp := fm.FontMetadata(face.Font)
				if fam != wantArabic {
					t.Errorf("rune %U (%c) resolved to %q, want %q", r, r, fam, wantArabic)
				}
				if float32(asp.Weight) != w.wantW {
					t.Errorf("rune %U (%c) weight = %v, want %v", r, r, asp.Weight, w.wantW)
				}
			}
			// English letters, digits, punctuation and spaces must NOT use Tajawal.
			for _, r := range "Hello0123456789!?,." {
				face := fm.ResolveFace(r)
				fam, _ := fm.FontMetadata(face.Font)
				if fam == wantArabic {
					t.Errorf("non-Arabic rune %U (%c) hijacked by Tajawal", r, r)
				}
			}
		})
	}
	// Verify Tajawal's patched line height matches Segoe UI's ~1.33em so
	// diacritics are never clipped.
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(400, 200)},
	}
	u := New(nil)
	arD := u.label(16, "الْحَمْدُ لِلَّهِ", u.pal.Text).Layout(gtx)
	enD := u.label(16, "Hello World", u.pal.Text).Layout(gtx)
	if arD.Size.Y < enD.Size.Y-2 || arD.Size.Y > enD.Size.Y+2 {
		t.Errorf("Arabic label height %d differs from English %d (shaper %v)", arD.Size.Y, enD.Size.Y, sh != nil)
	}
}

func checkEmojiSpaces(t *testing.T, u *UI) {
	t.Helper()
	gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1<<20, 1<<20)}}
	width := func(s string) int {
		gtx.Ops.Reset()
		return u.label(40, s, u.pal.Text).Layout(gtx).Size.X
	}
	for _, emoji := range []string{"🎓", "👩‍💻", "👍🏽", "🇮🇩"} {
		for _, separator := range []string{" ", "\u00a0"} {
			space := width("x"+separator+"x") - width("xx")
			emojiSpace := width(emoji+separator+"A") - width(emoji+"A")
			if emojiSpace <= 0 || emojiSpace > space*3/2 {
				t.Errorf("space %q after %s is %dpx, want about %dpx", separator, emoji, emojiSpace, space)
			}
		}
	}
}
