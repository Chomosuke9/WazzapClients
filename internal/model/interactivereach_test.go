package model

import (
	"slices"
	"strings"
	"testing"
)

func TestReach(t *testing.T) {
	reply := IxButton{Kind: IxQuickReply, Label: "Yes", ID: "y"}
	link := IxButton{Kind: IxURL, Label: "Open", URL: "https://example.com"}
	code := IxButton{Kind: IxCopy, Label: "Copy", Code: "X"}
	for _, tc := range []struct {
		name  string
		d     InteractiveDraft
		group bool
		want  [ixApps]IxShow // Web, Android, Business, iPhone, Mac
	}{
		{"replies", InteractiveDraft{Buttons: []IxButton{reply, reply}}, true, [ixApps]IxShow{}},
		{"mixed", InteractiveDraft{Buttons: []IxButton{reply, link}}, false, [ixApps]IxShow{IxHidden}},
		{"four links", InteractiveDraft{Buttons: []IxButton{link, link, link, link}}, false, [ixApps]IxShow{IxHidden}},
		{"copy", InteractiveDraft{Buttons: []IxButton{code}}, false, [ixApps]IxShow{IxMac: IxHidden}},
		{"copy in a group", InteractiveDraft{Buttons: []IxButton{code}}, true, [ixApps]IxShow{IxIPhone: IxHidden, IxMac: IxHidden}},
		{"copy for Mac", InteractiveDraft{CopyForMac: true, Buttons: []IxButton{code}}, true, [ixApps]IxShow{IxDegraded}},
		{"copy for Mac, image", InteractiveDraft{CopyForMac: true, Header: IxHeader{Kind: IxHeaderImage}, Buttons: []IxButton{code}}, true, [ixApps]IxShow{IxHidden}},
		{"carousel", InteractiveDraft{Type: IxTypeCarousel, Cards: []IxCard{{Buttons: []IxButton{code}}}}, false, [ixApps]IxShow{IxMac: IxHidden}},
		{"mixed card", InteractiveDraft{Type: IxTypeCarousel, Cards: []IxCard{{Buttons: []IxButton{reply, link}}}}, false, [ixApps]IxShow{IxWeb: IxUnsure, IxMac: IxHidden}},
		{"two codes", InteractiveDraft{Buttons: []IxButton{code, code}}, false, [ixApps]IxShow{IxAndroid: IxUnsure, IxBusiness: IxUnsure, IxIPhone: IxUnsure, IxMac: IxHidden}},
		{"list", InteractiveDraft{Type: IxTypeList}, false, [ixApps]IxShow{}},
		{"form", InteractiveDraft{Type: IxTypeForm}, false, [ixApps]IxShow{IxBusiness: IxUnsure, IxIPhone: IxUnsure, IxMac: IxUnsure}},
		{"order", InteractiveDraft{Type: IxTypePayment}, false, [ixApps]IxShow{IxBusiness: IxUnsure, IxIPhone: IxUnsure, IxMac: IxUnsure}},
		{"pay button", InteractiveDraft{Type: IxTypePayment, Payment: IxPayment{Kind: IxPayRequest}}, false,
			[ixApps]IxShow{IxUnsure, IxDegraded, IxUnsure, IxUnsure, IxUnsure}},
		{"single_select", InteractiveDraft{Buttons: []IxButton{{Kind: IxSingleSelect}}}, false,
			[ixApps]IxShow{IxHidden, IxShows, IxUnsure, IxHidden, IxUnsure}},
		{"send_location", InteractiveDraft{Buttons: []IxButton{{Kind: IxSendLocation}, link}}, true,
			[ixApps]IxShow{IxHidden, IxHidden, IxUnsure, IxHidden, IxUnsure}},
		{"catalog", InteractiveDraft{Buttons: []IxButton{{Kind: IxNative, Flow: "cta_catalog"}}}, false,
			[ixApps]IxShow{IxUnsure, IxUnsure, IxUnsure, IxUnsure, IxUnsure}},
		{"first only", InteractiveDraft{Buttons: []IxButton{link, {Kind: IxNative, Flow: "open_webview"}}}, false,
			[ixApps]IxShow{IxHidden, IxUnsure, IxUnsure, IxUnsure, IxUnsure}},
	} {
		r := tc.d.Reach(tc.group)
		if r.Apps != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, r.Apps, tc.want)
		}
		if !r.Full() && len(r.Notes) == 0 {
			t.Errorf("%s: limited without saying why", tc.name)
		}
	}
}

// TestReachStatuses keeps an order update's reach to what an Android phone
// showed of each status, sent about an order of its own.
func TestReachStatuses(t *testing.T) {
	hidden := []string{"confirmed", "out_for_delivery", "delayed", "failed", "refunded"}
	paid := []string{"shipped", "delivered", "completed"}
	for _, st := range IxStatuses {
		d := InteractiveDraft{Type: IxTypePayment, Payment: IxPayment{Kind: IxPayUpdate, Status: st.Name}}
		r := d.Reach(true)
		if got, want := r.Apps[IxAndroid] == IxHidden, slices.Contains(hidden, st.Name); got != want {
			t.Errorf("%s: hidden on Android is %v, was %v", st.Name, got, want)
		}
		marks := slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "marks the order as paid") })
		if want := slices.Contains(paid, st.Name); marks != want {
			t.Errorf("%s: says it marks the order as paid: %v, want %v", st.Name, marks, want)
		}
	}
}

