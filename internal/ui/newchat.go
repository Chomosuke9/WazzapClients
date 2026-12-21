package ui

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// ncStep is a page of the New chat panel. Each page slides in from the
// left over the one before it, and over the chat list, like WhatsApp's.
type ncStep int

const (
	ncNone       ncStep = iota
	ncChat              // New chat: search contacts or type a number
	ncMembers           // New group: pick the members
	ncGroup             // New group: name, picture, disappearing messages
	ncGroupPerms        // New group: its permissions
	ncList              // Create new list: name, chats (lists.go)
	ncListChats         // the chats to put in it
	ncPhone             // Phone number: a keypad
	ncCommIntro         // New community: what a community is
	ncCommForm          // New community: icon, name, description
	ncStarred           // Starred messages from every chat (starredpanel.go)
	ncChanForm          // New channel: picture, name, description (channelinfo.go)
	ncLast       = ncChanForm
)

// ncFlow groups the pages that stack on one another: New chat is under
// every flow, and a page shows only with the pages of its own flow.
func ncFlow(s ncStep) int {
	switch s {
	case ncMembers, ncGroup, ncGroupPerms:
		return 1
	case ncList, ncListChats:
		return 2
	case ncPhone:
		return 3
	case ncCommIntro, ncCommForm:
		return 4
	case ncStarred:
		return 5
	case ncChanForm:
		return 6
	}
	return 0
}

// shows reports whether page s is part of the stack up to the current page.
func (nc *newChatState) shows(s ncStep) bool {
	return s >= nc.base && s <= nc.step && (ncFlow(s) == 0 || ncFlow(s) == ncFlow(nc.step))
}

// communityAbout is WhatsApp's default description of a new community.
const communityAbout = "Hi everyone! This community is for members to chat in topic-based groups and get important announcements."

// groupNameMax is WhatsApp's limit on a group's name.
const groupNameMax = 100

// groupPhotoPx is the side of the picture uploaded for a group.
const groupPhotoPx = 640

// newChatState is the New chat panel and the New group flow in it.
type newChatState struct {
	step ncStep
	base ncStep            // the page it opened at; Back there closes it
	in   [ncLast + 1]tween // each page sliding in

	search             widget.Editor // New chat
	members            widget.Editor // Add group members
	name               widget.Editor // New group
	phone              widget.Editor // Phone number
	commName, commDesc widget.Editor // New community
	chanName, chanDesc widget.Editor // New channel
	list               widget.List
	mlist              widget.List
	glist              widget.List
	plist              widget.List

	contacts []*model.Contact // loaded when the panel opens
	shown    []*model.Contact // the contacts listed this frame, reused
	rows     []contactRow     // their rows, with headings, reused
	picked   []model.Contact  // new group's members, in the order picked
	lookup   string           // phone number being checked, digits only

	photo        []byte // the new group's picture (JPEG), or nil
	photoN       int    // counts pictures, to key the preview
	photoBusy    bool   // the file dialog or the cropping is running
	photos       chan groupPhoto
	disappearing uint32 // seconds, 0 = off
	perms        groupPerms
	creating     bool  // waiting for the GroupCreatedEvent
	nextIn       tween // the green buttons rising in
	createIn     tween

	// Starred messages (starredpanel.go).
	starred    galleryList
	starSearch widget.Editor
	starRan    string // the search the list was loaded for
	slist      widget.List
	unstarring bool // Unstar all: unstar each page as it loads

	// Create new list (lists.go).
	listName, listSearch widget.Editor
	listPicked           []string      // the chats in it
	listRows             []*model.Chat // the chats to pick from this frame, reused
	llist, lclist        widget.List
	listIn               tween // the green button rising in
}

// groupPerms are a new group's permissions; the zero value is WhatsApp's
// default (members may do everything, no approval).
type groupPerms struct{ locked, announce, adminsAdd, approval bool }

// groupPhoto is a picture picked in the file dialog, cropped and scaled.
type groupPhoto struct {
	data []byte
	err  error
	none bool // the dialog was cancelled
}

func (nc *newChatState) open() bool { return nc.step != ncNone }

// start sets the panel up as it opens.
func (nc *newChatState) start(contacts []*model.Contact) {
	nc.contacts = byLetter(contacts)
	for _, ed := range []*widget.Editor{&nc.search, &nc.members, &nc.name, &nc.listName, &nc.listSearch, &nc.phone, &nc.commName} {
		ed.SingleLine, ed.Submit = true, true
	}
	nc.name.MaxLen = groupNameMax
	nc.commName.MaxLen = groupNameMax
	nc.commDesc.MaxLen = 2048
	for _, l := range []*widget.List{&nc.list, &nc.mlist, &nc.glist, &nc.plist, &nc.llist, &nc.lclist} {
		l.Axis = layout.Vertical
	}
}

// listing reports whether Create new list is open, which loads no contacts.
func (nc *newChatState) listing() bool { return nc.step == ncList || nc.step == ncListChats }

