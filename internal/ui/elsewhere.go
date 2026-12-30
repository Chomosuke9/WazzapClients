package ui

import (
	"cmp"
	"context"
	"errors"
	"image"
	"image/color"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/auto"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// Accounts of another computer: WazzapClients there gives them through its
// Smartwatch access (control.go), and here they're accounts of the
// switcher like the others, whose backend is remote/client's. They're
// added with "Connect to another computer", under "Add account" and on the
// login screen: with that computer's address and token, or both in one
// connection code, which its Smartwatch page copies.

// OpenAccount opens the backend of an account of l: that of another
// computer, or one linked here, which open opens from its data directory.
func OpenAccount(l *accounts.List, dir string, open func(path string) (model.Backend, error)) (model.Backend, error) {
	return accountOpener(l, dir, open)()
}

// accountOpener is OpenAccount for later, on another goroutine: l is the
// UI goroutine's.
func accountOpener(l *accounts.List, dir string, open func(path string) (model.Backend, error)) func() (model.Backend, error) {
	path := l.Path(dir)
	if a := l.Find(dir); a != nil && a.Remote != nil {
		c := clientConfig(*a.Remote, a.ID)
		return func() (model.Backend, error) {
			b, err := client.Open(path, c)
			if err != nil {
				return nil, err // not a nil *client.Backend
			}
			return b, nil
		}
	}
	return func() (model.Backend, error) { return open(path) }
}

func clientConfig(r accounts.Remote, id string) client.Config {
	return client.Config{URL: r.URL, Token: r.Token, Dir: r.Dir, Computer: r.Computer, ID: id}
}

// clientOf is the client under a backend of withAuto's, or nil for an
// account linked here.
func clientOf(b model.Backend) *client.Backend {
	if hb, ok := b.(hostBackend); ok {
		b = hb.Backend
	}
	if a, ok := b.(*auto.Backend); ok {
		b = a.Backend
	}
	c, _ := b.(*client.Backend)
	return c
}

// elsewhere names the computer the open account is on, "" for this one.
func (u *UI) elsewhere() string {
	if c := clientOf(u.backend); c != nil {
		return c.Computer()
	}
	return ""
}

// useElsewhere adds an account of another computer and opens it. One
// that's here already gets the new address and token.
func (h *host) useElsewhere(r accounts.Remote, a wire.Account) {
	l := h.o.Accounts
	if l == nil || h.o.Open == nil {
		return
	}
	for i := range l.Accounts {
		x := &l.Accounts[i]
		if x.Remote == nil || h.forget[x.Dir] || x.Remote.Dir != r.Dir || x.Remote.Computer != r.Computer || x.ID != a.ID {
			continue
		}
		x.Remote = &r
		h.saveAccounts()
		b := h.b
		if bg := h.bg[x.Dir]; bg != nil {
			b = bg.b
		} else if x.Dir != l.Active {
			b = nil
		}
		if c := clientOf(b); c != nil {
			c.Reconnect(clientConfig(r, a.ID))
		}
		if x.Dir == l.Active {
			h.toast("Connecting to " + r.Computer + " again…")
			return
		}
		h.switchAccount(x.Dir)
		return
	}
	dir, err := l.AddApart()
	if err != nil {
		h.toast("Couldn't add the account: " + err.Error())
		return
	}
	x := l.Find(dir)
	x.ID, x.Name, x.Phone, x.Remote = a.ID, a.Name, a.Phone, &r
	h.saveAccounts()
	h.switchAccount(dir)
}

// freshen gives b, the backend of the account with dir that just opened,
// the address and token it has now: they may have changed since it began to
// open.
func (h *host) freshen(dir string, b model.Backend) {
	if a, c := h.o.Accounts.Find(dir), clientOf(b); a != nil && a.Remote != nil && c != nil {
		c.Moved(clientConfig(*a.Remote, a.ID))
	}
}

// forgetElsewhere takes an account of another computer, not the open one,
// off the list. While its backend is opening it only leaves the switcher:
// the rest waits until it has opened, since its directory may go to another
// account once it's off the list.
func (h *host) forgetElsewhere(dir string) {
	bg := h.bg[dir]
	if s := h.switching; s != nil && s.dir == dir || bg != nil && bg.opening {
		if h.forget == nil {
			h.forget = map[string]bool{}
		}
		h.forget[dir] = true
		h.refreshAccounts()
		return
	}
	h.forgetNow(dir)
}

func (h *host) forgetNow(dir string) {
	delete(h.forget, dir)
	label := h.accountLabel(dir)
	h.stopBg(dir)
	h.awaitClosed(dir) // its directory goes next
	if err := h.o.Accounts.Remove(dir); err != nil {
		log.Printf("remove account: %v", err)
	}
	h.saveAccounts()
	h.refreshAccounts()
	h.toast("Disconnected " + label)
}

// connectCode is a server's address and token in one, to paste on the
// other computer: the address with the token after a #, which browsers
// don't send.
func connectCode(address, token string) string { return address + "/#" + token }

// parseAddress reads what was typed as another computer's address: a
// connection code too, whose token it returns, and an address without its
// scheme or port. Spaces and line breaks are what mail and chats wrap a long
// one with.
func parseAddress(s string) (address, token string, err error) {
	bad := errors.New("That address isn't valid. It looks like http://100.64.0.1:8642.")
	s, token, _ = strings.Cut(strings.Join(strings.Fields(s), ""), "#")
	if s == "" {
		return "", token, errors.New("Enter the other computer's address.")
	}
	if ip := net.ParseIP(s); ip != nil && ip.To4() == nil {
		s = "[" + s + "]"
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", token, bad
	}
	host := u.Host
	if u.Port() == "" && u.Scheme == "http" {
		host = net.JoinHostPort(u.Hostname(), strconv.Itoa(remote.DefaultPort))
	}
	// The page a headless one links on is where its address was seen, maybe.
	path := strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/login")
	return u.Scheme + "://" + host + path, token, nil
}

// farAccounts are the accounts on another computer, as an account's page
// here shows and changes them (farSection).
type farAccounts struct {
	c    *wire.Computer
	at   time.Time
	busy bool
	err  string
}

// farFor is how long they count as new while their page is drawn anew.
const farFor = 15 * time.Second

// manageFar is client.Manage, or Look for ""; tests replace it.
var manageFar = func(ctx context.Context, r *accounts.Remote, what string, mode int) (*wire.Computer, error) {
	if what == "" {
		return client.Look(ctx, r.URL, r.Token)
	}
	return client.Manage(ctx, r.URL, r.Token, what, r.Dir, mode)
}

// farAccount is the account a as its own computer has it, nil while that
// isn't known: it's asked for then.
func (u *UI) farAccount(a *accountRow) (*wire.Account, *farAccounts) {
	f := u.far[a.Dir]
	if f == nil {
		f = &farAccounts{}
		if u.far == nil {
			u.far = map[string]*farAccounts{}
		}
		u.far[a.Dir] = f
	}
	if !f.busy && u.now().Sub(f.at) > farFor {
		u.doFar(a, "", 0, nil)
	}
	if f.c != nil {
		for i := range f.c.Accounts {
			if x := &f.c.Accounts[i]; x.Dir == a.Remote.Dir {
				return x, f
			}
		}
	}
	return nil, f
}

// doFar asks for the accounts there, or changes them (client.Manage), and
// calls done once it did.
func (u *UI) doFar(a *accountRow, what string, mode int, done func(c *wire.Computer)) {
	f, r := u.far[a.Dir], *a.Remote
	f.busy = true
	u.slashDo(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), lookTimeout)
		defer cancel()
		c, err := manageFar(ctx, &r, what, mode)
		return func() {
			f.busy, f.at = false, u.now()
			u.settings.stale = true
			if err != nil {
				if f.err = err.Error(); what != "" {
					u.toast(f.err)
				}
				return
			}
			f.c, f.err = c, ""
			if done != nil {
				done(c)
			}
		}
	})
}

