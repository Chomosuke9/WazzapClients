package wa

import (
	"strings"
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

func ixDraft() *model.InteractiveDraft {
	return &model.InteractiveDraft{
		Header: model.IxHeader{Kind: model.IxHeaderText, Title: "Order #1024"},
		Body:   "Your order is ready.",
		Footer: "Toko Rey",
		Buttons: []model.IxButton{
			{Kind: model.IxQuickReply, Label: "Pick up", ID: "pickup"},
			{Kind: model.IxURL, Label: "Track", URL: "https://example.com/t/1024"},
			{Kind: model.IxCopy, Label: "Copy voucher", Code: "HEMAT10"},
			{Kind: model.IxCall, Label: "Call us", Phone: "+62 812 0000 0000"},
			{Kind: model.IxSingleSelect, Label: "Choose time", Sections: []model.ListSection{
				{Title: "Today", Rows: []model.ListRow{{ID: "t1", Title: "15:00"}, {ID: "t2", Title: "17:00", Description: "Busy"}}},
			}},
		},
	}
}

// What the builder sends reads back, through describe, as the buttons the
// preview showed.
func TestBuildInteractiveRoundTrip(t *testing.T) {
	d := ixDraft()
	msg, err := buildInteractive(d, time.Unix(100, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := describeInteractive(msg.GetInteractiveMessage())
	if c.text != "*Order #1024*\nYour order is ready." {
		t.Errorf("text %q", c.text)
	}
	if c.buttons.Footer != "Toko Rey" {
		t.Errorf("footer %q", c.buttons.Footer)
	}
	want := d.Preview("x", time.Time{}).Buttons
	if len(c.buttons.Buttons) != len(want) {
		t.Fatalf("%d buttons, want %d", len(c.buttons.Buttons), len(want))
	}
	for i, b := range c.buttons.Buttons {
		w := want[i]
		if b.Kind != w.Kind || b.Label != w.Label {
			t.Errorf("button %d: %v %q, want %v %q", i, b.Kind, b.Label, w.Kind, w.Label)
		}
		if w.Kind != model.ButtonList && b.Value != w.Value {
			t.Errorf("button %d value %q, want %q", i, b.Value, w.Value)
		}
	}
	if rows := c.buttons.Buttons[4].Sections[0].Rows; len(rows) != 2 || rows[1].Description != "Busy" {
		t.Errorf("list rows %+v", rows)
	}
}

func TestBuildInteractiveRefusesUnready(t *testing.T) {
	d := ixDraft()
	d.Body = " "
	if _, err := buildInteractive(d, time.Unix(100, 0), nil); err == nil {
		t.Error("built a draft with no text")
	}
	d = ixDraft()
	d.Header = model.IxHeader{Kind: model.IxHeaderImage, File: "/tmp/a.jpg"}
	if _, err := buildInteractive(d, time.Unix(100, 0), nil); err == nil {
		t.Error("built an image header with nothing uploaded")
	}
}

func TestBuildCarousel(t *testing.T) {
	card := func(id string) model.IxCard {
		return model.IxCard{Header: model.IxHeader{Kind: model.IxHeaderImage, File: "/tmp/" + id + ".jpg"},
			Body:    "Card " + id,
			Buttons: []model.IxButton{{Kind: model.IxQuickReply, Label: "Pick", ID: id}, {Kind: model.IxURL, Label: "More", URL: "https://example.com/" + id}}}
	}
	d := &model.InteractiveDraft{Type: model.IxTypeCarousel, Body: "Pick a plan", Cards: []model.IxCard{card("a"), card("b")}}
	if _, err := buildInteractive(d, time.Unix(100, 0), nil); err == nil {
		t.Error("built a carousel with its files not uploaded")
	}
	img := &ixHeaderMedia{Image: &waE2E.ImageMessage{}}
	msg, err := buildInteractive(d, time.Unix(100, 0), nil, img, img)
	if err != nil {
		t.Fatal(err)
	}
	cm := msg.GetInteractiveMessage().GetCarouselMessage()
	if msg.GetInteractiveMessage().GetBody().GetText() != "Pick a plan" || len(cm.GetCards()) != 2 {
		t.Fatalf("carousel %v", msg)
	}
	c := describeInteractive(cm.GetCards()[1])
	if len(c.buttons.Buttons) != 2 || c.buttons.Buttons[0].Value != "b" || !cm.GetCards()[1].GetHeader().GetHasMediaAttachment() {
		t.Errorf("second card %+v", c.buttons)
	}
	d.Cards[1].Buttons = append(d.Cards[1].Buttons, model.IxButton{Kind: model.IxCopy, Label: "Code", Code: "X"})
	if d.Ready() {
		t.Error("a card with three buttons is ready")
	}
}

// Every other type reads back as its preview, and in the shape Baileys
// documents.
func TestBuildInteractiveTypes(t *testing.T) {
	list := model.IxButton{Label: "Menu", Sections: []model.ListSection{{Title: "Food", Rows: []model.ListRow{{ID: "a", Title: "Rice"}}}}}
	title := model.IxHeader{Kind: model.IxHeaderText, Title: "Hi"}
	for name, d := range map[string]*model.InteractiveDraft{
		"list": {Type: model.IxTypeList, Header: title, Body: "Pick", Footer: "f", List: list},
		"offer": {Type: model.IxTypeOffer, Header: title, Body: "Sale", Offer: model.IxOffer{Text: "20% off", Code: "HEMAT", For: time.Hour},
			Buttons: []model.IxButton{{Kind: model.IxURL, Label: "Shop", URL: "https://example.com"}}},
		"template": {Type: model.IxTypeTemplate, Header: title, Body: "Hello", Buttons: []model.IxButton{
			{Kind: model.IxQuickReply, Label: "Yes", ID: "y"}, {Kind: model.IxCall, Label: "Call", Phone: "+62812345678"}}},
		"location": {Type: model.IxTypeLocation},
		"flows": {Body: "x", Header: model.IxHeader{Kind: model.IxHeaderLocation, Title: "Monas", Lat: "-6.17", Lng: "106.8"},
			Buttons: []model.IxButton{{Kind: model.IxSendLocation}, {Kind: model.IxNative, Flow: "cta_catalog", Params: `{"business_phone_number":"62812"}`}}},
	} {
		msg, err := buildInteractive(d, time.Unix(100, 0), nil)
		if err != nil {
			t.Errorf("%s: %v (%v)", name, err, d.Problems())
			continue
		}
		c, want := describe(msg), d.Preview("x", time.Unix(100, 0))
		if c.text != want.Text || c.locReq != want.LocationRequest {
			t.Errorf("%s: text %q, want %q", name, c.text, want.Text)
		}
		got := &model.Message{}
		c.buttons.apply(got)
		if len(got.Buttons) != len(want.Buttons) || got.Footer != want.Footer {
			t.Errorf("%s: %+v, want %+v", name, got.Buttons, want.Buttons)
			continue
		}
		if (got.Offer == nil) != (want.Offer == nil) || got.Offer != nil && (!got.Offer.Ends.Equal(want.Offer.Ends) ||
			got.Offer.Header != "Hi" || got.Offer.Text != want.Offer.Text || got.Offer.Code != want.Offer.Code) {
			t.Errorf("%s: offer %+v, want %+v", name, got.Offer, want.Offer)
		}
		for i, b := range got.Buttons {
			if w := want.Buttons[i]; b.Kind != w.Kind || b.Label != w.Label || b.Value != w.Value {
				t.Errorf("%s: button %d %+v, want %+v", name, i, b, w)
			}
		}
		if name == "offer" && !strings.Contains(msg.InteractiveMessage.GetNativeFlowMessage().GetMessageParamsJSON(), `"expiration_time":3700000`) {
			t.Errorf("offer: %s", msg.InteractiveMessage.GetNativeFlowMessage().GetMessageParamsJSON())
		}
	}
}

// Each device gets the form of a copy-code button it shows.
func TestInteractiveForDevice(t *testing.T) {
	b := &Backend{}
	phone, web := types.NewJID("1", types.DefaultUserServer), types.JID{User: "1", Server: types.DefaultUserServer, Device: 3}
	copyBtn := model.IxButton{Kind: model.IxCopy, Label: "Copy", Code: "HEMAT"}
	build := func(d *model.InteractiveDraft, media *ixHeaderMedia) *waE2E.Message {
		t.Helper()
		msg, err := buildInteractive(d, time.Unix(100, 0), media)
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	native := func(m *waE2E.Message) (int, *ixOffer) {
		nf := m.GetInteractiveMessage().GetNativeFlowMessage()
		return copyIndex(nf), readOffer(nf.GetMessageParamsJSON())
	}

	msg := build(&model.InteractiveDraft{Body: "x", Buttons: []model.IxButton{copyBtn}}, nil)
	if b.forDevice("A", web, msg) != msg {
		t.Error("Web's plain copy button changed")
	}
	if i, o := native(b.forDevice("A", phone, msg)); i >= 0 || o == nil || o.Code != "HEMAT" || o.Text != "Copy" {
		t.Errorf("a phone got button %d, offer %+v", i, o)
	}
	if i, o := native(msg); i != 0 || o != nil {
		t.Error("the message itself changed")
	}

	img := &ixHeaderMedia{Image: &waE2E.ImageMessage{}}
	pic := build(&model.InteractiveDraft{Body: "x", Header: model.IxHeader{Kind: model.IxHeaderImage, File: "a.jpg"},
		Buttons: []model.IxButton{copyBtn}}, img)
	if got := b.forDevice("A", phone, pic); got.GetDocumentWithCaptionMessage().GetMessage().GetInteractiveMessage() == nil {
		t.Errorf("a phone got a picture's copy button unwrapped: %v", got)
	}

	offer := &model.InteractiveDraft{Type: model.IxTypeOffer, Body: "x", Offer: model.IxOffer{Text: "Sale", Code: "HEMAT"}}
	om := build(offer, nil)
	if i, o := native(b.forDevice("A", web, om)); i != 0 || o != nil {
		t.Errorf("Web got button %d, offer %+v", i, o)
	}
	if b.forDevice("A", phone, om) != om {
		t.Error("a phone's offer changed")
	}
	offer.Buttons = []model.IxButton{{Kind: model.IxQuickReply, Label: "Yes", ID: "y"}}
	if got := b.forDevice("A", web, build(offer, nil)); got.InteractiveMessage.GetBody().GetText() != "x\nSale: HEMAT" {
		t.Errorf("Web's text beside a quick reply: %q", got.InteractiveMessage.GetBody().GetText())
	}

	b.sameForAll.Store(types.MessageID("M"), true)
	if b.forDevice("M", web, om) != om {
		t.Error("Web's copy changed though Mac's form was asked for")
	}
	mac := build(&model.InteractiveDraft{Body: "x", CopyForMac: true, Buttons: []model.IxButton{copyBtn}}, nil)
	if _, o := native(mac); o == nil {
		t.Error("Mac's form of a copy button isn't an offer")
	}
}

func TestCarouselCards(t *testing.T) {
	raw := marshal(&waE2E.Message{InteractiveMessage: &waE2E.InteractiveMessage{
		InteractiveMessage: &waE2E.InteractiveMessage_CarouselMessage_{CarouselMessage: &waE2E.InteractiveMessage_CarouselMessage{
			Cards: []*waE2E.InteractiveMessage{{Header: &waE2E.InteractiveMessage_Header{
				Media: &waE2E.InteractiveMessage_Header_ImageMessage{ImageMessage: &waE2E.ImageMessage{JPEGThumbnail: []byte{1}}}}}},
		}}}})
	r := rawMsg{Message: &model.Message{ID: "M", ChatID: "c"}}
	r.fill(raw, nil)
	if len(r.Cards) != 1 || r.Cards[0].ID != "M~card~0" || r.Cards[0].Kind != model.KindImage || len(r.Cards[0].Thumb) != 1 {
		t.Fatalf("cards %+v", r.Cards)
	}
	if media, blob := cardBlob(raw, 0); media != model.MediaImage || len(blob) == 0 {
		t.Errorf("card's media %v, %d bytes", media, len(blob))
	}
	if _, blob := cardBlob(raw, 1); blob != nil {
		t.Error("a card that isn't there has media")
	}
}
