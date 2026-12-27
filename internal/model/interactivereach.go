package model

import (
	"encoding/json"
	"slices"
	"strings"
)

// WhatsApp made interactive messages for businesses, and each of its apps
// shows other ones: what a draft's recipients see depends on the app they
// read it on. Reach says which, as Baileys' documentation found by trying
// them (https://baileys.wiki/messaging/interactive-messages) and as
// messages sent to an iPhone, an Android phone and WhatsApp Web showed
// (docs/interactive-builder.md, Tried on the apps); the builder shows it before anything is sent. A message its app doesn't show is
// still delivered, so nothing says so afterwards.

// IxApp is one of WhatsApp's apps.
type IxApp int

const (
	IxWeb      IxApp = iota // WhatsApp Web, and Windows, which runs it
	IxAndroid               // the consumer app
	IxBusiness              // WhatsApp Business on Android
	IxIPhone
	IxMac
	ixApps
)

// Label is the app's name in the builder.
func (a IxApp) Label() string {
	return [...]string{"Web & Windows", "Android", "Android Business", "iPhone", "Mac"}[a]
}

// IxShow is whether an app shows a message, from best to worst.
type IxShow int

const (
	IxShows    IxShow = iota
	IxUnsure          // nobody has checked, or it depends on the account
	IxDegraded        // shows a part, or says to open the phone
	IxHidden          // shows nothing of it
)

// IxReach is which apps show something, and why some don't.
type IxReach struct {
	Apps  [ixApps]IxShow
	Notes []string
}

// Full reports whether every app shows it.
func (r IxReach) Full() bool { return r.Apps == [ixApps]IxShow{} }

// limit lowers what apps show, and says why.
func (r *IxReach) limit(show IxShow, why string, apps ...IxApp) {
	for _, a := range apps {
		r.Apps[a] = max(r.Apps[a], show)
	}
	if why != "" && !slices.Contains(r.Notes, why) {
		r.Notes = append(r.Notes, why)
	}
}

// add lowers r to what o's apps show too.
func (r *IxReach) add(o IxReach) {
	for a, s := range o.Apps {
		r.limit(s, "", IxApp(a))
	}
	for _, n := range o.Notes {
		r.limit(0, n)
	}
}

var ixAllApps = []IxApp{IxWeb, IxAndroid, IxBusiness, IxIPhone, IxMac}

// IxFlow is a native flow the builder can name in an IxNative button.
type IxFlow struct {
	Name, Label string
	// First is a flow WhatsApp Web shows only as a message's first
	// button, Grouped one it also takes after others, and Phone one it
	// has no button for: it says to open the phone.
	First, Grouped, Phone bool
	Needs                 string // what its button takes to show
}