// farSection is how an account of another computer runs there, on its page:
// nobody may be at that computer (cmd/wazzap -headless).
func (u *UI) farSection(a *accountRow) []settingsSection {
	x, f := u.farAccount(a)
	at, name := a.Remote.Computer, u.accountName(a)
	sec := settingsSection{title: "On " + at}
	switch {
	case x == nil && f.err != "":
		sec.rows = []settingRow{{key: "far:err", ic: icInfo, title: "Couldn't ask " + at, sub: f.err}}
		return []settingsSection{sec}
	case x == nil && f.c != nil:
		return nil // it isn't there any more
	case x == nil:
		sec.rows = []settingRow{{key: "far:wait", ic: icDevices, title: "Asking " + at + "…"}}
		return []settingsSection{sec}
	}
	mode := accounts.Mode(x.Background)
	sec.note = "How " + name + " runs on " + at + " while no other computer uses it and another account is open there. " +
		"Its bots answer only while it's connected."
	for _, m := range append(append([]accounts.Mode{accounts.Off}, accounts.Checks...), accounts.Always) {
		sec.rows = append(sec.rows, settingRow{key: "far:mode:" + strconv.Itoa(int(m)), kind: setRadio, title: m.String(), on: mode == m,
			run: func() { u.doFar(a, "mode", int(m), nil) }})
	}
	return []settingsSection{sec, {rows: []settingRow{
		{key: "far:add", ic: icPersonAdd, title: "Link another account on " + at, sub: "Scan its QR code here; it stays connected there", run: func() {
			u.confirm("Link another account on "+at+"?", at+" opens a new account, whose QR code shows here to scan with your phone. The one open there now goes on in the background.",
				dialogButton{label: "Link", primary: true, run: func() {
					u.doFar(a, "add", 0, func(c *wire.Computer) {
						if r := *a.Remote; u.host != nil {
							r.Dir = c.Added
							u.host.useElsewhere(r, wire.Account{Dir: c.Added})
						}
					})
				}})
		}},
		{key: "far:logout", ic: icLogout, title: "Log out on " + at, danger: true, sub: "Unlinks it from WhatsApp there, for every computer that uses it", run: func() {
			u.confirm("Log out of "+name+" on "+at+"?", "It's unlinked from WhatsApp there, and "+at+" deletes its messages and stops its bots. To use it again, link it with your phone.",
				dialogButton{label: "Log out", primary: true, danger: true, run: func() {
					u.doFar(a, "logout", 0, func(*wire.Computer) { u.toast("Logged out on " + at) })
				}})
		}},
	}}}
}

