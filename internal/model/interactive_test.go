package model

import (
	"strings"
	"testing"
	"time"
)

func TestInteractiveProblems(t *testing.T) {
	d := &InteractiveDraft{}
	if d.Ready() {
		t.Fatal("an empty draft is ready")
	}
	d.Body = "Hi"
	d.Buttons = []IxButton{{Kind: IxQuickReply, Label: "Yes", ID: "y"}, {Kind: IxQuickReply, Label: "No", ID: "y"}}
	if d.Ready() {
		t.Error("two quick replies share an ID, and it's ready")
	}
	d.Buttons[1].ID = "n"
	if !d.Ready() {
		t.Errorf("not ready: %+v", d.Problems())
	}
	d.Buttons = append(d.Buttons, IxButton{Kind: IxCall, Label: "Call", Phone: "call me"})
	if d.Ready() {
		t.Error("a call button without a number is ready")
	}
	d.Buttons[2].Phone = "+62 812-3456-7890"
	d.Footer = strings.Repeat("x", 70)
	ps := d.Problems()
	if !d.Ready() || len(ps) != 1 || ps[0].Field != "footer" || ps[0].Blocking {
		t.Errorf("a long footer: %+v", ps)
	}
	d.Buttons = append(d.Buttons,
		IxButton{Kind: IxSingleSelect, Label: "A", Sections: []ListSection{{Rows: []ListRow{{ID: "a", Title: "A"}}}}},
		IxButton{Kind: IxSingleSelect, Label: "B", Sections: []ListSection{{Rows: []ListRow{{ID: "b", Title: "B"}}}}})
	if d.Ready() {
		t.Error("two lists are ready")
	}
}

func TestInteractivePreview(t *testing.T) {
	d := &InteractiveDraft{
		Header:  IxHeader{Kind: IxHeaderText, Title: "Menu"},
		Body:    "Pick one",
		Footer:  " via bot ",
		Buttons: []IxButton{{Kind: IxCall, Label: "Call", Phone: "+62812"}, {Kind: IxSingleSelect}},
	}
	m := d.Preview("p", time.Time{})
	if m.Text != "*Menu*\nPick one" || m.Footer != "via bot" {
		t.Errorf("text %q footer %q", m.Text, m.Footer)
	}
	if m.Buttons[0].Kind != ButtonCall || m.Buttons[0].Value != "tel:+62812" || m.Buttons[1].Label != "Select" {
		t.Errorf("buttons %+v", m.Buttons)
	}
	d.Header = IxHeader{Kind: IxHeaderDocument, File: "/home/rey/menu.pdf", Title: "Menu"}
	if m := d.Preview("p", time.Time{}); m.Media != MediaDocument || m.FileName != "menu.pdf" {
		t.Errorf("document header: %v %q", m.Media, m.FileName)
	}
}

// TestPreviewForMac shows a copy button in the form chosen for WhatsApp for
// Mac as the offer it's sent as.
func TestPreviewForMac(t *testing.T) {
	d := &InteractiveDraft{Header: IxHeader{Kind: IxHeaderText, Title: "Sale"}, Body: "Hello", CopyForMac: true,
		Buttons: []IxButton{{Kind: IxQuickReply, Label: "Yes", ID: "y"}, {Kind: IxCopy, Label: "Copy", Code: "HEMAT"}}}
	m := d.Preview("x", time.Time{})
	if m.Offer == nil || m.Offer.Text != "Sale" || m.Offer.Code != "HEMAT" || m.Text != "Hello" || len(m.Buttons) != 1 {
		t.Fatalf("offer %+v, text %q, %d buttons", m.Offer, m.Text, len(m.Buttons))
	}
	if len(d.Buttons) != 2 || d.Buttons[1].Kind != IxCopy {
		t.Fatalf("the draft changed: %+v", d.Buttons)
	}
	d.Header = IxHeader{Kind: IxHeaderImage, File: "a.jpg"}
	if m := d.Preview("x", time.Time{}); m.Offer != nil || len(m.Buttons) != 2 {
		t.Fatalf("with a picture: offer %+v, %d buttons", m.Offer, len(m.Buttons))
	}
}
