package wa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"go.mau.fi/util/jsontime"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/photo"
	"github.com/chomosuke9/wazzapclients/internal/protojs"
	"github.com/chomosuke9/wazzapclients/internal/video"
	"github.com/chomosuke9/wazzapclients/internal/webpanim"
)

// The functions of Baileys' sock that ask WhatsApp for something and give
// its answer (model.ScriptCalls), for the scripts the user adds. What the
// app has a way of its own for (sending, a group's name) goes that way
// instead, through the rest of Backend.

// scriptWait is how long one may take: WhatsApp may leave a question
// unanswered, and a script would wait for good.
const scriptWait = 90 * time.Second

// AltID implements model.Backend.
func (b *Backend) AltID(id string) string {
	j, err := types.ParseJID(id)
	cli := b.client()
	if err != nil || cli == nil {
		return ""
	}
	j = j.ToNonAD()
	var alt types.JID
	switch j.Server {
	case types.HiddenUserServer:
		if cli.Store.ID != nil && j.User == cli.Store.LID.User {
			return cli.Store.ID.ToNonAD().String()
		}
		alt, err = cli.Store.LIDs.GetPNForLID(b.ctx, j)
	case types.DefaultUserServer:
		alt, err = cli.Store.LIDs.GetLIDForPN(b.ctx, j)
	default:
		return ""
	}
	if err != nil || alt.IsEmpty() {
		return ""
	}
	return alt.ToNonAD().String()
}

// call is one ScriptCall: its arguments, read with the methods below. What's
// wrong with one ends the call before it does anything (badArg).
type call struct {
	b    *Backend
	ctx  context.Context
	cli  *whatsmeow.Client
	args []any
}

type badArg struct{ error }

func (c *call) fail(format string, a ...any) { panic(badArg{fmt.Errorf(format, a...)}) }

func (c *call) arg(i int) any {
	if i < len(c.args) {
		return c.args[i]
	}
	return nil
}

func (c *call) text(i int) string {
	switch v := c.arg(i).(type) {
	case nil:
	case string:
		return v
	case int64, float64, bool:
		return fmt.Sprint(v)
	default:
		c.fail("argument %d is text", i+1)
	}
	return ""
}

func (c *call) number(i int) int64 { return number(c.arg(i)) }

func number(v any) int64 {
	switch v := v.(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	case bool:
		if v {
			return 1
		}
	}
	return 0
}

func (c *call) on(i int) bool {
	switch v := c.arg(i).(type) {
	case bool:
		return v
	case string:
		return v == "on" || v == "true"
	}
	return c.number(i) != 0
}

func (c *call) object(i int) map[string]any {
	m, _ := c.arg(i).(map[string]any)
	return m
}

// jidOf reads a JID, or what has one as its id.
func (c *call) jidOf(v any) types.JID {
	if m, ok := v.(map[string]any); ok {
		v = m["id"]
	}
	s, _ := v.(string)
	j, err := types.ParseJID(strings.Replace(s, "@c.us", "@"+types.DefaultUserServer, 1))
	if err != nil || s == "" || !strings.Contains(s, "@") {
		c.fail("%q isn't a jid", s)
	}
	return j.ToNonAD()
}

func (c *call) jid(i int) types.JID { return c.jidOf(c.arg(i)) }

func (c *call) jids(i int) []types.JID {
	var out []types.JID
	l, ok := c.arg(i).([]any)
	if !ok && c.arg(i) != nil {
		l = []any{c.arg(i)}
	}
	for _, v := range l {
		out = append(out, c.jidOf(v))
	}
	return out
}

// rest are the arguments from i on, as JIDs: a list of them is one too.
func (c *call) rest(i int) []types.JID {
	var out []types.JID
	for ; i < len(c.args); i++ {
		out = append(out, c.jids(i)...)
	}
	return out
}

// picture is a picture's bytes, which JavaScript has read already.
func (c *call) picture(i int) []byte {
	d, ok := c.arg(i).([]byte)
	if !ok {
		c.fail("give a picture as a Buffer or { url }")
	}
	return d
}

// ScriptCall implements model.Backend.
func (b *Backend) ScriptCall(ctx context.Context, name string, args []any) (v any, err error) {
	if name == "listen" {
		b.scripting.Store(true)
		if len(args) > 0 && args[0] == "ws" {
			b.scriptNodes.Store(true)
		}
		return nil, nil
	}
	f := scriptCalls[name]
	if f == nil {
		return nil, errors.New("this app doesn't have it")
	}
	if scriptChanges(name) && b.Pref(model.PrefGhost) == "on" {
		return nil, errors.New("Turn off ghost mode first.")
	}
	cli := b.client()
	if cli == nil || !cli.IsConnected() {
		return nil, errors.New("you're offline")
	}
	ctx, cancel := context.WithTimeout(ctx, scriptWait)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			bad, ok := p.(badArg)
			if !ok {
				panic(p)
			}
			v, err = nil, bad.error
		}
	}()
	return f(&call{b: b, ctx: ctx, cli: cli, args: args})
}

