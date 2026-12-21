package ui

import (
	"fmt"
	"image"
	"math"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

type channelState struct {
	add, discover widget.Clickable
	search        widget.Editor
	list          widget.List
	// discovering is set once Discover more asked for more suggestions.
	discovering bool
	// creating is set while the channel New channel asked for is being
	// made.
	creating bool
	// privacyGone are the channels whose preview's privacy bar was closed.
	privacyGone map[string]bool
}

// followers formats a follower count the way WhatsApp does: 17K, 736K,
// 1.4M. Counts are truncated, with one decimal below 10.
func followers(n int) string {
	switch {
	case n <= 0:
		return "Channel"
	case n == 1:
		return "1 follower"
	}
	return compactCount(n) + " followers"
}

// compactCount formats a count the way WhatsApp does: 28, 5.8K, 736K,
// 1.4M. Counts are truncated, with one decimal below 10.
func compactCount(n int) string {
	short := func(v float64, unit string) string {
		if v < 10 {
			return strings.TrimSuffix(fmt.Sprintf("%.1f", math.Floor(v*10)/10), ".0") + unit
		}
		return fmt.Sprintf("%d", int(v)) + unit
	}
	if localeLakh {
		// India's locales count in lakhs and crores, as WhatsApp does
		// there: 52.4L, 1.2Cr, one decimal kept.
		one := func(v float64, unit string) string {
			return strings.TrimSuffix(fmt.Sprintf("%.1f", math.Floor(v*10)/10), ".0") + unit
		}
		switch {
		case n >= 10_000_000:
			return one(float64(n)/1e7, "Cr")
		case n >= 100_000:
			return one(float64(n)/1e5, "L")
		case n >= 1_000:
			return short(float64(n)/1e3, "K")
		}
		return fmt.Sprintf("%d", max(n, 0))
	}
	switch {
	case n >= 1_000_000:
		return short(float64(n)/1e6, "M")
	case n >= 1_000:
		return short(float64(n)/1e3, "K")
	}
	return fmt.Sprintf("%d", max(n, 0))
}

func isChannelID(id string) bool { return strings.HasSuffix(id, "@newsletter") }

// channelByID finds a channel you follow, or one suggested to you, which
// opens to show its posts before you follow it.
func (u *UI) channelByID(id string) *model.Channel {
	if !isChannelID(id) {
		return nil
	}
	for _, list := range [][]*model.Channel{u.channels, u.suggested, u.viewed} {
		for _, ch := range list {
			if ch.ID == id {
				return ch
			}
		}
	}
	return nil
}

// followedChannel finds a channel you follow.
func (u *UI) followedChannel(id string) *model.Channel {
	for _, ch := range u.channels {
		if ch.ID == id {
			return ch
		}
	}
	return nil
}

// ownsChannel reports whether id is a channel you can post in.
func (u *UI) ownsChannel(id string) bool {
	ch := u.channelByID(id)
	return ch != nil && ch.Owner && ch.Following
}

// channelChat adapts a channel to the chat row and conversation views.
func channelChat(ch *model.Channel) *model.Chat {
	// WhatsApp doesn't mark muted channels in the list.
	c := &model.Chat{ID: ch.ID, Name: ch.Name, Unread: ch.Unread, Time: ch.Time}
	if ch.Last != nil {
		// Channel posts have no delivery receipts: your own channel's last
		// post shows one tick once sent, as WhatsApp's list does, and
		// others' none.
		last := *ch.Last
		if last.FromMe && last.Receipt != model.Pending && last.Receipt != model.Failed {
			last.Receipt = model.Sent
		}
		c.Last = &last
	}
	return c
}

// layoutChannelList draws the Channels page: followed channels, then
// suggestions with Follow buttons.
func (u *UI) layoutChannelList(gtx C) D {
	q := ""
	if len(u.channels) > 0 { // without any there's no search
		q = strings.ToLower(trimSpace(u.channel.search.Text()))
	}
	var followed []*model.Channel
	for _, ch := range u.channels {
		if q == "" || strings.Contains(strings.ToLower(ch.Name), q) {
			followed = append(followed, ch)
		}
	}
	suggested := u.suggested
	if q != "" {
		suggested = nil
	}
	more := !u.channel.discovering
	n := len(followed)
	if len(suggested) > 0 {
		n += 1 + len(suggested) + 1 // heading, suggestions, "Discover more" (or the end's margin)
	}
	if u.channel.add.Clicked(gtx) {
		u.ctx = ctxMenu{kind: ctxChannelAdd, at: u.mouse}
	}
	if u.channel.discover.Clicked(gtx) && more {
		u.channel.discovering = true
		u.backend.DiscoverChannels()
	}
	if u.btn("channel-create").Clicked(gtx) {
		u.openCreateChannel()
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.pageHeader(gtx, "Channels", u.headerButton(&u.channel.add, icAddCircle, 27))
		}),
		layout.Rigid(func(gtx C) D {
			if len(u.channels) == 0 {
				return D{}
			}
			return u.searchBox(gtx, &u.channel.search, "Search")
		}),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &u.channel.list, n, func(gtx C, i int) D {
				if i < len(followed) {
					if i == 0 {
						return layout.Inset{Top: 2.5}.Layout(gtx, func(gtx C) D { return u.channelRow(gtx, followed[i]) })
					}
					return u.channelRow(gtx, followed[i])
				}
				i -= len(followed)
				switch {
				case i == 0 && len(u.channels) == 0:
					return u.noChannelsHeading(gtx)
				case i == 0:
					return u.sectionLabel(gtx, "Find channels to follow", layout.Inset{Left: 20, Top: 24, Bottom: 10},
						labelOpts{weight: font.SemiBold, maxLines: 1})
				case i <= len(suggested):
					return u.suggestedRow(gtx, suggested[i-1])
				}
				return u.channelButtons(gtx, more, len(u.channels) == 0)
			})
		}),
	)
}