// openNewChat slides the New chat panel in over the chat list.
func (u *UI) openNewChat() {
	nc := &u.newChat
	u.newChatPage()
	if nc.step == ncNone || nc.listing() {
		nc.start(u.backend.Contacts())
	}
	nc.step, nc.base = ncChat, ncChat
	nc.search.SetText("")
	nc.list.Position = layout.Position{}
	u.requestFocus(&nc.search)
}

// openNewGroup starts the New group flow with members already picked
// ("Create a similar group").
func (u *UI) openNewGroup(members []model.Contact) {
	nc := &u.newChat
	u.newChatPage()
	if nc.step == ncNone || nc.listing() {
		nc.start(u.backend.Contacts())
		nc.base = ncMembers
	}
	nc.step = ncMembers
	nc.picked = members
	nc.resetGroup()
	u.requestFocus(&nc.members)
}

// snap finishes the pages' slides (for screenshots).
func (nc *newChatState) snap() {
	for s := ncChat; s <= ncLast; s++ {
		nc.in[s].snap(nc.shows(s))
	}
	nc.nextIn.snap(len(nc.picked) > 0)
	nc.createIn.snap(true)
	nc.listIn.snap(len(nc.listPicked) > 0)
}

// newChatPage shows the chat list, which the panel covers.
func (u *UI) newChatPage() {
	u.sidebar.showArchived = false
	u.setPage(pageChats)
	u.ctx = ctxMenu{}
}

// resetGroup clears what the New group page holds.
func (nc *newChatState) resetGroup() {
	nc.members.SetText("")
	nc.mlist.Position = layout.Position{}
	nc.name.SetText("")
	nc.photo, nc.disappearing = nil, 0
	nc.perms = groupPerms{}
}

// newChatBack goes back a page, closing the panel on the first one.
func (u *UI) newChatBack() {
	nc := &u.newChat
	switch {
	case nc.step == ncNone:
	case nc.step <= nc.base:
		nc.step = ncNone
	case nc.step == ncMembers:
		nc.step = ncChat
		nc.picked = nil
		u.requestFocus(&nc.search)
	case nc.step == ncListChats:
		nc.step = ncList
		u.requestFocus(&nc.listName)
	case nc.step == ncPhone || nc.step == ncCommIntro:
		nc.step = ncChat
		u.requestFocus(&nc.search)
	case nc.step == ncCommForm:
		nc.step = ncCommIntro
	case nc.step == ncGroupPerms:
		nc.step = ncGroup
		u.requestFocus(&nc.name)
	default:
		nc.step--
		u.requestFocus(&nc.members)
	}
}

// closeNewChat closes the panel at once (when another page is chosen).
func (u *UI) closeNewChat() {
	// photoN goes on counting, so a later group's picture never shows
	// an earlier one cached under the same key.
	u.newChat = newChatState{photos: u.newChat.photos, photoN: u.newChat.photoN}
}

// updateNewChat handles the panel's buttons and results.
func (u *UI) updateNewChat(gtx C) {
	nc := &u.newChat
	if u.sidebar.newChat.Clicked(gtx) {
		u.openNewChat()
	}
	select {
	case r := <-nc.photos:
		nc.photoBusy = false
		switch {
		case r.err == filepick.ErrUnsupported:
			u.toast("No file dialog found. Install xdg-desktop-portal (or zenity) to choose a picture.")
		case r.err != nil:
			u.toast("Couldn't use this picture.")
		case !r.none && (nc.step == ncGroup || nc.step == ncCommForm || nc.step == ncChanForm):
			u.images.forget("ngp:" + itoa(nc.photoN))
			nc.photo = r.data
			nc.photoN++
		}
	default:
	}
	if !nc.open() {
		return
	}
	if u.btn("nc:back").Clicked(gtx) {
		u.newChatBack()
	}
	u.updateNewList(gtx)
	for {
		ev, ok := nc.search.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok && nc.step == ncChat {
			if d := phoneDigits(nc.search.Text()); d != "" {
				u.lookupPhone(d)
			} else if cs := u.matchContacts(nc.search.Text(), false); len(cs) > 0 {
				u.startChat(cs[0].ID, cs[0].Name)
			}
		}
	}
	for {
		ev, ok := nc.name.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok && nc.step == ncGroup {
			u.createGroup()
		}
	}
	if u.btn("nc:group").Clicked(gtx) && nc.step == ncChat {
		nc.step = ncMembers
		nc.resetGroup()
		u.requestFocus(&nc.members)
	}
	u.updateNewChatMore(gtx)
	if u.btn("nc:self").Clicked(gtx) && nc.step == ncChat {
		for _, c := range u.chats {
			if c.Self {
				u.startChat(c.ID, c.Name)
				break
			}
		}
	}
	if u.btn("nc:phone").Clicked(gtx) && nc.step == ncChat {
		if d := phoneDigits(nc.search.Text()); d != "" {
			u.lookupPhone(d)
		}
	}
	if u.btn("nc:mclear").Clicked(gtx) && nc.step == ncMembers {
		nc.members.SetText("")
		u.requestFocus(&nc.members)
	}
	if u.btn("nc:next").Clicked(gtx) && nc.step == ncMembers && len(nc.picked) > 0 {
		nc.step = ncGroup
		nc.glist.Position = layout.Position{}
		u.requestFocus(&nc.name)
	}
	if u.btn("nc:create").Clicked(gtx) && nc.step == ncGroup {
		u.createGroup()
	}
	if u.btn("nc:photo").Clicked(gtx) && nc.step == ncGroup {
		if nc.photo == nil {
			u.pickGroupPhoto()
		} else {
			u.ctx = ctxMenu{kind: ctxGroupPhoto, at: u.mouse}
		}
	}
	if u.btn("nc:perms").Clicked(gtx) && nc.step == ncGroup {
		nc.step = ncGroupPerms
	}
	if u.btn("nc:timer").Clicked(gtx) && nc.step == ncGroup {
		u.openGroupTimerDialog()
	}
	// Contact rows: in New chat they open the chat, in Add group members
	// they pick the contact; chips unpick.
	for _, c := range nc.contacts {
		if u.btn("nc:c:"+c.ID).Clicked(gtx) && nc.step == ncChat {
			u.startChat(c.ID, c.Name)
		}
		if u.btn("nc:m:"+c.ID).Clicked(gtx) && nc.step == ncMembers {
			// WhatsApp keeps the search, and a picked row unpicks.
			if i := nc.pickedAt(c.ID); i >= 0 {
				nc.picked = append(nc.picked[:i:i], nc.picked[i+1:]...)
			} else {
				nc.picked = append(nc.picked, *c)
			}
			u.requestFocus(&nc.members)
		}
	}
	for i := 0; i < len(nc.picked); i++ {
		if u.btn("nc:x:"+nc.picked[i].ID).Clicked(gtx) && nc.step == ncMembers {
			nc.picked = append(nc.picked[:i:i], nc.picked[i+1:]...)
			i--
		}
	}
	// Backspace in an empty member search unpicks the last member.
	if nc.step == ncMembers && gtx.Focused(&nc.members) && nc.members.Len() == 0 && len(nc.picked) > 0 {
		for {
			ev, ok := gtx.Event(key.Filter{Focus: &nc.members, Name: key.NameDeleteBackward})
			if !ok {
				break
			}
			if e, ok := ev.(key.Event); ok && e.State == key.Press && len(nc.picked) > 0 {
				nc.picked = nc.picked[:len(nc.picked)-1]
			}
		}
	}
}

