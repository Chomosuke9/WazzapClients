package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/mock"
)

// TestReusedRowsKeepPlaying checks that while a list scrolls, a row that
// draws a sticker is laid out every frame, so its player isn't stopped,
// while a row that doesn't is reused.
func TestReusedRowsKeepPlaying(t *testing.T) {
	u := New(mock.New())
	defer u.players.stopAll()
	var r input.Router
	var ops op.Ops
	var c rowCache
	var l widget.List
	l.Axis = layout.Vertical
	now := testBase // not testNow: rows are laid out again when the minute turns
	load := func() []byte { return nil }
	static := 0
	for f := range 6 {
		now = now.Add(time.Second / 60)
		u.scrollInput = now
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(400, 400)), Source: r.Source()}
		c.begin(gtx, u, &l)
		c.row(gtx, u, c.key(gtx, u, rowKey{id: "sticker"}), func(gtx C) D {
			u.stickerFrame("s", 64, load)
			return D{Size: image.Pt(400, 50)}
		})
		c.row(gtx, u, c.key(gtx, u, rowKey{id: "text"}), func(gtx C) D {
			static++
			return D{Size: image.Pt(400, 50)}
		})
		ids := []string{"sticker", "text"}
		c.end(gtx, l.Position, len(ids), func(i int) string { return ids[i] }, nil)
		r.Frame(&ops)
		u.players.endFrame()
		if len(u.players.m) != 1 {
			t.Fatalf("frame %d: the sticker's player stopped while its row scrolled", f)
		}
	}
	if static != 1 {
		t.Errorf("the still row was laid out %d times, want once", static)
	}
}