// connectState is the Connect to another computer dialog's.
type connectState struct {
	addr, token widget.Editor
	looking     int // counts the looks: an answer to an earlier one is dropped
	busy        bool
	err         string
	tried       string // what err is about: it goes once something else is typed
	// found is the computer, once it answered with several accounts, and
	// at how to reach it.
	found *wire.Computer
	at    accounts.Remote
	list  widget.List
}

// lookTimeout is how long the dialog waits for the other computer.
const lookTimeout = 15 * time.Second

// lookElsewhere asks a computer for its accounts; tests replace it.
var lookElsewhere = client.Look

func (u *UI) openConnect() {
	n := u.connect.looking + 1
	u.connect = connectState{looking: n}
	s := &u.connect
	s.addr.SingleLine, s.addr.Submit = true, true
	s.token.SingleLine, s.token.Submit = true, true
	s.list.Axis = layout.Vertical
	u.acctMenu.open, u.menu.open = false, false
	u.dialog = dialogState{kind: dialogConnect}
	u.requestFocus(&s.addr)
}

// typed is what the dialog's fields hold.
func (s *connectState) typed() string { return s.addr.Text() + "\n" + s.token.Text() }

// startConnect looks for the accounts of the computer typed in.
func (u *UI) startConnect() {
	s := &u.connect
	s.tried = s.typed()
	address, token, err := parseAddress(s.addr.Text())
	token = cmp.Or(strings.Join(strings.Fields(s.token.Text()), ""), token)
	switch {
	case err != nil:
		s.err = err.Error()
		return
	case token == "":
		s.err = "Enter the other computer's token."
		return
	case u.host != nil && u.host.remote != nil && token == u.backend.Pref(prefRemoteToken):
		s.err = "That's this computer's own code. Paste it in " + appName + " on the other computer."
		return
	}
	s.looking++
	s.busy, s.err = true, ""
	n, look := s.looking, lookElsewhere
	u.slashDo(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), lookTimeout)
		defer cancel()
		c, err := look(ctx, address, token)
		return func() {
			s := &u.connect
			if s.looking != n || u.dialog.kind != dialogConnect || !u.dialog.isOpen() {
				return
			}
			s.busy = false
			switch {
			case err != nil:
				s.err = err.Error()
			case len(c.Accounts) == 0:
				s.err = "There's no account on " + c.Name + "."
			default:
				s.at = accounts.Remote{URL: address, Token: token, Computer: cmp.Or(c.Name, "another computer")}
				if len(c.Accounts) == 1 {
					u.pickConnect(c.Accounts[0])
					return
				}
				s.found = c
			}
		}
	})
}

