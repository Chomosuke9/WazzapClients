package ui

import (
	"image"
	"runtime"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/bot"
)

func liveHeap() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// TestLongTextMemory types in a long message. Gio kept a layout of the whole
// paragraph for each of the last 1000 keys (patches/gio.patch, text/lru.go):
// 0.5 MB a key here, and nothing ever let go of them.
func TestLongTextMemory(t *testing.T) {
	st := newSlashTest(t, "rina")
	st.typeText(strings.Repeat("a rather long message ", 300))
	before := liveHeap()
	for range 200 {
		st.u.conv.composer.Insert("x")
		st.frame()
	}
	time.Sleep(300 * time.Millisecond) // what was used just now stays
	st.u.conv.composer.Insert("x")
	st.frame()
	if grew := liveHeap() - before; grew > 30<<20 {
		t.Errorf("200 keys in a long message kept %d MB", grew>>20)
	}
	runtime.KeepAlive(st)
}

// TestLongCode opens a block of long code in the flow editor. Only the lines
// on the screen may be drawn: all of it was, and outlined anew every frame.
func TestLongCode(t *testing.T) {
	ft := newFlowTest(t)
	var code strings.Builder
	for i := range 600 {
		code.WriteString("const x" + itoa(i) + " = [1, 2, 3].map((v) => v * " + itoa(i) + ").filter((v) => v > 2); // a line of code\n")
	}
	ft.u.openBotFlow(bot.Bot{Name: "long", Flow: &bot.Flow{Blocks: []bot.Block{
		{ID: 1, Kind: bot.OnMessage, Match: bot.Exact, Lines: []string{"hi"}}, {ID: 2, Kind: bot.DoCode, Text: code.String()}},
		Links: []bot.Link{{From: 1, To: 2}}}})
	ft.f = ft.u.dialog.flow
	ft.f.sel = 2
	ft.rest()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	const frames = 20
	for range frames {
		ft.frame()
	}
	runtime.ReadMemStats(&b)
	if each := (b.TotalAlloc - a.TotalAlloc) / frames; each > 5<<20 {
		t.Errorf("a frame with long code allocates %d MB", each>>20)
	}
}

// TestShownRow scrolls a list of rows and checks that the tall one is told
// of all that shows of it, or that another frame is asked for.
func TestShownRow(t *testing.T) {
	st := newSlashTest(t, "rina")
	const view = 300
	heights := []int{40, 200, 9000, 60, 120, 5000, 30}
	l := &widget.List{List: layout.List{Axis: layout.Vertical}}
	check := func(what string) {
		t.Helper()
		for range 3 {
			type part struct{ top, bottom int }
			told := make([]*part, len(heights))
			st.ops.Reset()
			gtx := layout.Context{Ops: &st.ops, Now: st.now, Source: st.r.Source(), Constraints: layout.Exact(image.Pt(400, view))}
			st.u.scrollList(gtx, l, len(heights), func(gtx C, i int) D {
				if st.u.row.on {
					top, bottom := st.u.row.part(heights[i])
					told[i] = &part{top, bottom}
				}
				return D{Size: image.Pt(400, heights[i])}
			})
			st.r.Frame(&st.ops)
			wake, asked := st.r.WakeupTime()
			asked = asked && wake.IsZero()
			y, ok := -l.Position.Offset, true
			for i := l.Position.First; i < len(heights) && y < view; i++ {
				if p := told[i]; p != nil && (p.top > max(0, -y) || p.bottom < min(heights[i], view-y)) {
					ok = false
				}
				y += heights[i]
			}
			if ok {
				return
			}
			if !asked {
				t.Fatalf("%s: a row wasn't told of all that shows, at %+v", what, l.Position)
			}
		}
		t.Fatalf("%s: never right", what)
	}
	check("at the top")
	for _, by := range []int{90, 700, 4000, 9000, -50, -250, -3000, -400, -12000, 100000, -100000} {
		l.Position.Offset += by
		l.Position.BeforeEnd = true
		check("scrolled by " + itoa(by))
	}
	l.Position.First, l.Position.Offset = 3, -150
	check("up to the tall one's end")
	// The end comes up: the text was cut while its end was on the screen.
	l.Position.First, l.Position.Offset = 5, 4500
	check("near the end")
	heights[5] = 50
	check("cut")
	l.Position.First, l.Position.Offset = 2, 8800
	check("the tall one's end")
	heights[2] = 20
	check("cut again")
}