// IxFlows are the native flows WhatsApp Web knows, besides those with a
// button kind of their own.
var IxFlows = []IxFlow{
	{Name: "cta_catalog", Label: "View catalog", Grouped: true, Needs: "a business with a catalog"},
	{Name: "catalog_message", Label: "View catalog", Grouped: true, Needs: "a business with a catalog"},
	{Name: "galaxy_message", Label: "Open form", Grouped: true, Needs: "a WhatsApp Flow published by a business"},
	{Name: "form_message", Label: "Open form", Grouped: true, Needs: "the questions of a form, which the Form type sends"},
	{Name: "review_and_pay", Label: "Review and pay", First: true, Needs: "an order in its parameters"},
	{Name: "payment_info", Label: "Payment info", First: true, Needs: "payments turned on for the account"},
	{Name: "review_order", Label: "Order status", First: true, Needs: "an order's status in its parameters"},
	{Name: "order_status", Label: "Order status", Grouped: true, Needs: "an order's status in its parameters"},
	{Name: "payment_status", Label: "Payment status", First: true, Needs: "payments turned on for the account"},
	{Name: "payment_method", Label: "Payment method", First: true, Needs: "payments turned on for the account"},
	{Name: "payment_reminder", Label: "Payment reminder", Grouped: true, Needs: "payments turned on for the account"},
	{Name: "payment_request", Label: "Payment request", Grouped: true, Needs: "payments turned on for the account"},
	{Name: "offer_payment_account", Label: "Pix key", First: true, Needs: "a Pix key in its parameters (Brazil)"},
	{Name: "br_payment_state", Label: "Payment", First: true, Needs: "payments in Brazil"},
	{Name: "booking_confirmation", Label: "Booking", Grouped: true, Needs: "a booking in its parameters"},
	{Name: "booking_status", Label: "Booking", First: true, Needs: "a booking in its parameters"},
	{Name: "open_webview", Label: "Open", First: true, Needs: "a web page WhatsApp allows"},
	{Name: "message_with_link_status", Label: "Open", First: true, Needs: "a link's status in its parameters"},
	{Name: "call_permission_request", Label: "Allow calls", First: true, Needs: "a business that may call"},
	{Name: "api_signup", Label: "Sign up", Grouped: true, Needs: "a signup in its parameters"},
	{Name: "inapp_signup", Label: "Sign up", Grouped: true, Needs: "a signup in its parameters"},
	{Name: "cta_app", Label: "Open app", Grouped: true, Needs: "an app in its parameters"},
	{Name: "address_message", Label: "Send address", Phone: true, Needs: "a business in a country with addresses (India, Singapore)"},
	{Name: "cta_reminder", Label: "Set reminder", Phone: true},
	{Name: "cta_cancel_reminder", Label: "Cancel reminder", Phone: true},
}

// ixGroupable are the native flows WhatsApp Web takes after a message's
// first button.
func ixGroupable(name string) bool {
	switch name {
	case "quick_reply", "cta_url", "cta_call", "cta_copy":
		return true
	}
	f, ok := ixFlow(name)
	return ok && f.Grouped
}

func ixFlow(name string) (IxFlow, bool) {
	for _, f := range IxFlows {
		if f.Name == name {
			return f, true
		}
	}
	return IxFlow{}, false
}

// FlowLabel is the text of a native flow button: its parameters', or else
// the flow's.
func FlowLabel(name, params string) string {
	var p struct {
		Text string `json:"display_text"`
		CTA  string `json:"flow_cta"` // galaxy_message's
	}
	_ = json.Unmarshal([]byte(params), &p)
	if t := first(trimmed(p.Text), trimmed(p.CTA)); t != "" {
		return t
	}
	name = trimmed(name)
	if f, ok := ixFlow(name); ok {
		return f.Label
	}
	return first(strings.ReplaceAll(name, "_", " "), "Button")
}

// TypeReach is which apps show messages of type t at all, whatever is in
// them.
func TypeReach(t IxType) IxReach {
	var r IxReach
	switch t {
	case IxTypeCarousel:
		r.limit(IxHidden, "WhatsApp for Mac shows “This message can't be displayed here” instead of a carousel.", IxMac)
	case IxTypeForm:
		r.limit(IxUnsure, "Forms showed on Android and WhatsApp Web. Nobody has checked the other apps.", IxBusiness, IxIPhone, IxMac)
		r.limit(0, "On WhatsApp Web, your own copy of a form has no button. The people you send it to see one.")
	}
	return r
}