// TestReachMatchesResults keeps Reach to what WhatsApp's apps showed of
// messages sent to them (docs/interactive-builder.md, Tried on the apps).
// One shown in part counts as shown.
func TestReachMatchesResults(t *testing.T) {
	reply := IxButton{Kind: IxQuickReply, Label: "Yes", ID: "y"}
	link := IxButton{Kind: IxURL, Label: "Open", URL: "https://example.com"}
	call := IxButton{Kind: IxCall, Label: "Call", Phone: "+12025550123"}
	code := IxButton{Kind: IxCopy, Label: "Copy", Code: "X"}
	list, place := IxButton{Kind: IxSingleSelect}, IxButton{Kind: IxSendLocation}
	text, image := IxHeader{Kind: IxHeaderText}, IxHeader{Kind: IxHeaderImage}
	buttons := func(h IxHeader, bs ...IxButton) InteractiveDraft { return InteractiveDraft{Header: h, Buttons: bs} }
	cards := func(bs ...IxButton) InteractiveDraft {
		return InteractiveDraft{Type: IxTypeCarousel, Cards: []IxCard{{Buttons: bs}, {Buttons: bs}}}
	}
	mac := buttons(IxHeader{}, code, link)
	mac.CopyForMac = true
	all := []IxApp{IxWeb, IxAndroid, IxIPhone}
	for _, tc := range []struct {
		name    string
		d       InteractiveDraft
		hidden  []IxApp // in a group
		private bool    // it showed on all of them in a private chat
	}{
		{"quick replies", buttons(text, reply, reply, reply), nil, false},
		{"10 quick replies", buttons(text, slices.Repeat([]IxButton{reply}, 10)...), nil, false},
		{"copy code", buttons(text, code), []IxApp{IxIPhone}, true},
		{"image, link, call, copy code", buttons(image, link, call, code), []IxApp{IxIPhone}, true},
		{"video", buttons(IxHeader{Kind: IxHeaderVideo}, reply), nil, false},
		{"document", buttons(IxHeader{Kind: IxHeaderDocument}, link), nil, false},
		{"location header", buttons(IxHeader{Kind: IxHeaderLocation}, link), nil, false},
		{"list button", buttons(IxHeader{}, list, link), []IxApp{IxWeb, IxIPhone}, false},
		{"location button", buttons(IxHeader{}, place, link), all, false},
		{"mixed", buttons(IxHeader{}, reply, link, call), []IxApp{IxWeb}, false},
		{"four", buttons(IxHeader{}, link, link, call, code), []IxApp{IxWeb, IxIPhone}, false},
		{"Phones & Mac", mac, nil, true},
		{"list", InteractiveDraft{Type: IxTypeList}, nil, false},
		{"carousel of replies", cards(reply, reply), nil, false},
		{"carousel of codes", cards(link, code), nil, false},
		{"offer with a code", InteractiveDraft{Type: IxTypeOffer, Header: text, Offer: IxOffer{Code: "X"}, Buttons: []IxButton{link}}, nil, true},
		{"offer with a link", InteractiveDraft{Type: IxTypeOffer, Offer: IxOffer{URL: link.URL}}, nil, true},
	} {
		group, private := tc.d.Reach(true).Apps, tc.d.Reach(false).Apps
		for _, a := range all {
			if got, want := group[a] == IxHidden, slices.Contains(tc.hidden, a); got != want {
				t.Errorf("%s in a group, %s: hidden is %v, was %v", tc.name, a.Label(), got, want)
			}
			if tc.private && private[a] == IxHidden {
				t.Errorf("%s in a private chat, %s: hidden, but it showed", tc.name, a.Label())
			}
		}
		if tc.d.Type == IxTypeOffer && group[IxWeb] != IxDegraded {
			t.Errorf("%s in a group: WhatsApp Web shows its text only", tc.name)
		}
	}
}

// TestReachNamedFlows gives a known button written out as another native
// flow the same reach as its own kind.
func TestReachNamedFlows(t *testing.T) {
	reply := IxButton{Kind: IxQuickReply, Label: "Yes", ID: "y"}
	for k := range IxNative {
		typed := IxButton{Kind: k, Label: "No", ID: "n", Code: "C"}
		named := IxButton{Kind: IxNative, Flow: k.NativeName(), Params: `{"display_text":"No","copy_code":"C"}`}
		for _, group := range []bool{false, true} {
			a := (&InteractiveDraft{Buttons: []IxButton{reply, typed}}).Reach(group)
			b := (&InteractiveDraft{Buttons: []IxButton{reply, named}}).Reach(group)
			if a.Apps != b.Apps {
				t.Errorf("%s, group %v: %v, written out %v", k.NativeName(), group, a.Apps, b.Apps)
			}
			offer := InteractiveDraft{Type: IxTypeOffer, Offer: IxOffer{Text: "Sale", Code: "HEMAT"}}
			offer.Buttons = []IxButton{typed}
			a = offer.Reach(group)
			offer.Buttons = []IxButton{named}
			b = offer.Reach(group)
			if a.Apps != b.Apps || !slices.Equal(a.Notes, b.Notes) {
				t.Errorf("an offer with %s, group %v: %v, written out %v", k.NativeName(), group, a, b)
			}
		}
	}
}
