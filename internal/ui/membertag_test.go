package ui

import (
	"image/color"
	"testing"

	"gioui.org/layout"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestMemberTagDialog sets your member tag from your row of the member
// list: Save waits for a change, sends it, and the row shows it; the trash
// removes it.
func TestMemberTagDialog(t *testing.T) {
	it := newInfoTest(t, "work")
	u := it.u
	u.info.list.Position = layout.Position{First: 5} // the members
	it.frame()
	it.click("member:me")
	if u.dialog.kind != dialogMemberTag || u.memberTag.chatID != "work" {
		t.Fatalf("your row opened dialog %v for %q", u.dialog.kind, u.memberTag.chatID)
	}
	it.click("mtag:save")
	if !u.dialog.isOpen() {
		t.Fatal("Save closed the dialog without a change")
	}
	u.memberTag.ed.SetText("  Release captain  ")
	it.frame()
	it.click("mtag:save")
	it.frame()
	if u.dialog.isOpen() {
		t.Error("Save left the dialog open")
	}
	me := func() model.Member {
		for _, m := range u.backend.Info("work").Members {
			if m.Me {
				return m
			}
		}
		t.Fatal("you aren't a member")
		return model.Member{}
	}
	if got := me().Label; got != "Release captain" {
		t.Fatalf("your tag is %q, want Release captain", got)
	}

	u.openMemberTag("work", me().Label)
	u.dialog.anim.snap(true)
	it.frame()
	it.click("mtag:delete")
	it.frame()
	if got := me().Label; got != "" {
		t.Errorf("the trash left your tag %q", got)
	}
}

// TestShowAdminTag turns on Show admin tag in chat: the switch shows for
// an admin, off at first, Save sends it with the tag, and an admin turning
// theirs off takes the pill from their messages.
func TestShowAdminTag(t *testing.T) {
	it := newInfoTest(t, "work")
	u := it.u
	if !u.amAdmin("work") {
		t.Skip("you don't administer the demo group")
	}
	u.openMemberTag("work", "")
	u.dialog.anim.snap(true)
	it.frame()
	if u.memberTag.show {
		t.Fatal("Show admin tag in chat starts on")
	}
	it.click("mtag:admin")
	if !u.memberTag.show {
		t.Fatal("the switch didn't turn on")
	}
	it.click("mtag:save")
	it.frame()
	for _, m := range u.backend.Info("work").Members {
		if m.Me && !m.ShowAdmin {
			t.Fatal("Save didn't send the switch")
		}
	}
	u.openMemberTag("work", "")
	if !u.memberTag.show {
		t.Error("the dialog opened with the switch off again")
	}

	// Andre turning his off takes his pill away: the backend (which kept
	// the group's info after Save) changes, then its LabelEvent comes.
	msg := &model.Message{ChatID: "work", SenderID: "andre"}
	if !u.senderAdmin(msg) {
		t.Fatal("Andre has no pill to begin with")
	}
	info := u.backend.Info("work")
	for i := range info.Members {
		if info.Members[i].ID == "andre" {
			info.Members[i].ShowAdmin = false
		}
	}
	u.labelChanged(model.LabelEvent{ChatID: "work", Members: []string{"andre"}})
	if u.senderAdmin(msg) {
		t.Error("Andre's pill shows with his switch off")
	}
}

// TestAdminBadge: a group admin's messages get the Admin pill, others' don't.
func TestAdminBadge(t *testing.T) {
	it := newInfoTest(t, "work")
	u := it.u
	var andre, clara bool
	for _, m := range u.msgs {
		switch m.SenderID {
		case "andre":
			andre = andre || u.senderAdmin(m)
		case "clara":
			clara = clara || u.senderAdmin(m)
		}
	}
	if !andre || clara {
		t.Errorf("Admin pill for Andre %v and Clara %v, want only Andre", andre, clara)
	}
	if u.senderAdmin(&model.Message{ChatID: "work", SenderID: "andre", FromMe: true}) {
		t.Error("your own message got a pill")
	}
}

// TestMemberTagSync: your Admin pill's choice changed on another device
// while the dialog is open reaches it; a switch flipped here stays.
func TestMemberTagSync(t *testing.T) {
	it := newInfoTest(t, "work")
	u := it.u
	// A tag of yours, which makes the mock keep the group's info.
	slashHost{u: u}.Group(model.GroupRequest{ChatID: "work", Action: model.GroupMemberLabel, Text: "QA"}, func(model.GroupEvent) {})
	it.frame()
	u.openMemberTag("work", "QA")
	u.dialog.anim.snap(true)
	it.frame()
	setMine := func(hide bool) {
		for i, m := range u.backend.Info("work").Members {
			if m.Me {
				u.backend.Info("work").Members[i].ShowAdmin = hide
			}
		}
		u.labelChanged(model.LabelEvent{ChatID: "work", Members: []string{u.meID}, Label: "QA", ShowAdmin: hide})
		u.memberTagSync("work") // as applyEvents does after the batch
	}
	setMine(true)
	if !u.memberTag.show || !u.memberTag.origShow {
		t.Fatalf("show %v, orig %v after another device turned the pill on", u.memberTag.show, u.memberTag.origShow)
	}
	it.click("mtag:admin") // off again, here
	setMine(true)
	if u.memberTag.show {
		t.Error("the change from elsewhere undid the switch flipped here")
	}
}

// TestMemberTagRebase: a tag changed on another device while the dialog is
// open replaces the untouched field, so a switch-only Save doesn't send the
// old tag back; a tag typed here stays.
func TestMemberTagRebase(t *testing.T) {
	it := newInfoTest(t, "work")
	u := it.u
	slashHost{u: u}.Group(model.GroupRequest{ChatID: "work", Action: model.GroupMemberLabel, Text: "QA"}, func(model.GroupEvent) {})
	it.frame()
	u.openMemberTag("work", "QA")
	u.dialog.anim.snap(true)
	it.frame()
	setMine := func(label string) {
		for i, m := range u.backend.Info("work").Members {
			if m.Me {
				u.backend.Info("work").Members[i].Label = label
			}
		}
		u.labelChanged(model.LabelEvent{ChatID: "work", Members: []string{u.meID}, Label: label})
		u.memberTagSync("work")
	}
	setMine("Lead")
	if got := u.memberTag.ed.Text(); got != "Lead" || u.memberTag.orig != "Lead" {
		t.Errorf("field %q, orig %q; want Lead", got, u.memberTag.orig)
	}
	u.memberTag.ed.SetText("Typed")
	setMine("Boss")
	if got := u.memberTag.ed.Text(); got != "Typed" {
		t.Errorf("field %q: the change from elsewhere replaced what was typed", got)
	}
}

// TestAdminPillContrast: the pill's text keeps 4.5:1 on its fill, even on a
// palette's bubble (Everforest's dark one) where the amber alone falls short.
func TestAdminPillContrast(t *testing.T) {
	dp, lp := darkPalette, lightPalette
	u := &UI{pal: &dp, dark: true}
	for _, bg := range []color.NRGBA{rgb(0x3d484d), darkPalette.BubbleIn} {
		if fg, fill, _ := u.adminColors(bg); contrast(fg, fill) < 4.5 {
			t.Errorf("dark on %v: %.2f:1", bg, contrast(fg, fill))
		}
	}
	u = &UI{pal: &lp}
	if fg, fill, _ := u.adminColors(lightPalette.BubbleIn); contrast(fg, fill) < 4.5 {
		t.Errorf("light: %.2f:1", contrast(fg, fill))
	}
}