// payReach is which apps show a payment message. What Android does with each
// status of an order is what one phone showed (docs/interactive-builder.md).
func payReach(p *IxPayment) IxReach {
	var r IxReach
	const unchecked = "Nobody has checked the other apps."
	switch p.Kind {
	case IxPayRequest:
		r.limit(IxDegraded, "Android shows only the text, without the button, until WhatsApp turns payment requests on for the person who gets it. "+
			"Put the link or number in the text too, or use a Link or Copy code button, which everyone sees.", IxAndroid)
		r.limit(IxUnsure, unchecked, IxWeb, IxBusiness, IxIPhone, IxMac)
		return r
	case IxPayPix:
		r.limit(0, "Android shows the Pix key without the message's text.")
		fallthrough
	case IxPayOrder:
		r.limit(0, "WhatsApp may refuse it from an account that can't use payments; it then says it wasn't sent. Buttons with a link or a code always go.")
	case IxPayUpdate:
		r.limit(0, "It shows as a reply to the order with the same ID in this chat. Say in the text too that it was paid: WhatsApp Web doesn't mark the order.")
		switch p.Status {
		case "confirmed", "out_for_delivery", "delayed", "failed", "refunded":
			r.limit(IxHidden, "Android doesn't show an update that says "+IxLabel(IxStatuses, p.Status)+", nor its text. Choose another status, or send it as a plain message.", IxAndroid)
			r.limit(IxUnsure, "Nobody has checked this status on the other apps.", IxWeb, IxBusiness, IxIPhone, IxMac)
			return r
		case "shipped", "delivered", "completed":
			r.limit(0, "Android marks the order as paid when an update says "+IxLabel(IxStatuses, p.Status)+", even one that says nothing of its payment.")
		}
	case IxPayReminder:
		r.limit(0, "Most people see only the text and the button. Write the amount and the date in the text too.")
	}
	r.limit(IxUnsure, "This kind showed on Android and WhatsApp Web. "+unchecked, IxBusiness, IxIPhone, IxMac)
	return r
}

// ButtonReach is which apps show button b of a draft, in a group or not.
func (d *InteractiveDraft) ButtonReach(b IxButton, group bool) IxReach {
	var r IxReach
	b = b.typed()
	switch b.Kind {
	case IxCopy:
		switch {
		case d.Type == IxTypeCarousel:
		case d.CopyForMac && (d.Header.media() || d.Header.Kind == IxHeaderLocation):
			// It goes in an envelope (wa's forPhone).
			r.limit(IxHidden, "In the form WhatsApp for Mac shows, WhatsApp Web can't load a message with a header like this one's.", IxWeb)
		case d.CopyForMac:
			r.limit(IxDegraded, "In the form WhatsApp for Mac shows, WhatsApp Web shows the message without its copy button. Put the code in the text too.", IxWeb)
		case group:
			r.limit(IxHidden, "In a group, iPhones hide the whole message, whatever else is in it, and WhatsApp for Mac hides the copy button. Choose “Phones & Mac” to reach them.", IxIPhone, IxMac)
		default:
			r.limit(IxHidden, "WhatsApp for Mac hides the copy button. Put the code in the text too, or choose “Phones & Mac”.", IxMac)
		}
	case IxSingleSelect:
		r.limit(IxHidden, "WhatsApp Web and iPhones don't show a message with a list button, whatever else is in it. The List type shows everywhere.", IxWeb, IxIPhone)
		r.limit(IxUnsure, "", IxBusiness, IxMac)
	case IxSendLocation:
		r.limit(IxHidden, "Phones and WhatsApp Web don't show a message with a location button, whatever else is in it.",
			IxWeb, IxAndroid, IxIPhone)
		r.limit(IxUnsure, "", IxBusiness, IxMac)
	case IxNative:
		r = flowReach(b.Name())
	}
	return r
}

func flowReach(name string) IxReach {
	var r IxReach
	f, ok := ixFlow(name)
	switch {
	case name == "":
	case name == "menu_options", name == "a2ui_reply_action":
		r.limit(IxHidden, "No app has a button for "+name+".", ixAllApps...)
	case !ok:
		r.limit(IxDegraded, "WhatsApp Web doesn't know "+name+": it says to open the phone. Phones may show nothing.", IxWeb)
		r.limit(IxUnsure, "", IxAndroid, IxBusiness, IxIPhone, IxMac)
	case f.Phone:
		r.limit(IxDegraded, "WhatsApp Web says to open the phone for "+name+".", IxWeb)
		r.limit(IxUnsure, "", IxAndroid, IxBusiness, IxIPhone, IxMac)
	default:
		r.limit(IxUnsure, "", ixAllApps...)
	}
	if ok && f.Needs != "" {
		r.limit(0, name+" needs "+f.Needs+", and shows only where WhatsApp turned it on.")
	}
	return r
}

