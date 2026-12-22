package model

import "testing"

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
		{"copy in a group", InteractiveDraft{Buttons: []IxButton{code}}, true, [ixApps]IxShow{IxAndroid: IxUnsure, IxIPhone: IxHidden, IxMac: IxHidden}},
		{"copy for Mac", InteractiveDraft{CopyForMac: true, Buttons: []IxButton{code}}, true, [ixApps]IxShow{IxHidden}},
		{"carousel", InteractiveDraft{Type: IxTypeCarousel, Cards: []IxCard{{Buttons: []IxButton{code}}}}, false, [ixApps]IxShow{IxMac: IxHidden}},
		{"mixed card", InteractiveDraft{Type: IxTypeCarousel, Cards: []IxCard{{Buttons: []IxButton{reply, link}}}}, false, [ixApps]IxShow{IxWeb: IxUnsure, IxMac: IxHidden}},
		{"two codes", InteractiveDraft{Buttons: []IxButton{code, code}}, false, [ixApps]IxShow{IxAndroid: IxUnsure, IxBusiness: IxUnsure, IxIPhone: IxUnsure, IxMac: IxHidden}},
		{"list", InteractiveDraft{Type: IxTypeList}, false, [ixApps]IxShow{}},
		{"template", InteractiveDraft{Type: IxTypeTemplate}, false, [ixApps]IxShow{IxHidden, IxHidden, IxHidden, IxHidden, IxHidden}},
		{"single_select", InteractiveDraft{Buttons: []IxButton{{Kind: IxSingleSelect}}}, false,
			[ixApps]IxShow{IxDegraded, IxUnsure, IxUnsure, IxHidden, IxUnsure}},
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