func (u *UI) pickConnect(a wire.Account) {
	r := u.connect.at
	r.Dir = a.Dir
	u.closeDialog()
	if u.host != nil {
		h := u.host
		h.useElsewhere(r, a)
	}
}

// connectPanel is the Connect to another computer dialog: its address and
// token, then its accounts if there are several.
func (u *UI) connectPanel(gtx C) D {
	s := &u.connect
	p := u.pal
	open := u.dialog.isOpen()
	submit := false
	for _, ed := range []*widget.Editor{&s.addr, &s.token} {
		for {
			ev, ok := ed.Update(gtx)
			if !ok {
				break
			}
			switch ev.(type) {
			case widget.SubmitEvent:
				submit = true
			case widget.ChangeEvent:
				if s.err != "" && s.typed() != s.tried {
					s.err = ""
				}
				// A connection code fills in both.
				if at, token, found := strings.Cut(s.addr.Text(), "#"); found && ed == &s.addr {
					s.addr.SetText(strings.TrimRight(at, "/"))
					s.token.SetText(strings.Join(strings.Fields(token), ""))
				}
			}
		}
	}
	if open && u.btn("connect:close").Clicked(gtx) {
		u.closeDialog()
	}
	if open && !s.busy && s.found == nil && (u.btn("connect:go").Clicked(gtx) || submit) {
		u.startConnect()
	}
	w := min(gtx.Dp(440), gtx.Constraints.Max.X-gtx.Dp(32))
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	return layout.Inset{Left: 20, Right: 20, Top: 14, Bottom: 20}.Layout(gtx, func(gtx C) D {
		title := "Connect to another computer"
		if s.found != nil {
			title = "Accounts on " + s.at.Computer
		}
		body := u.connectForm
		if s.found != nil {
			body = u.connectAccounts
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("connect:close"), icClose, 40, 24, p.IconStrong) }),
					layout.Rigid(layout.Spacer{Width: 14}.Layout),
					layout.Flexed(1, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return u.label(19, title, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout(gtx)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: 14}.Layout),
			layout.Rigid(func(gtx C) D { return layout.Inset{Left: 10, Right: 10}.Layout(gtx, body) }),
		)
	})
}