// Reach is which apps show the draft, sent to a group or to a person.
func (d *InteractiveDraft) Reach(group bool) IxReach {
	r := TypeReach(d.Type)
	switch d.Type {
	case IxTypeForm:
		if group {
			r.limit(0, "In a group, answers from phones come to you in private. Those from WhatsApp Web go to the group, where everyone sees them.")
		}
		return r
	case IxTypeList, ixTypeLocation, ixTypeTemplate:
		return r
	case IxTypePayment:
		return payReach(&d.Payment)
	case IxTypeCarousel:
		for _, c := range d.Cards {
			d.buttonsReach(&r, c.Buttons, group)
		}
		return r
	case IxTypeOffer:
		d.offerReach(&r, group)
	}
	if d.Header.Kind == IxHeaderLocation {
		r.limit(IxDegraded, "WhatsApp Web leaves a location header out; the text and buttons still show.", IxWeb)
	}
	d.buttonsReach(&r, d.Buttons, group)
	return r
}

func (d *InteractiveDraft) offerReach(r *IxReach, group bool) {
	reply := slices.ContainsFunc(d.Buttons, func(b IxButton) bool { return b.typed().Kind == IxQuickReply })
	switch {
	case group || d.CopyForMac:
		r.limit(IxDegraded, "WhatsApp Web doesn't show the offer, only the message's text. Put the code or link in it too.", IxWeb)
	case reply || len(d.Buttons) >= IxMaxCTA:
		r.limit(IxDegraded, "WhatsApp Web doesn't show offers. It gets the code or link in the text instead, since there's no room for a button.", IxWeb)
	case trimmed(d.Offer.Code) != "":
		r.limit(0, "WhatsApp Web doesn't show offers, so it gets a copy button instead.")
		r.limit(IxHidden, "WhatsApp for Mac hides that copy button. Choose “Phones & Mac” to show the offer there.", IxMac)
	default:
		r.limit(0, "WhatsApp Web doesn't show offers, so it gets a link button instead.")
	}
}

// IxMaxCTA is how many call-to-action buttons WhatsApp Web shows in a
// message.
const IxMaxCTA = 3

// Worst is the least any app shows.
func (r IxReach) Worst() IxShow { return slices.Max(r.Apps[:]) }

// buttonsReach lowers r to what the buttons show, together and one by one.
func (d *InteractiveDraft) buttonsReach(r *IxReach, buttons []IxButton, group bool) {
	replies, ctas, codes := 0, 0, 0
	for i, b := range buttons {
		b = b.typed()
		r.add(d.ButtonReach(b, group))
		if b.Kind == IxQuickReply {
			replies++
		} else {
			ctas++
		}
		if b.Kind == IxCopy {
			codes++
		}
		if i > 0 && !ixGroupable(b.Name()) && b.Name() != "" {
			r.limit(IxHidden, "WhatsApp Web refuses a message with "+b.Name()+" after another button. Make it the first, or the only one.", IxWeb)
		}
	}
	if codes > 1 && !group && d.Type != IxTypeCarousel {
		r.limit(IxUnsure, "Phones turn one code into an offer card; nobody has checked what they do with a second.", IxAndroid, IxBusiness, IxIPhone)
	}
	if replies > 0 && ctas > 0 && d.Type == IxTypeCarousel {
		r.limit(IxUnsure, "WhatsApp Web refuses a message that mixes quick replies with other buttons, and nobody has checked a card that does.", IxWeb)
	} else if replies > 0 && ctas > 0 {
		r.limit(IxHidden, "WhatsApp Web refuses a message that mixes quick replies with other buttons.", IxWeb)
	}
	if ctas > IxMaxCTA {
		r.limit(IxHidden, "WhatsApp Web refuses a message with more than 3 links, calls and codes.", IxWeb)
	}
}
