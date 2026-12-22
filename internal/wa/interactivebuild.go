package wa

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Sending what the Interactive message builder writes (model.InteractiveDraft,
// ui/interactivenew.go), the way Baileys lays it out, which WhatsApp's apps
// show: https://baileys.wiki/messaging/interactive-messages. This only
// makes the message; interactivesend.go uploads its files and sends it,
// and interactivepatch.go fits it to each device.

// errIxNotReady is a draft with a blocking problem.
var errIxNotReady = errors.New("interactive message isn't ready to send")

// ixHeaderMedia is a media header's uploaded file, one of the three set.
type ixHeaderMedia struct {
	Image    *waE2E.ImageMessage
	Video    *waE2E.VideoMessage
	Document *waE2E.DocumentMessage
}

// nativeParams is a builder button's buttonParamsJSON.
func nativeParams(b model.IxButton) string {
	type row struct {
		Header      string `json:"header"`
		Title       string `json:"title"`
		Description string `json:"description"`
		ID          string `json:"id"`
	}
	type section struct {
		Title string `json:"title"`
		Rows  []row  `json:"rows"`
	}
	var v any
	label := strings.TrimSpace(b.Label)
	switch b.Kind {
	case model.IxNative:
		return first(strings.TrimSpace(b.Params), "{}")
	case model.IxSendLocation:
		p := map[string]string{}
		if label != "" {
			p["display_text"] = label
		}
		v = p
	case model.IxURL:
		u := strings.TrimSpace(b.URL)
		v = map[string]string{"display_text": label, "url": u}
	case model.IxCopy:
		v = map[string]string{"display_text": label, "copy_code": strings.TrimSpace(b.Code)}
	case model.IxCall:
		v = map[string]string{"display_text": label, "phone_number": strings.TrimSpace(b.Phone)}
	case model.IxSingleSelect:
		var secs []section
		for _, s := range b.Sections {
			sec := section{Title: strings.TrimSpace(s.Title)}
			for _, r := range s.Rows {
				sec.Rows = append(sec.Rows, row{Title: strings.TrimSpace(r.Title),
					Description: strings.TrimSpace(r.Description), ID: strings.TrimSpace(r.ID)})
			}
			secs = append(secs, sec)
		}
		v = struct {
			Title    string    `json:"title"`
			Sections []section `json:"sections"`
		}{label, secs}
	default:
		v = map[string]string{"display_text": label, "id": strings.TrimSpace(b.ID)}
	}
	out, _ := json.Marshal(v)
	return string(out)
}

// buildInteractive lays a draft out as the message to send. media is a
// media header's uploaded file, nil for a text header or none; for a
// carousel, cardMedia holds each card's, in order. now is when it's sent,
// which an offer's end counts from.
func buildInteractive(d *model.InteractiveDraft, now time.Time, media *ixHeaderMedia, cardMedia ...*ixHeaderMedia) (*waE2E.Message, error) {
	if !d.Ready() {
		return nil, errIxNotReady
	}
	switch d.Type {
	case model.IxTypeLocation:
		return &waE2E.Message{RequestLocationMessage: &waE2E.RequestLocationMessage{}}, nil
	case model.IxTypeList:
		return &waE2E.Message{ListMessage: buildList(d)}, nil
	case model.IxTypeTemplate:
		return &waE2E.Message{TemplateMessage: buildTemplate(d)}, nil
	case model.IxTypeCarousel:
		if len(cardMedia) != len(d.Cards) {
			return nil, errors.New("not every card's file is uploaded")
		}
		cm := &waE2E.InteractiveMessage_CarouselMessage{MessageVersion: proto.Int32(1)}
		for i, c := range d.Cards {
			card, err := buildCard(c.Header, c.Body, c.Footer, c.Buttons, cardMedia[i])
			if err != nil {
				return nil, err
			}
			cm.Cards = append(cm.Cards, card)
		}
		im := &waE2E.InteractiveMessage{
			Body:               &waE2E.InteractiveMessage_Body{Text: proto.String(d.Body)},
			InteractiveMessage: &waE2E.InteractiveMessage_CarouselMessage_{CarouselMessage: cm},
		}
		return &waE2E.Message{InteractiveMessage: im}, nil
	}
	im, err := buildCard(d.Header, d.Body, d.Footer, d.Buttons, media)
	if err != nil {
		return nil, err
	}
	nf := im.GetNativeFlowMessage()
	if d.Type == model.IxTypeOffer {
		o := ixOffer{Text: strings.TrimSpace(d.Offer.Text), Code: strings.TrimSpace(d.Offer.Code)}
		if o.Code == "" {
			o.URL = strings.TrimSpace(d.Offer.URL)
		}
		if d.Offer.For > 0 {
			o.Expires = now.Add(d.Offer.For).UnixMilli()
		}
		nf.MessageParamsJSON = proto.String(offerParams("", &o))
	}
	msg := &waE2E.Message{InteractiveMessage: im}
	if d.CopyForMac && d.Type == model.IxTypeButtons && copyIndex(nf) >= 0 {
		// WhatsApp for Mac shows a code in the forms phones take only.
		msg = forPhone(msg)
	}
	return msg, nil
}

// buildList is a listMessage. Its stanza calls it a product_list whatever
// ListType says (hypermeow's patch), or the server doesn't deliver it.
func buildList(d *model.InteractiveDraft) *waE2E.ListMessage {
	l := &waE2E.ListMessage{
		Title: proto.String(""), Description: proto.String(d.Body),
		ButtonText: proto.String(strings.TrimSpace(d.List.Label)),
		ListType:   waE2E.ListMessage_SINGLE_SELECT.Enum(),
	}
	if d.Header.Kind == model.IxHeaderText {
		l.Title = proto.String(strings.TrimSpace(d.Header.Title))
	}
	if f := strings.TrimSpace(d.Footer); f != "" {
		l.FooterText = proto.String(f)
	}
	for _, s := range d.List.Sections {
		sec := &waE2E.ListMessage_Section{Title: proto.String(strings.TrimSpace(s.Title))}
		for _, r := range s.Rows {
			row := &waE2E.ListMessage_Row{RowID: proto.String(strings.TrimSpace(r.ID)), Title: proto.String(strings.TrimSpace(r.Title))}
			if t := strings.TrimSpace(r.Description); t != "" {
				row.Description = proto.String(t)
			}
			sec.Rows = append(sec.Rows, row)
		}
		l.Sections = append(l.Sections, sec)
	}
	return l
}

// buildTemplate is a templateMessage with both of the fields its content
// goes in.
func buildTemplate(d *model.InteractiveDraft) *waE2E.TemplateMessage {
	t := &waE2E.TemplateMessage_HydratedFourRowTemplate{HydratedContentText: proto.String(d.Body)}
	if d.Header.Kind == model.IxHeaderText {
		t.Title = &waE2E.TemplateMessage_HydratedFourRowTemplate_HydratedTitleText{HydratedTitleText: strings.TrimSpace(d.Header.Title)}
	}
	if f := strings.TrimSpace(d.Footer); f != "" {
		t.HydratedFooterText = proto.String(f)
	}
	for i, b := range d.Buttons {
		label := proto.String(strings.TrimSpace(b.Label))
		hb := &waE2E.HydratedTemplateButton{Index: proto.Uint32(uint32(i))}
		switch b.Kind {
		case model.IxURL:
			hb.HydratedButton = &waE2E.HydratedTemplateButton_UrlButton{UrlButton: &waE2E.HydratedTemplateButton_HydratedURLButton{
				DisplayText: label, URL: proto.String(strings.TrimSpace(b.URL))}}
		case model.IxCall:
			hb.HydratedButton = &waE2E.HydratedTemplateButton_CallButton{CallButton: &waE2E.HydratedTemplateButton_HydratedCallButton{
				DisplayText: label, PhoneNumber: proto.String(strings.TrimSpace(b.Phone))}}
		default:
			hb.HydratedButton = &waE2E.HydratedTemplateButton_QuickReplyButton{QuickReplyButton: &waE2E.HydratedTemplateButton_HydratedQuickReplyButton{
				DisplayText: label, ID: proto.String(strings.TrimSpace(b.ID))}}
		}
		t.HydratedButtons = append(t.HydratedButtons, hb)
	}
	return &waE2E.TemplateMessage{HydratedTemplate: t,
		Format: &waE2E.TemplateMessage_HydratedFourRowTemplate_{HydratedFourRowTemplate: t}}
}

// copyIndex is where a message's first copy-code button is, or -1.
func copyIndex(nf *waE2E.InteractiveMessage_NativeFlowMessage) int {
	return slices.IndexFunc(nf.GetButtons(), func(b *waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton) bool {
		return b.GetName() == "cta_copy"
	})
}

// buildCard is one InteractiveMessage with native flow buttons: the whole
// message, or one of a carousel's cards.
func buildCard(hd model.IxHeader, body, footer string, buttons []model.IxButton, media *ixHeaderMedia) (*waE2E.InteractiveMessage, error) {
	h := &waE2E.InteractiveMessage_Header{HasMediaAttachment: proto.Bool(false)}
	switch hd.Kind {
	case model.IxHeaderText:
		h.Title = proto.String(strings.TrimSpace(hd.Title))
		if s := strings.TrimSpace(hd.Subtitle); s != "" {
			h.Subtitle = proto.String(s)
		}
	case model.IxHeaderLocation:
		lat, lng, _ := hd.Coords()
		h.HasMediaAttachment = proto.Bool(true)
		h.Media = &waE2E.InteractiveMessage_Header_LocationMessage{LocationMessage: &waE2E.LocationMessage{
			DegreesLatitude: proto.Float64(lat), DegreesLongitude: proto.Float64(lng), Name: proto.String(strings.TrimSpace(hd.Title))}}
	case model.IxHeaderImage, model.IxHeaderVideo, model.IxHeaderDocument:
		if media == nil {
			return nil, errors.New("the header's file isn't uploaded")
		}
		h.HasMediaAttachment = proto.Bool(true)
		if t := strings.TrimSpace(hd.Title); t != "" {
			h.Title = proto.String(t)
		}
		switch {
		case media.Image != nil:
			h.Media = &waE2E.InteractiveMessage_Header_ImageMessage{ImageMessage: media.Image}
		case media.Video != nil:
			h.Media = &waE2E.InteractiveMessage_Header_VideoMessage{VideoMessage: media.Video}
		case media.Document != nil:
			h.Media = &waE2E.InteractiveMessage_Header_DocumentMessage{DocumentMessage: media.Document}
		}
	}
	nf := &waE2E.InteractiveMessage_NativeFlowMessage{MessageVersion: proto.Int32(1)}
	for _, b := range buttons {
		nf.Buttons = append(nf.Buttons, &waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
			Name:             proto.String(b.Name()),
			ButtonParamsJSON: proto.String(nativeParams(b)),
		})
	}
	im := &waE2E.InteractiveMessage{
		Header:             h,
		Body:               &waE2E.InteractiveMessage_Body{Text: proto.String(body)},
		InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{NativeFlowMessage: nf},
	}
	if f := strings.TrimSpace(footer); f != "" {
		im.Footer = &waE2E.InteractiveMessage_Footer{Text: proto.String(f)}
	}
	return im, nil
}
