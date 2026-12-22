package wa

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"
)

// No form of a copy-code button shows on every app, so in a private chat
// each device gets the one it shows, under one stanza (hypermeow's
// PatchMessageForDevice; Baileys' patchInteractiveMessageForDevice):
// phones an offer card, or with a picture the message in a
// documentWithCaptionMessage; linked devices, WhatsApp Web first, a plain
// cta_copy, since Web shows neither of those. The message kept here is
// the plain one. Groups share one encryption, so they get it as it is.

// ixOffer is a limited_time_offer of a message's messageParamsJson.
type ixOffer struct {
	Text    string `json:"text"`
	URL     string `json:"url"`
	Code    string `json:"copy_code,omitempty"`
	Expires int64  `json:"expiration_time,omitempty"` // unix ms
}

// readOffer reads a messageParamsJson's offer, nil when it has none.
func readOffer(params string) *ixOffer {
	var p struct {
		Offer *struct {
			Text string `json:"text"`
			URL  string `json:"url"`
			Code string `json:"copy_code"`
			// A number of ms, or the same in a string.
			Expires json.RawMessage `json:"expiration_time"`
		} `json:"limited_time_offer"`
	}
	if json.Unmarshal([]byte(params), &p) != nil || p.Offer == nil {
		return nil
	}
	ends, _ := strconv.ParseInt(strings.Trim(string(p.Offer.Expires), `"`), 10, 64)
	return &ixOffer{Text: p.Offer.Text, URL: p.Offer.URL, Code: p.Offer.Code, Expires: ends}
}

// offerParams is a messageParamsJson with its offer set, or taken out for
// nil, and everything else in it kept; "" when nothing is left.
func offerParams(params string, o *ixOffer) string {
	m := map[string]json.RawMessage{}
	_ = json.Unmarshal([]byte(params), &m)
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	delete(m, "limited_time_offer")
	if o != nil {
		m["limited_time_offer"], _ = json.Marshal(o)
	}
	if len(m) == 0 {
		return ""
	}
	out, _ := json.Marshal(m)
	return string(out)
}

func setOffer(nf *waE2E.InteractiveMessage_NativeFlowMessage, o *ixOffer) {
	p := offerParams(nf.GetMessageParamsJSON(), o)
	nf.MessageParamsJSON = nil
	if p != "" {
		nf.MessageParamsJSON = proto.String(p)
	}
}

// forDevice is what device gets of msg, sent to a person: msg itself,
// or a changed copy.
func (b *Backend) forDevice(id types.MessageID, device types.JID, msg *waE2E.Message) *waE2E.Message {
	if msg.GetInteractiveMessage().GetNativeFlowMessage() == nil {
		return msg
	}
	if _, ok := b.sameForAll.Load(id); ok {
		return msg // the form WhatsApp for Mac shows was asked for
	}
	if device.Device == 0 {
		return forPhone(msg)
	}
	return forLinked(msg)
}

// forPhone is msg as phones show its copy-code button.
func forPhone(msg *waE2E.Message) *waE2E.Message {
	i := copyIndex(msg.GetInteractiveMessage().GetNativeFlowMessage())
	if i < 0 {
		return msg
	}
	out := proto.Clone(msg).(*waE2E.Message)
	im := out.InteractiveMessage
	nf := im.GetNativeFlowMessage()
	if !im.GetHeader().GetHasMediaAttachment() && nf.GetMessageParamsJSON() == "" {
		bt := nf.Buttons[i]
		var p struct {
			Text string `json:"display_text"`
			Code string `json:"copy_code"`
		}
		if json.Unmarshal([]byte(bt.GetButtonParamsJSON()), &p) == nil && p.Code != "" {
			nf.Buttons = append(nf.Buttons[:i], nf.Buttons[i+1:]...)
			setOffer(nf, &ixOffer{Text: first(im.GetHeader().GetTitle(), first(p.Text, "Copy code")), Code: p.Code})
			if im.Header != nil {
				im.Header.Title = nil // the card shows it
			}
			return out
		}
	}
	info := out.MessageContextInfo
	out.MessageContextInfo = nil
	return &waE2E.Message{MessageContextInfo: info,
		DocumentWithCaptionMessage: &waE2E.FutureProofMessage{Message: out}}
}

// forLinked is msg as WhatsApp Web shows its offer: a button, or a line of
// the text where a button doesn't fit.
func forLinked(msg *waE2E.Message) *waE2E.Message {
	o := readOffer(msg.GetInteractiveMessage().GetNativeFlowMessage().GetMessageParamsJSON())
	if o == nil || o.Code == "" && o.URL == "" {
		return msg
	}
	out := proto.Clone(msg).(*waE2E.Message)
	im := out.InteractiveMessage
	nf := im.GetNativeFlowMessage()
	room, copies := len(nf.Buttons) < 3, false
	for _, b := range nf.Buttons {
		var p struct {
			Code string `json:"copy_code"`
			URL  string `json:"url"`
		}
		_ = json.Unmarshal([]byte(b.GetButtonParamsJSON()), &p)
		switch b.GetName() {
		case "quick_reply":
			room = false // Web shows no replies beside others
		case "cta_copy":
			copies = true
			if o.Code != "" && p.Code == o.Code {
				setOffer(nf, nil)
				return out
			}
		case "cta_url":
			if o.Code == "" && p.URL == o.URL {
				return msg
			}
		}
	}
	add := func(name string, params map[string]string) {
		js, _ := json.Marshal(params)
		nf.Buttons = append(nf.Buttons, &waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
			Name: proto.String(name), ButtonParamsJSON: proto.String(string(js))})
	}
	say := func(what string) {
		if im.Body == nil {
			im.Body = &waE2E.InteractiveMessage_Body{}
		}
		if text := im.Body.GetText(); !strings.Contains(text, what) {
			im.Body.Text = proto.String(strings.TrimSpace(text + "\n" + strings.TrimPrefix(o.Text+": "+what, ": ")))
		}
	}
	switch {
	case o.Code != "" && room:
		add("cta_copy", map[string]string{"display_text": first(o.Text, "Copy code"), "copy_code": o.Code})
		setOffer(nf, nil)
	case o.Code != "":
		say(o.Code)
		if copies {
			setOffer(nf, nil)
		}
	case room:
		add("cta_url", map[string]string{"display_text": first(o.Text, "Open"), "url": o.URL})
	default:
		say(o.URL)
	}
	return out
}