func (nc *newChatState) pickedAt(id string) int {
	for i, c := range nc.picked {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// startChat closes the panel and opens the one-to-one chat with id.
func (u *UI) startChat(id, name string) {
	u.newChat.step = ncNone
	u.openDirect(id, name)
}

// lookupPhone asks whether a typed number is on WhatsApp; the PhoneEvent
// opens its chat.
func (u *UI) lookupPhone(digits string) {
	nc := &u.newChat
	if nc.lookup == digits {
		return
	}
	nc.lookup = digits
	u.backend.LookupPhone(digits)
}

// phoneEvent answers lookupPhone.
func (u *UI) phoneEvent(e model.PhoneEvent) {
	nc := &u.newChat
	if e.Phone != nc.lookup {
		return
	}
	nc.lookup = ""
	switch {
	case (nc.step != ncChat && nc.step != ncPhone) || nc.typedPhone() != e.Phone:
		// The search moved on while the number was checked.
	case e.Err != "":
		u.toast(e.Err)
	case e.ID == "":
		u.toast("+" + e.Phone + " isn't on WhatsApp. Check that the number has its country code.")
	default:
		name := e.Name
		if name == "" {
			name = "+" + e.Phone
		}
		u.startChat(e.ID, name)
	}
}

// createGroup asks the backend for the group; groupCreated opens it.
func (u *UI) createGroup() {
	nc := &u.newChat
	if nc.creating || len(nc.picked) == 0 {
		return
	}
	name := trimSpace(nc.name.Text())
	if name == "" {
		// The subject is optional, as in WhatsApp: the group is named
		// after its members.
		name = membersName(nc.picked)
	}
	pm := nc.perms
	g := model.NewGroup{Name: name, Photo: nc.photo, Disappearing: nc.disappearing,
		Locked: pm.locked, Announce: pm.announce, AdminsAdd: pm.adminsAdd, Approval: pm.approval}
	for _, c := range nc.picked {
		g.Members = append(g.Members, c.ID)
	}
	nc.creating = true
	u.backend.CreateGroup(g)
}

// membersName names a group after its first members ("Agus, Budi, Clara"),
// within groupNameMax.
func membersName(cs []model.Contact) string {
	var names []string
	n := 0
	for _, c := range cs {
		first := c.Name
		if f, _, ok := strings.Cut(first, " "); ok && f != "" && !strings.HasPrefix(first, "+") {
			first = f
		}
		if n+len([]rune(first))+2 > groupNameMax {
			break
		}
		names = append(names, first)
		n += len([]rune(first)) + 2
	}
	return strings.Join(names, ", ")
}

// groupCreated answers createGroup.
func (u *UI) groupCreated(e model.GroupCreatedEvent) {
	nc := &u.newChat
	if !nc.creating {
		return
	}
	nc.creating = false
	if e.Err != "" {
		u.toast(e.Err)
		return
	}
	if e.Community {
		nc.step = ncNone
		u.setPage(pageCommunities)
		return
	}
	name := trimSpace(nc.name.Text())
	nc.step = ncNone
	c := u.chatByID(e.ChatID)
	if c == nil {
		c = &model.Chat{ID: e.ChatID, Name: name, IsGroup: true, Time: u.now()}
	}
	u.setPage(pageChats)
	u.open(c)
}

// pickGroupPhoto opens the file dialog for the group's picture, and crops
// what it returns in the background.
func (u *UI) pickGroupPhoto() {
	nc := &u.newChat
	if nc.photoBusy {
		return
	}
	if nc.photos == nil {
		nc.photos = make(chan groupPhoto, 1)
	}
	nc.photoBusy = true
	pickSquarePhoto("Choose a group picture", nc.photos, u.images.invalidate)
}

// groupPhotoItems is the menu of the picture on the New group page.
func (u *UI) groupPhotoItems() []menuItem {
	return []menuItem{
		{key: "gphoto:change", ic: icAddPhoto, label: "Change picture", run: u.pickGroupPhoto},
		{key: "gphoto:remove", ic: icDelete, label: "Remove picture", run: func() { u.newChat.photo = nil }},
	}
}

// openGroupTimerDialog asks for the new group's disappearing message timer
// in WhatsApp's dialog of radio buttons.
func (u *UI) openGroupTimerDialog() {
	if u.timerIntro(u.openGroupTimerDialog) {
		return
	}
	secs := []uint32{0, 86400, 7 * 86400, 90 * 86400}
	labels := make([]string, len(secs))
	pick := 0
	for i, v := range secs {
		labels[i] = "Off"
		if v > 0 {
			labels[i] = durationLabel(v)
		}
		if u.newChat.disappearing == v {
			pick = i
		}
	}
	d := &u.dialog
	u.confirm("Disappearing messages", "All new messages in this chat will disappear after the selected duration.",
		dialogButton{label: "OK", primary: true, run: func() { u.newChat.disappearing = secs[d.choice] }})
	d.choices, d.choice = labels, pick
}

// phoneDigits returns the digits of s when s looks like a phone number
// ("+62 812-3456 7890"), or "".
func phoneDigits(s string) string {
	s = trimSpace(s)
	var b strings.Builder
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0, r == ' ', r == '-', r == '(', r == ')', r == '.':
		default:
			return ""
		}
	}
	if b.Len() < 7 || b.Len() > 15 {
		return ""
	}
	return b.String()
}