func (u *UI) connectForm(gtx C) D {
	s := &u.connect
	p := u.pal
	note := func(size unit.Sp, txt string, col color.NRGBA) layout.Widget {
		return func(gtx C) D {
			l := u.label(size, txt, col)
			l.MaxLines = 0
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return l.Layout(gtx)
		}
	}
	children := []layout.FlexChild{
		layout.Rigid(note(15, "Use a WhatsApp account that is linked on another computer, through "+appName+" there. "+
			"On that computer, turn on Settings > Extra features > Smartwatch and remote, and copy its connection code.", p.TextSecondary)),
		layout.Rigid(layout.Spacer{Height: 18}.Layout),
		layout.Rigid(func(gtx C) D { return u.floatingField(gtx, &s.addr, "Address or connection code", "") }),
		layout.Rigid(layout.Spacer{Height: 12}.Layout),
		layout.Rigid(func(gtx C) D { return u.floatingField(gtx, &s.token, "Token", "") }),
	}
	if s.err != "" {
		children = append(children, layout.Rigid(layout.Spacer{Height: 10}.Layout), layout.Rigid(note(14, s.err, p.Danger)))
	}
	children = append(children,
		layout.Rigid(layout.Spacer{Height: 22}.Layout),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					if !s.busy {
						return D{Size: image.Pt(gtx.Constraints.Max.X, 0)}
					}
					d := gtx
					d.Constraints = layout.Exact(image.Pt(gtx.Dp(24), gtx.Dp(24)))
					l := material.Loader(u.th)
					l.Color = p.Green
					l.Layout(d)
					return D{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(24))}
				}),
				layout.Rigid(func(gtx C) D {
					return u.dialogButton(gtx, "connect:go", dialogButton{label: "Connect", primary: true, disabled: s.busy || s.addr.Len() == 0})
				}),
			)
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// connectAccounts lists the accounts of the computer found.
func (u *UI) connectAccounts(gtx C) D {
	s := &u.connect
	p := u.pal
	as := s.found.Accounts
	for i, a := range as {
		if u.btn("connect:acct:"+itoa(i)).Clicked(gtx) && u.dialog.isOpen() {
			u.pickConnect(a)
			break
		}
	}
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(360))
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, len(as)*gtx.Dp(60))
	gtx.Constraints.Min = gtx.Constraints.Max
	return u.scrollList(gtx, &s.list, len(as), func(gtx C, i int) D {
		a := as[i]
		return u.acctMenuItem(gtx, u.btn("connect:acct:"+itoa(i)), func(gtx C) D {
			return u.avatarOf(gtx, a.ID, avatarPerson, 40)
		}, func(gtx C) D {
			name := cmp.Or(a.Name, a.Phone, "Not linked yet")
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label(15, name, p.Text).Layout),
				layout.Rigid(layout.Spacer{Height: 2}.Layout),
				layout.Rigid(u.label(13, cmp.Or(a.Phone, "Shows its QR code here"), p.TextSecondary).Layout),
			)
		}, iconW(icChevronRight, 20, p.Icon))
	})
}

// layoutLoginConnect is the login screen's way to an account that is
// linked on another computer. rest is its color while nothing points at it.
func (u *UI) layoutLoginConnect(gtx C, rest color.NRGBA) D {
	if len(u.accounts) == 0 {
		return D{} // there is only this account (a preview)
	}
	p := u.pal
	c := &u.login.connect
	if c.Clicked(gtx) {
		u.openConnect()
	}
	gtx.Constraints.Min = image.Point{}
	return clickable(gtx, c, func(gtx C) D {
		bg := mix(rest, p.MenuHover, u.hover(gtx, c))
		return background(gtx, bg, 18, func(gtx C) D {
			return vcenter(gtx, gtx.Dp(36), func(gtx C) D {
				return layout.Inset{Left: 14, Right: 16}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(iconW(icDevices, 20, p.Green)),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Rigid(u.label(14, "Use an account linked on another computer", p.Green, labelOpts{maxLines: 1}).Layout),
					)
				})
			})
		})
	})
}

// layoutLoginElsewhere is the login card's text when an account of another
// computer can't be used: why, and what to do about it.
func (u *UI) layoutLoginElsewhere(gtx C) D {
	p := u.pal
	if u.btn("elsewhere:again").Clicked(gtx) {
		u.openConnect()
		if l := u.host; l != nil && l.o.Accounts != nil {
			if a := l.o.Accounts.Current(); a != nil && a.Remote != nil {
				u.connect.addr.SetText(a.Remote.URL)
			}
		}
	}
	if u.btn("elsewhere:out").Clicked(gtx) {
		u.confirmLogout()
	}
	why := u.label(16, u.conn.Err, p.Text)
	why.MaxLines = 0
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.label(28, "Can't use this account", p.Text, labelOpts{weight: font.Light, maxLines: 1}).Layout),
		layout.Rigid(layout.Spacer{Height: 24}.Layout),
		layout.Rigid(why.Layout),
		layout.Rigid(layout.Spacer{Height: 28}.Layout),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.dialogButton(gtx, "elsewhere:again", dialogButton{label: "Connect again", primary: true})
				}),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Rigid(func(gtx C) D { return u.dialogButton(gtx, "elsewhere:out", dialogButton{label: "Disconnect"}) }),
			)
		}),
	)
}
