package ui

import (
	"strings"
	"testing"
)

// TestSendContactsOpens checks Attach > Contact and contact info's Share
// open the picker (they used to do nothing), and that Send contacts lists
// you first, then every saved contact A–Z, like WhatsApp.
func TestSendContactsOpens(t *testing.T) {
	u, _, frame := selectUI(t)
	u.SelectID("rina")
	u.openContactPicker()
	frame()
	if u.dialog.kind != dialogForward || !u.dialog.contacts {
		t.Fatalf("Attach > Contact opened %v", u.dialog.kind)
	}
	rows := u.forwardRows(&u.dialog)
	if len(rows) < 2 || rows[0].header != "You" {
		t.Fatalf("Send contacts starts with %+v, want the You section", rows)
	}
	var names []string
	inContacts := false
	for _, r := range rows {
		if r.header == "Contacts" {
			inContacts = true
			continue
		}
		if inContacts && r.header == "" {
			names = append(names, r.name)
		}
	}
	if len(names) == 0 {
		t.Fatal("Send contacts lists no contacts")
	}
	for i := 1; i < len(names); i++ {
		if lower(names[i-1]) > lower(names[i]) {
			t.Errorf("contacts not A–Z: %q before %q", names[i-1], names[i])
		}
	}
	u.closeDialog()
	frame()
	u.openShareContact("rina")
	frame()
	if u.dialog.kind != dialogForward || u.dialog.share != "rina" {
		t.Fatalf("Share contact opened %v share %q", u.dialog.kind, u.dialog.share)
	}
}

func lower(s string) string { return strings.ToLower(s) }