// matchContacts lists the contacts whose name or number matches q; picked
// contacts are left out when skipPicked is set.
func (u *UI) matchContacts(q string, skipPicked bool) []*model.Contact {
	nc := &u.newChat
	q = strings.ToLower(trimSpace(q))
	digits := phoneDigits(q)
	out := nc.shown[:0]
	for _, c := range nc.contacts {
		if skipPicked && nc.pickedAt(c.ID) >= 0 {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(c.Name), q) &&
			(digits == "" || !strings.Contains(phoneDigits(c.Phone), digits)) {
			continue
		}
		out = append(out, c)
	}
	nc.shown = out
	return out
}

// contactRow is a row of the contacts: a letter's heading, or a contact.
type contactRow struct {
	heading string
	contact *model.Contact
}

// contactLetter is the heading a contact is listed under: their name's
// first letter, or # when it doesn't start with one.
func contactLetter(name string) rune {
	r, _ := utf8.DecodeRuneInString(trimSpace(name))
	if !unicode.IsLetter(r) {
		return '#'
	}
	return unicode.ToUpper(r)
}

// byLetter puts the contacts under # after the others, whose order (by
// name) it keeps.
func byLetter(contacts []*model.Contact) []*model.Contact {
	slices.SortStableFunc(contacts, func(a, b *model.Contact) int {
		x, y := contactLetter(a.Name), contactLetter(b.Name)
		switch {
		case x == y:
			return 0
		case x == '#':
			return 1
		case y == '#':
			return -1
		}
		return int(x) - int(y)
	})
	return contacts
}

// contactRows puts a heading before each letter's contacts.
func (nc *newChatState) contactRows(contacts []*model.Contact) []contactRow {
	rows := nc.rows[:0]
	last := rune(0)
	for _, c := range contacts {
		if l := contactLetter(c.Name); l != last {
			rows = append(rows, contactRow{heading: string(l)})
			last = l
		}
		rows = append(rows, contactRow{contact: c})
	}
	nc.rows = rows
	return rows
}

// contactHeading is the heading over a letter's contacts.
func (u *UI) contactHeading(gtx C, txt string) D {
	return u.sectionLabel(gtx, txt, layout.Inset{Left: 28, Right: 28, Top: 24, Bottom: 16}, labelOpts{})
}