// noChannelsHeading is over the suggestions while you follow no channel.
func (u *UI) noChannelsHeading(gtx C) D {
	p := u.pal
	return layout.Inset{Left: 20, Right: 20, Top: 4, Bottom: 14}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(u.label(20.5, "Stay updated on your favourite topics", p.Text, labelOpts{weight: font.Medium, maxLines: 2, align: text.Middle}).Layout),
			layout.Rigid(layout.Spacer{Height: 10}.Layout),
			layout.Rigid(u.label(15.2, "Find channels to follow below", p.TextSecondary, labelOpts{maxLines: 1, align: text.Middle}).Layout),
		)
	})
}

// channelButtons are under the suggestions: Discover more, and Create
// channel while you follow none.
func (u *UI) channelButtons(gtx C, more, create bool) D {
	children := make([]layout.FlexChild, 0, 3)
	if more {
		children = append(children, layout.Rigid(func(gtx C) D {
			return u.outlineButton(gtx, &u.channel.discover, icExplore, "Discover more")
		}))
	}
	if create {
		if more {
			children = append(children, layout.Rigid(layout.Spacer{Height: 10}.Layout))
		}
		children = append(children, layout.Rigid(func(gtx C) D {
			return u.outlineButton(gtx, u.btn("channel-create"), icAdd, "Create channel")
		}))
	}
	if len(children) == 0 {
		return layout.Spacer{Height: 20}.Layout(gtx)
	}
	return layout.Inset{Left: 20, Right: 30, Top: 14, Bottom: 20}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (u *UI) channelRow(gtx C, ch *model.Channel) D {
	c := channelChat(ch)
	click := u.btn("channel:" + ch.ID)
	if click.Clicked(gtx) {
		u.open(c)
		ch.Unread = 0
	}
	dims := u.chatRow(gtx, c, rowOpts{
		click:   click,
		sel:     u.sidebar.openSel.of(ch.ID),
		avatar:  func(gtx C) D { return u.avatarOf(gtx, ch.ID, avatarChannel, 51) },
		avatarW: 11,
		textGap: 15,
	})
	if u.rightClick(gtx, "channel:"+ch.ID, dims.Size) {
		u.ctx = ctxMenu{kind: ctxChannel, chatID: ch.ID, at: u.mouse}
	}
	return dims
}

// suggestedRow is a channel to follow: picture, name, follower count and a
// Follow button.
func (u *UI) suggestedRow(gtx C, ch *model.Channel) D {
	p := u.pal
	open := u.btn("suggested:" + ch.ID)
	if open.Clicked(gtx) {
		// Shown before following it, with a Follow button under its posts.
		u.open(channelChat(ch))
	}
	return layout.Inset{Left: 22, Right: 33.5}.Layout(gtx, func(gtx C) D {
		return vcenter(gtx, gtx.Dp(76), func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return clickable(gtx, open, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return u.avatarOf(gtx, ch.ID, avatarChannel, 51) }),
							layout.Rigid(layout.Spacer{Width: 19}.Layout),
							layout.Flexed(1, func(gtx C) D {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx C) D { return u.nameWithBadge(gtx, ch.Name, 17.5, p.Text, ch.Verified) }),
									layout.Rigid(layout.Spacer{Height: 2}.Layout),
									layout.Rigid(u.label(15.3, followers(ch.Followers), p.TextSecondary).Layout),
								)
							}),
						)
					})
				}),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Rigid(func(gtx C) D {
					c := u.btn("follow:" + ch.ID)
					if c.Clicked(gtx) {
						u.backend.FollowChannel(ch.ID)
					}
					return clickable(gtx, c, func(gtx C) D {
						bg := mix(p.ChipActive, p.Green, 0.15*u.hover(gtx, c))
						sz := image.Pt(gtx.Dp(76), gtx.Dp(34))
						fillRRect(gtx, image.Rectangle{Max: sz}, sz.Y/2, bg)
						gtx.Constraints = layout.Exact(sz)
						return layout.Center.Layout(gtx,
							u.label(15, "Follow", p.ChipActiveText, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout)
					})
				}),
			)
		})
	})
}