// scriptChanges reports whether others may see what a call does: ghost mode
// refuses those.
func scriptChanges(name string) bool {
	for _, p := range []string{"fetch", "get", "resolve", "download", "upload", "encrypt", "stickerPack", "generate", "newsletterFetch", "newsletterMetadata",
		"newsletterSubscribers", "newsletterAdminCount", "groupGet", "groupRequestParticipantsList", "communityFetch"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

// text is a JID for a script, "" for none.
func jidText(j types.JID) any {
	if j.IsEmpty() {
		return nil
	}
	return j.String()
}

func unix(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Unix()
}

// done is a change's answer.
func done(err error) (any, error) { return nil, err }

// groupChanged has a group's details shown in the app are fetched again after a script
// changed them: the server tells the device that did it nothing.
func (b *Backend) groupChanged(j types.JID) {
	b.infoMu.Lock()
	delete(b.infoFetched, j.String())
	b.infoMu.Unlock()
	b.emit(model.InfoEvent{ChatID: j.String()})
}

func (c *call) group(err error) (any, error) {
	if err == nil {
		c.b.groupChanged(c.jid(0))
	}
	return nil, err
}

// scriptCalls do model.ScriptCalls and model.ScriptInternals.
var scriptCalls map[string]func(c *call) (any, error)

func init() {
	privacy := func(what types.PrivacySettingType) func(c *call) (any, error) {
		return func(c *call) (any, error) {
			v := c.text(0)
			if _, err := c.cli.SetPrivacySetting(c.ctx, what, types.PrivacySetting(v)); err != nil {
				return nil, err
			}
			c.b.emit(model.AccountEvent{})
			return nil, nil
		}
	}
	channel := func(f func(c *call, j types.JID) error) func(c *call) (any, error) {
		return func(c *call) (any, error) {
			j := c.jid(0)
			err := f(c, j)
			if err == nil {
				go c.b.refreshChannels()
			}
			return nil, err
		}
	}
	scriptCalls = map[string]func(c *call) (any, error){
		"generateMessageTag": func(c *call) (any, error) { return c.cli.DangerousInternals().GenerateRequestID(), nil },
		"sendNode": func(c *call) (any, error) {
			n, err := nodeOf(c.arg(0))
			if err != nil {
				return nil, err
			}
			return done(c.cli.DangerousInternals().SendNode(c.ctx, n))
		},
		"query": (*call).query,

		"sendReceipt": func(c *call) (any, error) {
			chat, ids := c.jid(0), c.list(2)
			sender := types.EmptyJID
			if c.arg(1) != nil {
				sender = c.jid(1)
			}
			return done(c.receipt(chat, sender, ids, c.text(3)))
		},
		"sendReceipts": func(c *call) (any, error) {
			keys, _ := c.arg(0).([]any)
			type from struct{ chat, sender types.JID }
			by := map[from][]string{}
			var order []from
			for _, k := range keys {
				m, _ := k.(map[string]any)
				if me, _ := m["fromMe"].(bool); me || m == nil {
					continue
				}
				f := from{chat: c.jidOf(m["remoteJid"])}
				if p, _ := m["participant"].(string); p != "" {
					f.sender = c.jidOf(p)
				}
				id, _ := m["id"].(string)
				if by[f] == nil {
					order = append(order, f)
				}
				by[f] = append(by[f], id)
			}
			for _, f := range order {
				if err := c.receipt(f.chat, f.sender, by[f], c.text(1)); err != nil {
					return nil, err
				}
			}
			return nil, nil
		},
		"rejectCall": func(c *call) (any, error) { return done(c.cli.RejectCall(c.ctx, c.jid(1), c.text(0))) },
		"createCallLink": func(c *call) (any, error) {
			media := c.text(0)
			if media != "video" {
				media = "audio"
			}
			res, err := c.iq(waBinary.Node{Tag: "call", Attrs: waBinary.Attrs{"to": types.NewJID("", "call"), "id": c.cli.DangerousInternals().GenerateRequestID()},
				Content: []waBinary.Node{{Tag: "link_create", Attrs: waBinary.Attrs{"media": media}}}})
			if err != nil {
				return nil, err
			}
			made := res.GetChildByTag("link_create")
			return made.AttrGetter().OptionalString("token"), nil
		},
		"fetchMessageHistory": func(c *call) (any, error) {
			key := c.object(1)
			info := &types.MessageInfo{MessageSource: types.MessageSource{Chat: c.jidOf(key["remoteJid"])}, Timestamp: time.UnixMilli(c.number(2))}
			info.ID, _ = key["id"].(string)
			info.IsFromMe, _ = key["fromMe"].(bool)
			r, err := c.cli.SendPeerMessage(c.ctx, c.cli.BuildHistorySyncRequest(info, int(min(max(c.number(0), 1), 50))))
			return r.ID, err
		},
		"requestPlaceholderResend": func(c *call) (any, error) {
			key := c.object(0)
			chat, sender := c.jidOf(key["remoteJid"]), types.EmptyJID
			if sender = chat; key["participant"] != nil {
				sender = c.jidOf(key["participant"])
			}
			id, _ := key["id"].(string)
			r, err := c.cli.SendPeerMessage(c.ctx, c.cli.BuildUnavailableMessageRequest(chat, sender, id))
			return r.ID, err
		},

		"fetchStatus": func(c *call) (any, error) {
			js := c.rest(0)
			infos, err := c.cli.GetUserInfo(c.ctx, js)
			out := []any{}
			for _, j := range js {
				if in, ok := infos[j]; ok {
					out = append(out, model.Fields{"id", j.String(), "status", model.Fields{"status", in.Status, "setAt", int64(0)}})
				}
			}
			return out, err
		},
		"fetchDisappearingDuration": func(c *call) (any, error) {
			js := c.rest(0)
			modes, err := c.cli.GetDisappearingModes(c.ctx, js)
			out := []any{}
			for _, j := range js {
				if m, ok := modes[j]; ok {
					out = append(out, model.Fields{"id", j.String(), "disappearing_mode", jsonValue(m)})
				}
			}
			return out, err
		},
		"getBusinessProfile": func(c *call) (any, error) {
			p, err := c.cli.GetBusinessProfile(c.ctx, c.jid(0))
			if err != nil || p == nil {
				return nil, err
			}
			category, hours := "", []any{}
			if len(p.Categories) > 0 {
				category = p.Categories[0].Name
			}
			for _, h := range p.BusinessHours {
				hours = append(hours, jsonValue(h))
			}
			return model.Fields{"wid", p.JID.String(), "address", p.Address, "description", p.Description, "website", strings2any(p.Websites),
				"email", p.Email, "category", category, "business_hours", model.Fields{"timezone", p.BusinessHoursTimeZone, "business_config", hours}}, nil
		},
		"fetchBlocklist": func(c *call) (any, error) {
			l, err := c.cli.GetBlocklist(c.ctx, "")
			out := []any{}
			if l != nil {
				for _, it := range l.Items {
					j := it.PN
					if j.IsEmpty() {
						j = it.LID
					}
					out = append(out, j.String())
				}
			}
			return out, err
		},
		"presenceSubscribe": func(c *call) (any, error) { return done(c.cli.SubscribePresence(c.ctx, c.jid(0))) },
		"getBotListV2": func(c *call) (any, error) {
			l, err := c.cli.GetBotListV2(c.ctx)
			out := []any{}
			for _, x := range l {
				out = append(out, model.Fields{"jid", x.BotJID.String(), "personaId", x.PersonaID})
			}
			return out, err
		},
		"resolveUsername": func(c *call) (any, error) {
			u, err := c.cli.ResolveUsername(c.ctx, strings.TrimPrefix(c.text(0), "@"), c.text(1))
			return jsonValue(u), err
		},
		"getLIDsForPNs": func(c *call) (any, error) {
			out := []any{}
			for _, j := range c.jids(0) {
				lid, err := c.cli.ResolveLID(c.ctx, j)
				if err != nil {
					return nil, err
				}
				if !lid.IsEmpty() {
					out = append(out, model.Fields{"pn", j.String(), "lid", lid.String()})
				}
			}
			return out, nil
		},
		"getPNForLID": func(c *call) (any, error) {
			if s := c.b.AltID(c.jid(0).String()); s != "" {
				return s, nil
			}
			return nil, nil
		},

		"updateProfileStatus": func(c *call) (any, error) {
			text, o := c.text(0), c.object(1)
			in := types.SetStatusInput{Text: &text, Duration: jsontime.S(time.Duration(number(o["duration"])) * time.Second)}
			err := c.cli.SetStatusMessage(c.ctx, in)
			if err != nil { // as SetAbout does for the accounts it's refused for
				_, err = c.cli.DangerousInternals().SendIQ(c.ctx, whatsmeow.DangerousInfoQuery{Namespace: "status", Type: "set", To: types.ServerJID,
					Content: []waBinary.Node{{Tag: "status", Content: []byte(text)}}})
			}
			if err == nil {
				c.b.saveAccount(func(a *model.Account) { a.About = text })
			}
			return nil, err
		},
		"updateProfileName": func(c *call) (any, error) {
			return done(c.b.setPushName(c.ctx, c.cli, c.text(0)))
		},
		"updateProfilePicture": func(c *call) (any, error) {
			j, d := c.jid(0), c.picture(1)
			pic, err := photo.Square(d, 640)
			if err != nil {
				return nil, errors.New("that picture can't be used")
			}
			return done(c.setPicture(j, pic))
		},
		"removeProfilePicture": func(c *call) (any, error) { return done(c.setPicture(c.jid(0), nil)) },
		"fetchPrivacySettings": func(c *call) (any, error) {
			res, err := c.cli.DangerousInternals().SendIQ(c.ctx, whatsmeow.DangerousInfoQuery{Namespace: "privacy", Type: "get", To: types.ServerJID,
				Content: []waBinary.Node{{Tag: "privacy"}}})
			if err != nil {
				return nil, err
			}
			out := model.Fields{}
			settings := res.GetChildByTag("privacy")
			for _, n := range settings.GetChildren() {
				if n.Tag == "category" {
					ag := n.AttrGetter()
					out = append(out, ag.OptionalString("name"), ag.OptionalString("value"))
				}
			}
			return out, nil
		},
		"updateLastSeenPrivacy":       privacy(types.PrivacySettingTypeLastSeen),
		"updateOnlinePrivacy":         privacy(types.PrivacySettingTypeOnline),
		"updateProfilePicturePrivacy": privacy(types.PrivacySettingTypeProfile),
		"updateStatusPrivacy":         privacy(types.PrivacySettingTypeStatus),
		"updateReadReceiptsPrivacy":   privacy(types.PrivacySettingTypeReadReceipts),
		"updateGroupsAddPrivacy":      privacy(types.PrivacySettingTypeGroupAdd),
		"updateMessagesPrivacy":       privacy("messages"),
		"updateCallPrivacy":           privacy(types.PrivacySettingTypeCallAdd),
		"updateDefaultDisappearingMode": func(c *call) (any, error) {
			return done(c.cli.SetDefaultDisappearingTimer(c.ctx, time.Duration(c.number(0))*time.Second))
		},

		"groupCreate": func(c *call) (any, error) {
			g, err := c.create(whatsmeow.ReqCreateGroup{Name: c.text(0), Participants: c.jids(1)})
			if err == nil {
				if mode, _ := c.object(2)["memberShareGroupHistoryMode"].(string); mode != "" {
					err = setShareHistoryMode(c.ctx, c.cli, g.JID, mode == string(types.GroupMemberShareHistoryModeAdmin))
				}
			}
			return groupValue(g), err
		},
		"groupAcceptInvite": func(c *call) (any, error) { return c.join(c.text(0)) },
		"groupAcceptInviteV4": func(c *call) (any, error) {
			// The key (or JID) of who invited, and the message with the invite.
			inviter := types.EmptyJID
			if key := c.object(0); key != nil && key["id"] != nil {
				if p, _ := key["participant"].(string); p != "" {
					inviter = c.jidOf(p)
				} else {
					inviter = c.jidOf(key["remoteJid"])
				}
			} else {
				inviter = c.jid(0)
			}
			in := c.object(1)
			g, code := c.jidOf(in["groupJid"]), fmt.Sprint(in["inviteCode"])
			if err := c.cli.JoinGroupWithInvite(c.ctx, g, inviter, code, number(in["inviteExpiration"])); err != nil {
				return nil, err
			}
			return g.String(), c.joined(g)
		},
		"groupGetInviteInfo": func(c *call) (any, error) {
			g, err := c.cli.GetGroupInfoFromLink(c.ctx, inviteCodeOf(c.text(0)))
			return groupValue(g), err
		},
		"groupRequestParticipantsList": func(c *call) (any, error) {
			l, err := c.cli.GetGroupRequestParticipants(c.ctx, c.jid(0))
			out := []any{}
			for _, r := range l {
				f := model.Fields{"jid", r.JID.String(), "request_time", strconv.FormatInt(r.RequestedAt.Unix(), 10)}
				if pn := c.b.AltID(r.JID.String()); pn != "" {
					f = append(f, "phone_number", pn)
				}
				out = append(out, f)
			}
			return out, err
		},
		"groupRequestParticipantsUpdate": func(c *call) (any, error) {
			how := whatsmeow.ParticipantRequestChange(c.text(2))
			l, err := c.cli.UpdateGroupRequestParticipants(c.ctx, c.jid(0), c.jids(1), how)
			return participantResults(l), err
		},
		"groupToggleEphemeral": func(c *call) (any, error) {
			return c.group(c.cli.SetDisappearingTimer(c.ctx, c.jid(0), time.Duration(c.number(1))*time.Second, time.Now()))
		},
		"groupMemberAddMode": func(c *call) (any, error) {
			return c.group(c.cli.SetGroupMemberAddMode(c.ctx, c.jid(0), types.GroupMemberAddMode(c.text(1))))
		},
		"groupJoinApprovalMode": func(c *call) (any, error) {
			return c.group(c.cli.SetGroupJoinApprovalMode(c.ctx, c.jid(0), c.on(1)))
		},
		"groupMemberShareHistoryMode": func(c *call) (any, error) {
			return c.group(setShareHistoryMode(c.ctx, c.cli, c.jid(0), c.text(1) == string(types.GroupMemberShareHistoryModeAdmin)))
		},
		"updateMemberLabel": func(c *call) (any, error) {
			return done(c.b.sendMemberLabel(c.ctx, c.cli, c.jid(0), c.text(1), false))
		},

		"communityCreate": func(c *call) (any, error) {
			g, err := c.create(whatsmeow.ReqCreateGroup{Name: c.text(0), GroupParent: types.GroupParent{IsParent: true}})
			if err == nil && c.text(1) != "" {
				err = c.cli.SetGroupDescription(c.ctx, g.JID, c.text(1))
			}
			return groupValue(g), err
		},
		"communityCreateGroup": func(c *call) (any, error) {
			g, err := c.create(whatsmeow.ReqCreateGroup{Name: c.text(0), Participants: c.jids(1), GroupLinkedParent: types.GroupLinkedParent{LinkedParentJID: c.jid(2)}})
			return groupValue(g), err
		},
		"communityLinkGroup":   func(c *call) (any, error) { return done(c.cli.LinkGroup(c.ctx, c.jid(1), c.jid(0))) },
		"communityUnlinkGroup": func(c *call) (any, error) { return done(c.cli.UnlinkGroup(c.ctx, c.jid(1), c.jid(0))) },
		"communityFetchLinkedGroups": func(c *call) (any, error) {
			j := c.jid(0)
			g, err := c.cli.GetGroupInfo(c.ctx, j)
			if err != nil {
				return nil, err
			}
			if !g.LinkedParentJID.IsEmpty() {
				j = g.LinkedParentJID
			}
			l, err := c.cli.GetSubGroups(c.ctx, j)
			out := []any{}
			for _, s := range l {
				out = append(out, model.Fields{"id", s.JID.String(), "subject", s.Name, "linkedParent", j.String(), "isDefaultSub", s.IsDefaultSubGroup})
			}
			return model.Fields{"communityJid", j.String(), "isCommunity", g.IsParent, "linkedGroups", out}, err
		},

		"newsletterCreate": func(c *call) (any, error) {
			p := whatsmeow.CreateNewsletterParams{Name: c.text(0), Description: c.text(1)}
			if o := c.object(2); o != nil {
				p.Picture, _ = o["picture"].([]byte)
			}
			m, err := c.cli.CreateNewsletter(c.ctx, p)
			if err == nil {
				go c.b.refreshChannels()
			}
			return channelValue(m), err
		},
		"newsletterMetadata": func(c *call) (any, error) {
			var m *types.NewsletterMetadata
			var err error
			if key := c.text(1); c.text(0) == "invite" {
				m, err = c.cli.GetNewsletterInfoWithInvite(c.ctx, key[strings.LastIndexByte(key, '/')+1:])
			} else {
				m, err = c.cli.GetNewsletterInfo(c.ctx, c.jid(1))
			}
			return channelValue(m), err
		},
		"newsletterSubscribers": func(c *call) (any, error) {
			m, err := c.cli.GetNewsletterInfo(c.ctx, c.jid(0))
			if err != nil {
				return nil, err
			}
			return model.Fields{"subscribers", int64(m.ThreadMeta.SubscriberCount)}, nil
		},
		"newsletterAdminCount": func(c *call) (any, error) {
			res, err := c.mex("7130823597031706", map[string]any{"newsletter_id": c.jid(0).String()})
			if err != nil {
				return nil, err
			}
			in, _ := res["xwa2_newsletter_admin"].(map[string]any)
			return number(in["admin_count"]), nil
		},
		"newsletterFollow":   channel(func(c *call, j types.JID) error { return c.cli.FollowNewsletter(c.ctx, j) }),
		"newsletterUnfollow": channel(func(c *call, j types.JID) error { return c.cli.UnfollowNewsletter(c.ctx, j) }),
		"newsletterMute":     channel(func(c *call, j types.JID) error { return c.cli.NewsletterToggleMute(c.ctx, j, true) }),
		"newsletterUnmute":   channel(func(c *call, j types.JID) error { return c.cli.NewsletterToggleMute(c.ctx, j, false) }),
		"newsletterDelete":   channel(func(c *call, j types.JID) error { return c.cli.DeleteNewsletter(c.ctx, j) }),
		"newsletterUpdate": channel(func(c *call, j types.JID) error {
			up := map[string]any{"settings": nil}
			for k, v := range c.object(1) {
				if d, ok := v.([]byte); ok && k == "picture" {
					pic, err := photo.Square(d, 640)
					if err != nil {
						return errors.New("that picture can't be used")
					}
					v = pic // JSON has it as base64
				}
				up[k] = v
			}
			_, err := c.mex("24250201037901610", map[string]any{"newsletter_id": j.String(), "updates": up})
			return err
		}),
		"newsletterChangeOwner": channel(func(c *call, j types.JID) error {
			_, err := c.mex("7341777602580933", map[string]any{"newsletter_id": j.String(), "user_id": c.jid(1).String()})
			return err
		}),
		"newsletterDemote": channel(func(c *call, j types.JID) error {
			_, err := c.mex("6551828931592903", map[string]any{"newsletter_id": j.String(), "user_id": c.jid(1).String()})
			return err
		}),
		"newsletterReactMessage": func(c *call) (any, error) {
			return done(c.cli.NewsletterSendReaction(c.ctx, c.jid(0), types.MessageServerID(c.number(1)), c.text(2), ""))
		},
		"newsletterFetchMessages": func(c *call) (any, error) {
			j := c.jid(0)
			l, err := c.cli.GetNewsletterMessages(c.ctx, j, &whatsmeow.GetNewsletterMessagesParams{Count: int(min(max(c.number(1), 1), 100)), Before: types.MessageServerID(c.number(4))})
			out := []any{}
			for _, m := range l {
				reacts := []any{}
				for code, n := range m.ReactionCounts {
					reacts = append(reacts, model.Fields{"code", code, "count", int64(n)})
				}
				f := model.Fields{"key", model.Fields{"remoteJid", j.String(), "id", m.MessageID, "fromMe", false, "server_id", strconv.Itoa(int(m.MessageServerID))},
					"server_id", strconv.Itoa(int(m.MessageServerID)), "messageTimestamp", unix(m.Timestamp), "views", int64(m.ViewsCount), "reactions", reacts}
				if m.Message != nil {
					f = append(f, "message", protojs.Value(m.Message))
				}
				out = append(out, f)
			}
			return out, err
		},
		"subscribeNewsletterUpdates": func(c *call) (any, error) {
			d, err := c.cli.NewsletterSubscribeLiveUpdates(c.ctx, c.jid(0))
			return model.Fields{"duration", strconv.Itoa(int(d.Seconds()))}, err
		},

		"getCatalog": func(c *call) (any, error) {
			o := c.object(0)
			j := types.EmptyJID
			if j = c.cli.Store.ID.ToNonAD(); o["jid"] != nil {
				j = c.jidOf(o["jid"])
			}
			cursor, _ := o["cursor"].(string)
			limit := int(number(o["limit"]))
			if limit < 1 {
				limit = 10
			}
			p, err := c.cli.GetCatalog(c.ctx, j, whatsmeow.GetCatalogParams{Limit: limit, After: cursor})
			return jsonValue(p), err
		},
		"getCollections": func(c *call) (any, error) {
			j := types.EmptyJID
			if j = c.cli.Store.ID.ToNonAD(); c.arg(0) != nil {
				j = c.jid(0)
			}
			p, err := c.cli.GetProductCollections(c.ctx, j, whatsmeow.GetCollectionsParams{})
			return jsonValue(p), err
		},
		"getOrderDetails": func(c *call) (any, error) {
			o, err := c.cli.GetOrderDetails(c.ctx, c.text(0), c.text(1))
			return jsonValue(o), err
		},

		"upload":  (*call).upload,
		"encrypt": (*call).encrypt, "stickerPack": (*call).stickerPack,
		"download": (*call).download,
	}
}

func strings2any(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// jsonValue is v as JSON has it: the business answers have no form of
// Baileys' here.
func jsonValue(v any) any {
	d, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	if json.Unmarshal(d, &out) != nil {
		return nil
	}
	return out
}

func (c *call) list(i int) []string {
	l, _ := c.arg(i).([]any)
	var out []string
	for _, v := range l {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// receipt sends one receipt for messages.
func (c *call) receipt(chat, sender types.JID, ids []string, typ string) error {
	if len(ids) == 0 {
		return nil
	}
	if sender.IsEmpty() {
		sender = chat
	}
	return c.cli.MarkRead(c.ctx, ids, time.Now(), chat, sender, types.ReceiptType(typ))
}

// mex runs a GraphQL query of WhatsApp's.
func (c *call) mex(id string, vars map[string]any) (map[string]any, error) {
	d, err := c.cli.DangerousInternals().SendMexIQ(c.ctx, id, vars)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	return out, json.Unmarshal(d, &out)
}

func (c *call) setPicture(j types.JID, pic []byte) error {
	to := j
	if c.b.isMe(j) {
		to = types.EmptyJID // the server takes your own so
	}
	_, err := c.cli.SetGroupPhoto(c.ctx, to, pic)
	if err == nil {
		c.b.fetchAvatar(j.String())
	}
	return err
}

// create makes a group or a community and lists it.
func (c *call) create(req whatsmeow.ReqCreateGroup) (*types.GroupInfo, error) {
	req.Participants = slices.DeleteFunc(req.Participants, c.b.isMe)
	g, err := c.cli.CreateGroup(c.ctx, req)
	if err != nil {
		return nil, err
	}
	b, jid := c.b, g.JID.String()
	_ = b.store.ensureChat(c.ctx, b.db, jid, true, g.Name)
	_ = b.store.setGroupShape(c.ctx, g)
	_ = b.store.setMembers(c.ctx, g)
	if g.IsParent {
		b.emitAllChats()
		b.emit(model.CommunitiesEvent{})
		return g, nil
	}
	_ = b.store.setField(c.ctx, jid, "last_ts", time.Now().Unix())
	b.emitChat(jid)
	return g, nil
}

// inviteCodeOf is the code of an invite, given as one or as its link.
func inviteCodeOf(s string) string {
	s, _, _ = strings.Cut(s, "?")
	return s[strings.LastIndexByte(s, '/')+1:]
}

func (c *call) join(code string) (any, error) {
	code = inviteCodeOf(code)
	g, err := c.cli.GetGroupInfoFromLink(c.ctx, code)
	if err != nil {
		return nil, err
	}
	if _, err := c.cli.JoinGroupWithLink(c.ctx, code); err != nil {
		return nil, err
	}
	if g.IsJoinApprovalRequired { // an admin lets you in later
		return g.JID.String(), nil
	}
	return g.JID.String(), c.joined(g.JID)
}

// joined lists a group you just joined.
func (c *call) joined(j types.JID) error {
	b, jid := c.b, j.String()
	g, err := c.cli.GetGroupInfo(c.ctx, j)
	if err != nil {
		return nil // it joined; the group's own event brings the rest
	}
	_ = b.store.ensureChat(c.ctx, b.db, jid, true, g.Name)
	_ = b.store.setGroupShape(c.ctx, g)
	_ = b.store.setMembers(c.ctx, g)
	_ = b.store.setField(c.ctx, jid, "last_ts", time.Now().Unix())
	b.emitChat(jid)
	return nil
}

// groupValue is a group's details, as Baileys' GroupMetadata.
func groupValue(g *types.GroupInfo) any {
	if g == nil {
		return nil
	}
	mode := "pn"
	if g.AddressingMode == types.AddressingModeLID {
		mode = "lid"
	}
	people := []any{}
	for _, p := range g.Participants {
		var admin any
		switch {
		case p.IsSuperAdmin:
			admin = "superadmin"
		case p.IsAdmin:
			admin = "admin"
		}
		f := model.Fields{"id", p.JID.String(), "lid", jidText(p.LID), "phoneNumber", jidText(p.PhoneNumber), "admin", admin}
		if p.Error != 0 {
			f = append(f, "error", strconv.Itoa(p.Error))
		}
		people = append(people, f)
	}
	return model.Fields{"id", g.JID.String(), "addressingMode", mode, "subject", g.Name, "subjectOwner", jidText(g.NameSetBy), "subjectTime", unix(g.NameSetAt),
		"creation", unix(g.GroupCreated), "size", int64(max(g.ParticipantCount, len(people))), "owner", jidText(g.OwnerJID), "ownerPn", jidText(g.OwnerPN),
		"desc", g.Topic, "descId", g.TopicID, "descOwner", jidText(g.TopicSetBy), "linkedParent", jidText(g.LinkedParentJID),
		"restrict", g.IsLocked, "announce", g.IsAnnounce, "isCommunity", g.IsParent, "isCommunityAnnounce", g.IsDefaultSubGroup,
		"joinApprovalMode", g.IsJoinApprovalRequired, "memberAddMode", g.MemberAddMode == types.GroupMemberAddModeAllMember,
		"ephemeralDuration", int64(g.DisappearingTimer), "participants", people}
}

func participantResults(l []types.GroupParticipant) []any {
	out := []any{}
	for _, p := range l {
		status := "200"
		if p.Error != 0 {
			status = strconv.Itoa(p.Error)
		}
		out = append(out, model.Fields{"status", status, "jid", p.JID.String()})
	}
	return out
}

// channelValue is a channel's details, as Baileys' NewsletterMetadata: flat,
// and with thread_metadata as the server has them.
func channelValue(m *types.NewsletterMetadata) any {
	if m == nil {
		return nil
	}
	t := m.ThreadMeta
	f := model.Fields{"id", m.ID.String(), "name", t.Name.Text, "description", t.Description.Text, "invite", t.InviteCode,
		"subscribers", int64(t.SubscriberCount), "creation_time", unix(t.CreationTime.Time), "verification", strings.ToUpper(string(t.VerificationState)),
		"state", model.Fields{"type", strings.ToUpper(string(m.State.Type))}, "thread_metadata", jsonValue(t)}
	if t.Picture != nil {
		f = append(f, "picture", model.Fields{"id", t.Picture.ID, "directPath", t.Picture.DirectPath, "url", t.Picture.URL})
	}
	if v := m.ViewerMeta; v != nil {
		f = append(f, "viewer_metadata", model.Fields{"mute", strings.ToUpper(string(v.Mute)), "role", strings.ToUpper(string(v.Role))},
			"mute_state", strings.ToUpper(string(v.Mute)))
	}
	return f
}

// nodeOf reads a script's { tag, attrs, content }.
func nodeOf(v any) (waBinary.Node, error) {
	n, err := scriptNode(v)
	if err != nil {
		return waBinary.Node{}, err
	}
	return stanzaNode(n)
}

func scriptNode(v any) (model.Node, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return model.Node{}, errors.New("give a node, as { tag, attrs, content }")
	}
	n := model.Node{Attrs: map[string]string{}}
	n.Tag, _ = m["tag"].(string)
	if as, ok := m["attrs"].(map[string]any); ok {
		for k, v := range as {
			if v != nil {
				n.Attrs[k] = fmt.Sprint(v)
			}
		}
	}
	switch c := m["content"].(type) {
	case []any:
		kids := []model.Node{}
		for _, x := range c {
			k, err := scriptNode(x)
			if err != nil {
				return n, err
			}
			kids = append(kids, k)
		}
		n.Content = kids
	case nil, []byte, string:
		n.Content = c
	default:
		return n, errors.New("a node's content is nodes, bytes or text")
	}
	return n, nil
}

// nodeValue is a node for a script, as Baileys' BinaryNode.
func nodeValue(n *waBinary.Node) model.Fields {
	attrs := model.Fields{}
	for k, v := range n.Attrs {
		attrs = append(attrs, k, fmt.Sprint(v))
	}
	f := model.Fields{"tag", n.Tag, "attrs", attrs}
	switch c := n.Content.(type) {
	case []waBinary.Node:
		kids := make([]any, len(c))
		for i := range c {
			kids[i] = nodeValue(&c[i])
		}
		f = append(f, "content", kids)
	case []byte:
		f = append(f, "content", c)
	case string:
		f = append(f, "content", c)
	}
	return f
}

// query sends a stanza and waits for the one that answers its ID.
func (c *call) query() (any, error) {
	n, err := nodeOf(c.arg(0))
	if err != nil {
		return nil, err
	}
	res, err := c.iq(n)
	if err != nil {
		return nil, err
	}
	return nodeValue(res), nil
}

// iq is query for a node. An error the server answers is one here, as
// Baileys'.
func (c *call) iq(n waBinary.Node) (*waBinary.Node, error) {
	in := c.cli.DangerousInternals()
	id, _ := n.Attrs["id"].(string)
	if id == "" {
		id = in.GenerateRequestID()
		n.Attrs["id"] = id
	}
	ch := in.WaitResponse(id)
	if err := in.SendNode(c.ctx, n); err != nil {
		in.CancelResponse(id, ch)
		return nil, err
	}
	select {
	case res := <-ch:
		if res == nil {
			return nil, errors.New("the connection was lost")
		}
		if e, ok := res.GetOptionalChildByTag("error"); ok && res.Attrs["type"] == "error" {
			ag := e.AttrGetter()
			return nil, fmt.Errorf("WhatsApp answered %s: %s", ag.OptionalString("code"), ag.OptionalString("text"))
		}
		return res, nil
	case <-c.ctx.Done():
		in.CancelResponse(id, ch)
		return nil, errors.New("WhatsApp didn't answer")
	}
}

// uploadKinds are what a file is uploaded as.
var uploadKinds = map[string]whatsmeow.MediaType{"image": whatsmeow.MediaImage, "video": whatsmeow.MediaVideo, "gif": whatsmeow.MediaVideo,
	"ptv": whatsmeow.MediaVideo, "audio": whatsmeow.MediaAudio, "ptt": whatsmeow.MediaAudio, "document": whatsmeow.MediaDocument,
	"sticker": whatsmeow.MediaImage, "thumbnail-link": whatsmeow.MediaLinkThumbnail, "md-msg-hist": whatsmeow.MediaHistory,
	"md-app-state": whatsmeow.MediaAppState, "product-catalog-image": whatsmeow.MediaImage, "chat-wallpaper-image": whatsmeow.MediaChatWallpaper}

// upload is upload(kind, data, channel): it uploads a file for a message,
// and gives the fields that name it there, with what an app shows before it
// downloads: a picture's or video's size and thumbnail, and how long a sound
// is. A channel's isn't encrypted (channelUploaded), and its post needs the
// handle it gives too.
func (c *call) upload() (any, error) {
	kind := c.text(0)
	data, _ := c.arg(1).([]byte)
	mt, ok := uploadKinds[kind]
	if !ok || len(data) == 0 {
		return nil, errors.New("there's nothing to upload")
	}
	if c.on(2) {
		up, err := c.cli.UploadNewsletter(c.ctx, data, mt)
		if err != nil {
			return nil, err
		}
		e := &waE2E.StickerMessage{}
		channelUploaded(e, up, data)
		f := model.Fields{"url", e.GetURL(), "directPath", e.GetDirectPath(), "fileSha256", e.GetFileSHA256(), "fileLength", int64(len(data)),
			"handle", up.Handle, "contextInfo", protojs.Value(e.GetContextInfo())}
		return append(f, mediaFacts(kind, data)...), nil
	}
	up, err := c.cli.Upload(c.ctx, data, mt)
	if err != nil {
		return nil, err
	}
	f := model.Fields{"url", up.URL, "directPath", up.DirectPath, "mediaKey", up.MediaKey, "fileSha256", up.FileSHA256,
		"fileEncSha256", up.FileEncSHA256, "fileLength", int64(up.FileLength), "mediaKeyTimestamp", time.Now().Unix()}
	return append(f, mediaFacts(kind, data)...), nil
}

// mediaFacts is what a file's bytes say of it, for its message.
func mediaFacts(kind string, data []byte) model.Fields {
	f := model.Fields{}
	mime := http.DetectContentType(data)
	switch kind {
	case "sticker":
		var e waE2E.StickerMessage
		stickerSize(&e, data)
		return append(f, "width", int64(e.GetWidth()), "height", int64(e.GetHeight()), "isAnimated", webpanim.IsAnimated(data), "detected", mime)
	case "image":
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return f
		}
		f = append(f, "width", int64(img.Bounds().Dx()), "height", int64(img.Bounds().Dy()), "detected", mime)
		if thumb, _, _, err := photo.Fit(img, 72); err == nil {
			f = append(f, "jpegThumbnail", thumb)
		}
	case "video", "gif", "ptv", "audio", "ptt":
		// The players read files.
		t, err := os.CreateTemp("", "wazzap-up-")
		if err != nil {
			return f
		}
		defer os.Remove(t.Name())
		_, err = t.Write(data)
		if err = errors.Join(err, t.Close()); err != nil {
			return f
		}
		if kind == "audio" || kind == "ptt" {
			if strings.HasPrefix(mime, "application/ogg") {
				mime = "audio/ogg; codecs=opus"
			}
			if s := audioSeconds(t.Name(), mime, int64(len(data))); s > 0 {
				f = append(f, "seconds", int64(s))
			}
			return append(f, "detected", mime)
		}
		if s := mp4Seconds(t.Name()); s > 0 {
			f = append(f, "seconds", int64(s))
		}
		if img, size, err := video.Still(t.Name(), image.Pt(stillSide, stillSide), 5*time.Second); err == nil && img != nil {
			f = append(f, "width", int64(size.X), "height", int64(size.Y))
			if thumb, _, _, err := photo.Fit(img, 100); err == nil {
				f = append(f, "jpegThumbnail", thumb)
			}
		}
	}
	return f
}

// download is download(kind, part): the file a message's part names, by its
// keys.
func (c *call) download() (any, error) {
	kind, p := c.text(0), c.object(1)
	get := func(k string) []byte {
		switch v := p[k].(type) {
		case []byte:
			return v
		case string: // a message that was kept as JSON
			var d []byte
			if json.Unmarshal([]byte(strconv.Quote(v)), &d) == nil {
				return d
			}
		case map[string]any: // a Buffer that was: { type: "Buffer", data }
			if s, ok := v["data"].(string); ok {
				var d []byte
				_ = json.Unmarshal([]byte(strconv.Quote(s)), &d)
				return d
			}
			if l, ok := v["data"].([]any); ok {
				d := make([]byte, len(l))
				for i, x := range l {
					d[i] = byte(number(x))
				}
				return d
			}
		}
		return nil
	}
	path, _ := p["directPath"].(string)
	if u, _ := p["url"].(string); path == "" && u != "" {
		if i := strings.Index(u, "whatsapp.net/"); i >= 0 {
			path = u[i+len("whatsapp.net"):]
		}
	}
	key := get("mediaKey")
	if path == "" {
		return nil, errors.New("the message has no link to a file")
	}
	if len(key) == 0 { // a channel's
		return c.cli.DownloadMediaWithOnlyPath(c.ctx, path)
	}
	mt, ok := uploadKinds[kind]
	if !ok {
		return nil, fmt.Errorf("%q isn't a kind of media", kind)
	}
	return c.cli.DownloadMediaWithPath(c.ctx, path, get("fileEncSha256"), get("fileSha256"), key, mt, "", true)
}