// layoutNewChat draws the panel's pages over the chat list, sliding in
// from the left.
func (u *UI) layoutNewChat(gtx C) {
	nc := &u.newChat
	p := u.pal
	sz := gtx.Constraints.Max
	var vs [ncLast + 1]float32
	top := ncNone // the highest page fully in
	moving := false
	for s := ncChat; s <= ncLast; s++ {
		vs[s] = nc.in[s].step(gtx, nc.shows(s), durPanel)
		if vs[s] == 1 {
			top = s
		}
		moving = moving || vs[s] > 0
	}
	if nc.step == ncNone && !moving {
		if nc.contacts != nil || nc.picked != nil || nc.listPicked != nil {
			u.closeNewChat() // done sliding out: drop the contacts
		}
		return
	}
	for s := max(top, ncChat); s <= ncLast; s++ {
		if vs[s] == 0 {
			continue
		}
		e := easeOut(vs[s])
		x := -int(float32(sz.X) * (1 - e))
		t := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		pg := gtx
		pg.Constraints = layout.Exact(sz)
		done := func() {}
		if s != nc.step {
			pg, done = fadeOut(pg)
		} else {
			// Take the clicks the page doesn't use, so they don't
			// reach the chat list underneath.
			noFocus(u.btn("nc:panel")).Layout(pg, func(gtx C) D { return D{Size: sz} })
		}
		cl := clip.Rect{Max: sz}.Push(gtx.Ops)
		fillRect(gtx, image.Rectangle{Max: sz}, p.Panel)
		switch s {
		case ncChat:
			u.layoutNewChatPage(pg)
		case ncMembers:
			u.layoutMembersPage(pg)
		case ncGroup:
			u.layoutNewGroupPage(pg)
		case ncGroupPerms:
			u.layoutGroupPermsPage(pg)
		case ncList:
			u.layoutNewListPage(pg)
		case ncListChats:
			u.layoutListChatsPage(pg)
		case ncPhone:
			u.layoutPhonePage(pg)
		case ncCommIntro:
			u.layoutCommunityIntro(pg)
		case ncCommForm:
			u.layoutCommunityForm(pg)
		case ncStarred:
			u.layoutStarredPanel(pg)
		case ncChanForm:
			u.layoutChannelForm(pg)
		}
		cl.Pop()
		done()
		t.Pop()
	}
}

// newChatCovers reports whether a page of the panel hides the chat list.
func (u *UI) newChatCovers() bool {
	nc := &u.newChat
	for s := ncChat; s <= ncLast; s++ {
		if nc.in[s].v == 1 && nc.shows(s) {
			return true
		}
	}
	return false
}

// ncHeader is a page's title row with a back arrow.
func (u *UI) ncHeader(gtx C, title string) D {
	p := u.pal
	return vcenter(gtx, gtx.Dp(68), func(gtx C) D {
		return layout.Inset{Left: 10, Right: 16}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("nc:back"), icBack, 40, 24, p.Icon) }),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Flexed(1, u.label(19, title, p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			)
		})
	})
}

// ncHeaderBtn is ncHeader with a button at its end, drawn by glyph.
func (u *UI) ncHeaderBtn(gtx C, title, key string, glyph func(gtx C, px int, col color.NRGBA)) D {
	p := u.pal
	b := u.btn(key)
	return vcenter(gtx, gtx.Dp(68), func(gtx C) D {
		return layout.Inset{Left: 10, Right: 16}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("nc:back"), icBack, 40, 24, p.Icon) }),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Flexed(1, u.label(19, title, p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
				layout.Rigid(func(gtx C) D {
					{
						sz := gtx.Dp(40)
						return clickable(gtx, b, func(gtx C) D {
							if h := u.hover(gtx, b); h > 0 {
								fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, faded(p.Hover, h))
							}
							g := gtx.Dp(24)
							t := op.Offset(image.Pt((sz-g)/2, (sz-g)/2)).Push(gtx.Ops)
							glyph(gtx, g, p.Icon)
							t.Pop()
							return D{Size: image.Pt(sz, sz)}
						})
					}
				}),
			)
		})
	})
}

// ncSearch is the search box under a page's header.
func (u *UI) ncSearch(gtx C, ed *widget.Editor, hint string) D {
	return layout.Inset{Left: 23, Right: 23, Bottom: 11}.Layout(gtx, func(gtx C) D {
		return u.searchField(gtx, ed, hint)
	})
}

// ncRow is a row of the panel: a 49dp picture, a title and a subtitle.
func (u *UI) ncRow(gtx C, c *widget.Clickable, pic layout.Widget, title, sub string) D {
	return u.ncRowW(gtx, c, pic, u.label(17, title, u.pal.Text, labelOpts{maxLines: 1}).Layout, sub)
}

// ncRowW is ncRow with the title drawn by title.
func (u *UI) ncRowW(gtx C, c *widget.Clickable, pic layout.Widget, title layout.Widget, sub string) D {
	return u.ncRowSel(gtx, c, pic, title, sub, false)
}

