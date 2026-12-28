package model

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]int64{"49.90": 4990, "49,90": 4990, "50.000": 5000000, "50,000": 5000000, "1.250,50": 125050, "1,250.5": 125050,
		"Rp 50.000": 5000000, "Rp50.000,-": 5000000, "Rp. 1.250.000": 125000000, "R$ 0,99": 99, "US$5": 500, "€ 12": 1200, "0": 0, "1 250,00": 125000, "1250": 125000} {
		if got, ok := ParseAmount(in); !ok || got != want {
			t.Errorf("%q is %d, %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "free", "-5", "5-", "1.2345", "12.34.56", "1,250.000", "0.500", "1250.500", ".50", "50k", "50 EUR", "1..250", "{total}", "99999999999999999999"} {
		if got, ok := ParseAmount(in); ok {
			t.Errorf("%q is taken for %d", in, got)
		}
	}
	for want, got := range map[string]string{"R$49.90": FormatAmount(4990, "BRL"), "Rp1,250,000": FormatAmount(125000000, "IDR"), "CHF 0.05": FormatAmount(5, "CHF")} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The codes are Baileys' makePixCode's.
func TestPixCode(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		total     int64
		ref, want string
	}{
		{"Padaria São João", "pix@example.com", 4990, "A1", "00020126370014br.gov.bcb.pix0115pix@example.com520400005303986540549.905802BR5916Padaria Sao Joao6001*62060502A16304E934"},
		{"Loja", "pix@example.com", -1, "", "00020126370014br.gov.bcb.pix0115pix@example.com5204000053039865802BR5904Loja6001*62070503***6304F47E"},
	} {
		if got, err := PixCode(tc.name, tc.key, tc.total, tc.ref); err != nil || got != tc.want {
			t.Errorf("%s: %q, %v", tc.name, got, err)
		}
	}
	if _, err := PixCode("Loja", strings.Repeat("x", 90), -1, ""); err == nil {
		t.Error("a key that doesn't fit made a code")
	}
	for in, want := range map[string][2]string{"pix@example.com": {"pix@example.com", "EMAIL"}, "+55 11 99999-9999": {"+5511999999999", "PHONE"},
		"123.456.789-09": {"12345678909", "CPF"}, "12.345.678/0001-95": {"12345678000195", "CNPJ"},
		"123e4567-e89b-12d3-a456-426655440000": {"123e4567-e89b-12d3-a456-426655440000", "EVP"}, "11 9999": {"11 9999", ""}} {
		if key, kind := PixKey(in); key != want[0] || kind != want[1] {
			t.Errorf("%q is %q, a %q", in, key, kind)
		}
	}
}

func orderDraft() *InteractiveDraft {
	return &InteractiveDraft{Type: IxTypePayment, Body: "Your order", Payment: IxPayment{Ref: "ORDER-1042", Currency: "brl",
		Items:    []IxItem{{Name: "Blue mug", Price: "20", Count: "2"}, {Name: "Gift box", Price: "5,00"}},
		Shipping: "10", Discount: "5.10", Methods: []IxMethod{{Kind: IxPayPixKey, Name: "Loja Azul", Key: "pix@example.com"}}}}
}

func TestPaymentPreview(t *testing.T) {
	d := orderDraft()
	if ps := d.Problems(); len(ps) > 0 {
		t.Fatalf("a good order has problems: %v", ps)
	}
	m := d.Preview("x", time.Time{})
	if want := (Payment{Ref: "ORDER-1042", Title: "Blue mug, Gift box", Detail: "3 items", Total: "R$49.90"}); m.Payment == nil || *m.Payment != want {
		t.Errorf("card %+v, want %+v", m.Payment, want)
	}
	if len(d.Answers()) > 0 {
		t.Error("a payment can be answered")
	}
	d.Payment.Kind, d.Payment.Status = IxPayUpdate, "out_for_delivery"
	if m := d.Preview("x", time.Time{}); m.Text != "Status: out for delivery\nYour order" || len(m.Buttons) > 0 {
		t.Errorf("an update shows %q, %v", m.Text, m.Buttons)
	}
	d.Payment = IxPayment{Kind: IxPayRequest, Button: "Copy CLABE", Methods: []IxMethod{{Kind: IxPayAccount, Number: " 0321 "}, {Kind: IxPayLink}}}
	if b := d.Preview("x", time.Time{}).Buttons; len(b) != 1 || b[0].Kind != ButtonCopy || b[0].Label != "Copy CLABE" || b[0].Value != "0321" {
		t.Errorf("a request's button %+v", b)
	}
}

func TestPaymentProblems(t *testing.T) {
	link := []IxMethod{{Kind: IxPayLink, URL: "https://example.com/pay"}}
	account := IxMethod{Kind: IxPayAccount, Number: "123", Name: "Toko Rey", Bank: "BCA"}
	for _, tc := range []struct {
		name, want string // "" for none
		change     func(p *IxPayment)
	}{
		{"a price", "item 2's price as an amount", func(p *IxPayment) { p.Items[1].Price = "five" }},
		{"no price", "item 1's price as an amount", func(p *IxPayment) { p.Items[0].Price = "" }},
		{"no name", "Name item 1", func(p *IxPayment) { p.Items[0].Name = "" }},
		{"half an item", "whole number", func(p *IxPayment) { p.Items[0].Count = "1.5" }},
		{"nothing to pay for", "Add an item, or write the total", func(p *IxPayment) { p.Items = nil }},
		{"a total alone", "", func(p *IxPayment) { p.Items, p.Total = nil, "49.90" }},
		{"a big discount", "larger than the order", func(p *IxPayment) { p.Discount = "100" }},
		{"too much", "too much", func(p *IxPayment) { p.Items[0].Price, p.Items[0].Count = "90071992547409", "9000000000" }},
		{"no way to pay", "Add a way to pay", func(p *IxPayment) { p.Methods = nil }},
		{"Pix in rupiah", "BRL only", func(p *IxPayment) { p.Currency = "IDR" }},
		{"Pix without a currency", "", func(p *IxPayment) { p.Currency = "" }},
		{"no currency", "Write the currency", func(p *IxPayment) { p.Currency, p.Methods = "", link }},
		{"not a currency", "three letters", func(p *IxPayment) { p.Currency, p.Methods = "Rupiah", link }},
		{"rupiah", "", func(p *IxPayment) { p.Currency, p.Methods = "idr", append([]IxMethod{account}, link...) }},
		{"an account beside Pix", "beside links and other accounts", func(p *IxPayment) { p.Methods = append(p.Methods, account) }},
		{"no bank", "which bank", func(p *IxPayment) {
			p.Currency, p.Methods = "IDR", []IxMethod{{Kind: IxPayAccount, Number: "1", Name: "x"}}
		}},
		{"not a Pix key", "isn't a Pix key", func(p *IxPayment) { p.Methods[0].Key = "loja" }},
		{"an ID", "letters, digits", func(p *IxPayment) { p.Ref = "order 1" }},
		{"no link", "link to pay at", func(p *IxPayment) { p.Methods[0] = IxMethod{} }},
		{"a request without its text", "button's text", func(p *IxPayment) { p.Kind, p.Items, p.Methods = IxPayRequest, nil, link }},
		{"a request without a total", "", func(p *IxPayment) { *p = IxPayment{Kind: IxPayRequest, Button: "Pay", Methods: link} }},
		{"an update of nothing", "ID of the order", func(p *IxPayment) { *p = IxPayment{Kind: IxPayUpdate, Status: "shipped"} }},
		{"an update that says nothing", "how the order is doing", func(p *IxPayment) { p.Kind = IxPayUpdate }},
		{"a reminder without a page", "page's link", func(p *IxPayment) { *p = IxPayment{Kind: IxPayReminder, Button: "Pay"} }},
		{"a Pix key", "", func(p *IxPayment) { *p = IxPayment{Kind: IxPayPix, Methods: p.Methods} }},
		{"a Pix key of nobody", "whose Pix key", func(p *IxPayment) { *p = IxPayment{Kind: IxPayPix} }},
	} {
		d := orderDraft()
		tc.change(&d.Payment)
		ps := d.Problems()
		if tc.want == "" && len(ps) > 0 || tc.want != "" && !slices.ContainsFunc(ps, func(p IxProblem) bool { return p.Blocking && strings.Contains(p.Text, tc.want) }) {
			t.Errorf("%s: %v, want %q", tc.name, ps, tc.want)
		}
	}
}

// In a flow, what's filled in as it's sent is taken as it is.
func TestPaymentValues(t *testing.T) {
	d := orderDraft()
	d.Payment.Items[0].Price, d.Payment.Items[0].Count, d.Payment.Ref, d.Payment.Discount = "{price}", "{count}", "order-{turn}", "100"
	d.Payment.Methods = []IxMethod{{Kind: IxPayLink, URL: "{page}"}}
	if ps := d.FlowProblems(); len(ps) > 0 {
		t.Errorf("in a flow: %v", ps)
	}
	if d.Ready() {
		t.Error("ready to send with its values open")
	}
	d.Payment.Items[1].Price = "five"
	if ps := d.FlowProblems(); len(ps) != 1 {
		t.Errorf("a price that's no amount: %v", ps)
	}
	filled := d.Map(func(s string) string {
		return strings.NewReplacer("{price}", "60", "{count}", "2", "{turn}", "7", "{page}", "https://example.com", "five", "5").Replace(s)
	})
	if ps := filled.Problems(); len(ps) > 0 || filled.Preview("x", time.Time{}).Payment.Total != "R$35.00" {
		t.Errorf("filled in: %v, %+v", ps, filled.Preview("x", time.Time{}).Payment)
	}
}

// TestPaymentOpenCurrency: a currency that's a {value} may be BRL, and one
// by any language's name is a value too.
func TestPaymentOpenCurrency(t *testing.T) {
	d := orderDraft()
	d.Payment.Currency, d.Payment.Items[0].Price = "{currency}", "{preço}"
	if ps := d.FlowProblems(); len(ps) > 0 {
		t.Errorf("in a flow: %v", ps)
	}
	for cur, want := range map[string]int{"BRL": 0, "USD": 1} {
		filled := d.Map(func(s string) string { return strings.NewReplacer("{currency}", cur, "{preço}", "5").Replace(s) })
		if ps := filled.Problems(); len(ps) != want {
			t.Errorf("in %s: %v", cur, ps)
		}
	}
}
