package ui

import (
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Four or more photos in a row from one sender, without captions, show
// as one grid; fewer, a caption or a long wait keep them apart.
func TestAutoAlbums(t *testing.T) {
	at := time.Unix(1000, 0)
	photo := func(id, who string, sec int, text string) convRow {
		return convRow{kind: rowMessage, msg: &model.Message{ID: id, SenderID: who, Kind: model.KindImage,
			Media: model.MediaImage, Text: text, Time: at.Add(time.Duration(sec) * time.Second)}}
	}
	rows := []convRow{
		photo("a", "x", 0, ""), photo("b", "x", 10, ""), photo("c", "x", 20, ""), photo("d", "x", 30, ""), photo("e", "x", 40, ""),
		photo("f", "y", 50, ""), photo("g", "y", 60, ""), photo("h", "y", 70, ""),
		photo("i", "x", 80, ""), photo("j", "x", 90, ""), photo("k", "x", 100, "look"), photo("l", "x", 110, ""), photo("m", "x", 400, ""),
	}
	out := autoAlbums(rows)
	if len(out) != 1+3+5 {
		t.Fatalf("%d rows", len(out))
	}
	if !out[0].album || len(out[0].group) != 5 || out[0].group[4].ID != "e" {
		t.Errorf("first run: %+v", out[0])
	}
	for _, r := range out[1:] {
		if r.album {
			t.Errorf("%s became a grid", r.msg.ID)
		}
	}
}

// The composer colors a link green, but not inside code.
func TestComposerLinks(t *testing.T) {
	txt := "see https://github.com. `https://x.org`"
	fl := make([]uint8, len(txt))
	markInline(txt, 0, 0, fl)
	markLinks(txt, fl)
	i := len("see ")
	if fl[i]&cMention == 0 || fl[i+len("https://github.com")-1]&cMention == 0 {
		t.Error("the link isn't green")
	}
	if fl[i+len("https://github.com")]&cMention != 0 {
		t.Error("the full stop after the link is green")
	}
	if j := len(txt) - 3; fl[j]&cMention != 0 {
		t.Error("a link in code is green")
	}
}