// ncRowSel is ncRowW, shaded green while on (a picked member).
func (u *UI) ncRowSel(gtx C, c *widget.Clickable, pic layout.Widget, title layout.Widget, sub string, on bool) D {
	p := u.pal
	return layout.Inset{Left: 13, Right: 18}.Layout(gtx, func(gtx C) D {
		return clickable(gtx, c, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			bg := mix(p.Panel, p.Hover, u.hover(gtx, c))
			if on {
				bg = mix(mix(p.Panel, p.Green, 0.18), p.Text, 0.04*u.hover(gtx, c))
			}
			return background(gtx, bg, 10, func(gtx C) D {
				return vcenter(gtx, gtx.Dp(72), func(gtx C) D {
					return layout.Inset{Left: 11, Right: 14}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(pic),
							layout.Rigid(layout.Spacer{Width: 15}.Layout),
							layout.Flexed(1, func(gtx C) D {
								if sub == "" {
									return title(gtx)
								}
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(title),
									layout.Rigid(layout.Spacer{Height: 2}.Layout),
									layout.Rigid(u.label(14.5, sub, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
								)
							}),
						)
					})
				})
			})
		})
	})
}

// greenCircle is the picture of an action row ("New group").
func (u *UI) greenCircle(ic *icon.Icon) layout.Widget {
	return func(gtx C) D {
		px := gtx.Dp(49)
		fillCircle(gtx, image.Pt(px/2, px/2), px/2, u.pal.Green)
		return centerIn(gtx, px, iconW(ic, 26, u.pal.OnGreen))
	}
}

func (u *UI) contactPic(c *model.Contact) layout.Widget {
	return func(gtx C) D { return u.avatar(gtx, c.ID, c.Name, false, 49) }
}

// ncNote is gray text in a list ("No results").
func (u *UI) ncNote(gtx C, txt string) D {
	return layout.Inset{Left: 32, Right: 32, Top: 24, Bottom: 24}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		l := u.label(15, txt, u.pal.TextSecondary, labelOpts{align: text.Middle})
		l.MaxLines = 0
		return l.Layout(gtx)
	})
}

// layoutNewChatPage is New chat: New group, yourself and your contacts,
// or what matches the search, with a row to message a typed number.
func (u *UI) layoutNewChatPage(gtx C) D {
	nc := &u.newChat
	q := trimSpace(nc.search.Text())
	var rows []layout.Widget
	if digits := phoneDigits(q); digits != "" {
		sub := "Message this number"
		if nc.lookup == digits {
			sub = "Checking…"
		}
		rows = append(rows, func(gtx C) D {
			return u.ncRow(gtx, u.btn("nc:phone"), func(gtx C) D { return u.avatar(gtx, "", "", false, 49) }, "+"+digits, sub)
		})
	}
	if q == "" {
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D {
				return u.ncRow(gtx, u.btn("nc:group"), u.greenCircle(icGroupAdd), "New group", "")
			})
		}, func(gtx C) D {
			return u.ncRow(gtx, u.btn("nc:contact"), u.greenCircle(icPersonAdd), "New contact", "")
		}, func(gtx C) D {
			return u.ncRow(gtx, u.btn("nc:community"), u.greenCircle(icGroups), "New community", "")
		})
		for _, c := range u.chats {
			if c.Self {
				c := c
				rows = append(rows, func(gtx C) D {
					return u.ncRow(gtx, u.btn("nc:self"), func(gtx C) D { return u.avatar(gtx, c.ID, c.Name, false, 49) },
						c.Name+" (You)", "Message yourself")
				})
				break
			}
		}
	}
	contacts := nc.contactRows(u.matchContacts(q, false))
	if len(contacts) == 0 {
		switch {
		case q != "" && len(rows) == 0:
			rows = append(rows, func(gtx C) D { return u.ncNote(gtx, "No results found for '"+q+"'") })
		case q == "" && len(nc.contacts) == 0:
			rows = append(rows, func(gtx C) D {
				return u.ncNote(gtx, "Your contacts on WhatsApp show here once your phone has synced them. Type a phone number with its country code to message it.")
			})
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeaderBtn(gtx, "New chat", "nc:dial", dialpadGlyph) }),
		layout.Rigid(func(gtx C) D { return u.ncSearch(gtx, &nc.search, "Search name, number or @username") }),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &nc.list, len(rows)+len(contacts), func(gtx C, i int) D {
				if i < len(rows) {
					return rows[i](gtx)
				}
				r := contacts[i-len(rows)]
				if r.heading != "" {
					return u.contactHeading(gtx, r.heading)
				}
				c := r.contact
				// WhatsApp shows a contact's About under the name.
				return u.ncRow(gtx, u.btn("nc:c:"+c.ID), u.contactPic(c), c.Name, c.About)
			})
		}),
	)
}