// outlineButton is a full-width pill with a thin border, an icon and a label.
func (u *UI) outlineButton(gtx C, c *widget.Clickable, ic *icon.Icon, txt string) D {
	p := u.pal
	return clickable(gtx, c, func(gtx C) D {
		sz := image.Pt(gtx.Constraints.Max.X, gtx.Dp(44))
		bg := mix(p.Panel, p.Hover, u.hover(gtx, c))
		borderRRect(gtx, image.Rectangle{Max: sz}, sz.Y/2, bg, p.ChipBorder)
		gtx.Constraints = layout.Exact(sz)
		return layout.Center.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(iconW(ic, 20, p.Green)),
				layout.Rigid(layout.Spacer{Width: 9}.Layout),
				layout.Rigid(u.label(15.5, txt, p.Green, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			)
		})
	})
}

// searchBox is the rounded search field under a page header.
func (u *UI) searchBox(gtx C, e *widget.Editor, hint string) D {
	p := u.pal
	return layout.Inset{Left: 23, Right: 23, Bottom: 11}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return background(gtx, p.Search, 22, func(gtx C) D {
			return vcenter(gtx, gtx.Dp(43), func(gtx C) D {
				return layout.Inset{Left: 14, Right: 8}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(iconW(icSearch, 22, p.TextSecondary)),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(1, func(gtx C) D {
							ed := u.editor(e, hint)
							ed.TextSize = 15.5
							ed.Color = p.Text
							ed.HintColor = p.TextSecondary
							return ed.Layout(gtx)
						}),
					)
				})
			})
		})
	})
}