// layoutMembersPage is Add group members: the picked members as chips,
// a search field under them, every contact below with the picked ones
// highlighted, and a green Next pill, like WhatsApp's.
func (u *UI) layoutMembersPage(gtx C) D {
	nc := &u.newChat
	q := trimSpace(nc.members.Text())
	contacts := u.matchContacts(q, false)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeader(gtx, "Add group members") }),
		layout.Rigid(func(gtx C) D {
			if len(nc.picked) == 0 {
				return D{}
			}
			return layout.Inset{Left: 25, Right: 25, Bottom: 10}.Layout(gtx, u.memberChips)
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 23, Right: 23, Bottom: 11}.Layout(gtx, func(gtx C) D {
				return u.searchFieldClear(gtx, &nc.members, "Search name or number", "nc:mclear")
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			if len(contacts) == 0 {
				msg := "No contacts to add"
				if q != "" {
					msg = "No results found for '" + q + "'"
				}
				return u.ncNote(gtx, msg)
			}
			rows := nc.contactRows(contacts)
			return u.scrollList(gtx, &nc.mlist, len(rows), func(gtx C, i int) D {
				if rows[i].heading != "" {
					return u.contactHeading(gtx, rows[i].heading)
				}
				c := rows[i].contact
				on := nc.pickedAt(c.ID) >= 0
				pic := u.contactPic(c)
				if on {
					pic = u.pickedPic(pic)
				}
				return u.ncRowSel(gtx, u.btn("nc:m:"+c.ID), pic, u.label(17, c.Name, u.pal.Text, labelOpts{maxLines: 1}).Layout, c.About, on)
			})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 30, Right: 30, Top: 14, Bottom: 28}.Layout(gtx, func(gtx C) D {
				return u.wideButton(gtx, "nc:next", "Next", len(nc.picked) == 0)
			})
		}),
	)
}

// pickedPic is a picture with a green check badge at its lower right.
func (u *UI) pickedPic(pic layout.Widget) layout.Widget {
	return func(gtx C) D {
		p := u.pal
		d := pic(gtx)
		b := gtx.Dp(18)
		c := image.Pt(d.Size.X-b/2+gtx.Dp(1), d.Size.Y-b/2+gtx.Dp(1))
		fillCircle(gtx, c, b/2+gtx.Dp(2), mix(p.Panel, p.Green, 0.18))
		fillCircle(gtx, c, b/2, p.Green)
		tk := record(gtx, iconW(icTick, 13, p.OnGreen))
		tk.at(gtx, c.X-tk.size.X/2, c.Y-tk.size.Y/2)
		return d
	}
}

// memberChips lays the picked members out as chips that wrap.
func (u *UI) memberChips(gtx C) D {
	nc := &u.newChat
	w := gtx.Constraints.Max.X
	gap, rowGap := gtx.Dp(6), gtx.Dp(8)
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Max: image.Pt(w, gtx.Constraints.Max.Y)}
	x, y, lineH := 0, 0, 0
	for _, c := range nc.picked {
		c := c
		pt := record(cgtx, func(gtx C) D { return u.memberChip(gtx, c) })
		if x > 0 && x+pt.size.X > w {
			x, y, lineH = 0, y+lineH+rowGap, 0
		}
		pt.at(gtx, x, y)
		x += pt.size.X + gap
		lineH = max(lineH, pt.size.Y)
	}
	return D{Size: image.Pt(w, y+lineH)}
}

// memberChip is a picked member: picture, name and a cross to unpick.
func (u *UI) memberChip(gtx C, c model.Contact) D {
	p := u.pal
	h := gtx.Dp(36)
	name := record(gtx, u.label(15, c.Name, p.Text, labelOpts{maxLines: 1}).Layout)
	maxName := gtx.Constraints.Max.X - h - gtx.Dp(8+28)
	nameW := min(name.size.X, max(0, maxName))
	w := h + gtx.Dp(8) + nameW + gtx.Dp(4+24+2)
	fillRRect(gtx, image.Rect(0, 0, w, h), h/2, mix(p.Panel, p.Text, 0.05))
	at := op.Offset(image.Pt(gtx.Dp(4), gtx.Dp(4))).Push(gtx.Ops)
	u.avatar(gtx, c.ID, c.Name, false, 28)
	at.Pop()
	cl := clip.Rect{Max: image.Pt(h+gtx.Dp(8)+nameW, h)}.Push(gtx.Ops)
	name.at(gtx, h+gtx.Dp(8), (h-name.size.Y)/2)
	cl.Pop()
	t := op.Offset(image.Pt(w-gtx.Dp(26), (h-gtx.Dp(24))/2)).Push(gtx.Ops)
	u.iconButton(gtx, u.btn("nc:x:"+c.ID), icClose, 24, 16, p.TextSecondary)
	t.Pop()
	return D{Size: image.Pt(w, h)}
}

// ncButton is the green round button at the bottom of a page, which
// rises in while on. busy grays it out.
func (u *UI) ncButton(gtx C, key string, in *tween, ic *icon.Icon, on, busy bool, bg color.NRGBA) D {
	p := u.pal
	v := easeOut(in.step(gtx, on, durGrow))
	h := gtx.Dp(96)
	w := gtx.Constraints.Max.X
	if v == 0 {
		return D{Size: image.Pt(w, lerpInt(0, h, v))}
	}
	sz := gtx.Dp(54)
	c := u.btn(key)
	t := op.Offset(image.Pt((w-sz)/2, (h-sz)/2+int(float32(h)*(1-v)))).Push(gtx.Ops)
	bgtx := gtx
	if !on || busy {
		var done func()
		bgtx, done = fadeOut(bgtx)
		defer done()
	}
	clickable(bgtx, c, func(gtx C) D {
		col := mix(p.Green, p.Text, 0.1*u.hover(gtx, c))
		if busy {
			col = mix(col, bg, 0.5)
		}
		fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, col)
		return centerIn(gtx, sz, iconW(ic, 28, p.OnGreen))
	})
	t.Pop()
	return D{Size: image.Pt(w, h)}
}

// layoutNewGroupPage is New group: the picture, the name and the
// disappearing messages timer, then a green check to create it.
func (u *UI) layoutNewGroupPage(gtx C) D {
	nc := &u.newChat
	p := u.pal
	timer := "Off"
	if nc.disappearing > 0 {
		timer = durationLabel(nc.disappearing)
	}
	chevron := func(gtx C) D { return layout.Inset{Right: 6}.Layout(gtx, iconW(icChevronRight, 22, p.TextSecondary)) }
	g := settingsGeom
	g.textLeft = 16
	rows := []layout.Widget{
		func(gtx C) D {
			return layout.Inset{Top: 36, Bottom: 52}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.N.Layout(gtx, u.groupPhotoButton)
			})
		},
		func(gtx C) D { return u.emojiField(gtx, "nc:gemoji", &nc.name, "Group subject (optional)") },
		func(gtx C) D { return layout.Spacer{Height: 64}.Layout(gtx) },
		func(gtx C) D {
			return u.layoutListItem(gtx, u.btn("nc:timer"), listItem{title: "Disappearing messages", sub: timer, trailing: chevron}, g)
		},
		func(gtx C) D {
			return u.layoutListItem(gtx, u.btn("nc:perms"), listItem{title: "Group permissions", trailing: chevron}, g)
		},
		func(gtx C) D {
			// WhatsApp's ✓ sits under the rows and is always there: the
			// subject is optional.
			return u.ncButton(gtx, "nc:create", &nc.createIn, icTick, true, nc.creating, p.Panel)
		},
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeader(gtx, "New group") }),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &nc.glist, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
		}),
	)
}

// layoutGroupPermsPage is a new group's Group permissions.
func (u *UI) layoutGroupPermsPage(gtx C) D {
	nc := &u.newChat
	pm := &nc.perms
	row := func(key string, ic *icon.Icon, title, sub string, on *bool, inverted bool) layout.Widget {
		return func(gtx C) D {
			b := u.btn("ngperm:" + key)
			if b.Clicked(gtx) {
				*on = !*on
			}
			v := *on
			if inverted {
				v = !v
			}
			g := infoGeom
			g.subHeight, g.padRight = 72, 0
			return u.layoutListItem(gtx, b, listItem{ic: ic, title: title, sub: sub,
				trailing: u.infoSwitch("ngperm:"+key, v)}, g)
		}
	}
	rows := []layout.Widget{
		u.infoSection("Members can:", false),
		row("edit", icEdit, "Edit group settings",
			"This includes the name, icon, description, disappearing message timer, and the ability to pin, keep or unkeep messages.", &pm.locked, true),
		row("send", icChats, "Send new messages", "", &pm.announce, true),
		row("addmembers", icPersonAdd, "Add other members", "", &pm.adminsAdd, true),
		u.infoSection("Admins can:", false),
		row("approve", icPersonAddFill, "Approve new members",
			"When turned on, admins must approve anyone who wants to join this group.", &pm.approval, false),
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeader(gtx, "Group permissions") }),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &nc.plist, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
		}),
	)
}

// groupPhotoButton is the new group's picture, or a gray circle asking
// for one.
func (u *UI) groupPhotoButton(gtx C) D {
	nc := &u.newChat
	p := u.pal
	c := u.btn("nc:photo")
	px := gtx.Dp(150)
	return clickable(gtx, c, func(gtx C) D {
		r := image.Rect(0, 0, px, px)
		if nc.photo != nil {
			data := nc.photo
			if e := u.images.get("ngp:"+itoa(nc.photoN), avatarPx*2, func() []byte { return data }); e.state == imgReady {
				cl := clip.UniformRRect(r, px/2).Push(gtx.Ops)
				paintCover(gtx, e.op, e.size, r)
				// Darken on hover, like WhatsApp, to say it can change.
				fillRect(gtx, r, faded(rgb(0x000000), 0.3*u.hover(gtx, c)))
				cl.Pop()
				return D{Size: r.Size()}
			}
		}
		fillCircle(gtx, image.Pt(px/2, px/2), px/2, mix(p.Panel, p.Text, 0.03+0.05*u.hover(gtx, c)))
		inner := record(gtx, func(gtx C) D {
			gtx.Constraints = layout.Constraints{Max: image.Pt(px-gtx.Dp(24), px)}
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(iconW(icAddPhoto, 28, p.Text)),
				layout.Rigid(layout.Spacer{Height: 6}.Layout),
				layout.Rigid(func(gtx C) D {
					l := u.label(14.5, "Add group icon", p.Text, labelOpts{align: text.Middle})
					l.MaxLines = 2
					return l.Layout(gtx)
				}),
			)
		})
		inner.at(gtx, (px-inner.size.X)/2, (px-inner.size.Y)/2)
		return D{Size: r.Size()}
	})
}
