package model

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// A payment message asks for money, or says how an order is doing
// (https://baileys.wiki/messaging/payment-buttons). WhatsApp moves no money
// for it, and tells nobody whether it was paid: its button copies a code or
// a number, or opens a page. WhatsApp made most of it for Brazil.

// IxPayKind is which payment message it is.
type IxPayKind int

const (
	IxPayOrder    IxPayKind = iota // review_and_pay: an order, its total and ways to pay
	IxPayRequest                   // payment_request: a button for one way to pay
	IxPayPix                       // payment_info: a Pix key to copy
	IxPayUpdate                    // review_order: how an order sent before is doing
	IxPayReminder                  // payment_reminder: a button to a page, with a date
)

// IxPayKinds are the kinds in the order the builder offers them.
var IxPayKinds = []IxPayKind{IxPayOrder, IxPayRequest, IxPayPix, IxPayUpdate, IxPayReminder}

// Label is the kind's name in the builder.
func (k IxPayKind) Label() string {
	switch k {
	case IxPayRequest:
		return "Pay button"
	case IxPayPix:
		return "Pix key"
	case IxPayUpdate:
		return "Order update"
	case IxPayReminder:
		return "Reminder"
	}
	return "Order"
}

// NativeName is the native flow its button is sent as.
func (k IxPayKind) NativeName() string {
	switch k {
	case IxPayRequest:
		return "payment_request"
	case IxPayPix:
		return "payment_info"
	case IxPayUpdate:
		return "review_order" // phones can't show one named order_status
	case IxPayReminder:
		return "payment_reminder"
	}
	return "review_and_pay"
}

// IxPayment is a payment message. Which fields count depends on Kind.
// Amounts are as people type them (ParseAmount).
type IxPayment struct {
	Kind   IxPayKind
	Button string // IxPayRequest, IxPayReminder: its text
	// Ref is the order's ID, which its updates name. One is made for an
	// order without.
	Ref      string
	Currency string // like USD; BRL when it's empty and paid with Pix or a boleto
	// Items are what an order is for; Total is asked for without any.
	Items                   []IxItem
	Tax, Shipping, Discount string
	Total                   string // IxPayReminder: as it's shown
	// Methods are the ways to pay. All but an order have one.
	Methods []IxMethod
	Status  string // IxPayUpdate: one of IxStatuses
	Paid    string // IxPayUpdate: "", "pending", "captured" or "failed"
	// Title, Due and URL are a reminder's.
	Title, Due, URL string
}

// IxItem is something an order is for.
type IxItem struct {
	Name, Price string
	Count       string // how many, one when it's empty
}

// IxMethodKind is a way to pay.
type IxMethodKind int

const (
	IxPayLink    IxMethodKind = iota // a page
	IxPayAccount                     // a bank account's or a wallet's number
	IxPayPixKey
	IxPayPixCode // from a payment provider
	IxPayBoleto
)

// IxMethodKinds are the ways in the order the builder offers them.
var IxMethodKinds = []IxMethodKind{IxPayLink, IxPayAccount, IxPayPixKey, IxPayPixCode, IxPayBoleto}

// Label is the way's name in the builder.
func (k IxMethodKind) Label() string {
	return [...]string{"Link", "Account", "Pix key", "Pix code", "Boleto"}[k]
}

// brazilian reports whether the way takes only reais.
func (k IxMethodKind) brazilian() bool {
	return k == IxPayPixKey || k == IxPayPixCode || k == IxPayBoleto
}

// IxMethod is a way to pay. Which fields count depends on Kind.
type IxMethod struct {
	Kind IxMethodKind
	URL  string // a link's
	Code string // a Pix code, or a boleto's number
	// Key is a Pix key, and Name whose it is. A phone number starts with +55.
	Key, Name string
	// Account is one of IxAccounts, Number its number and NumberKind what kind
	// of number that is (one of IxNumbers, or any other), Bank where it is and
	// Name whose.
	Account, Number, NumberKind, Bank string
}

// IxNamed is a word WhatsApp knows, and how the builder says it.
type IxNamed struct{ Name, Label string }

// IxAccounts are the kinds of accounts.
var IxAccounts = []IxNamed{{"bank_account", "Bank"}, {"digital_wallet", "Wallet"}, {"mobile_money", "Mobile money"}, {"qr_code", "QR code"}}

// IxNumbers are the kinds of numbers an account may have that the builder
// offers.
var IxNumbers = []IxNamed{{"account_number", "Account number"}, {"phone_number", "Phone number"}, {"email", "Email"}, {"iban", "IBAN"},
	{"clabe", "CLABE"}, {"cbu", "CBU"}, {"cvu", "CVU"}, {"cci", "CCI"}, {"qris", "QRIS"}}

// IxStatuses are what an update says of an order.
var IxStatuses = []IxNamed{{"pending", "Pending"}, {"confirmed", "Confirmed"}, {"processing", "Processing"},
	{"preparing_to_ship", "Preparing to ship"}, {"partially_shipped", "Partially shipped"}, {"shipped", "Shipped"},
	{"out_for_delivery", "Out for delivery"}, {"delivered", "Delivered"}, {"completed", "Completed"}, {"delayed", "Delayed"},
	{"payment_requested", "Payment requested"}, {"canceled", "Canceled"}, {"failed", "Failed"}, {"refunded", "Refunded"}}

// IxPaid are what an update may say of an order's payment.
var IxPaid = []IxNamed{{"", "Say nothing"}, {"pending", "Not yet"}, {"captured", "Paid"}, {"failed", "Failed"}}

// IxLabel is how the builder says name, one of all: any other in words.
func IxLabel(all []IxNamed, name string) string {
	for _, n := range all {
		if n.Name == name {
			return n.Label
		}
	}
	s := []rune(strings.ReplaceAll(trimmed(name), "_", " "))
	if len(s) > 0 {
		s[0] = unicode.ToUpper(s[0])
	}
	return string(s)
}

// maxAmount is what an amount of money stays under, in hundredths: numbers
// beyond aren't whole in JavaScript.
const maxAmount = 1 << 53

// ParseAmount reads an amount as people write one, "49.90", "1.250,50" or
// "Rp 50.000", in hundredths. A point or comma with three digits after it
// divides thousands, and one with fewer the cents. ok is false for what may
// mean something else.
func ParseAmount(s string) (hundredths int64, ok bool) {
	s = strings.NewReplacer("\u00a0", " ", "\u202f", " ").Replace(trimmed(s))
	i := strings.IndexFunc(s, func(r rune) bool { return r >= '0' && r <= '9' })
	if i < 0 {
		return 0, false
	}
	letters := false
	for _, r := range s[:i] { // Rp. 50, R$ 50, US$50; not .50
		letters = letters || unicode.IsLetter(r)
		if !unicode.IsLetter(r) && !unicode.Is(unicode.Sc, r) && r != ' ' && (r != '.' || !letters) {
			return 0, false
		}
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s[i:], ",-"), ".-") // Rp 50.000,-
	whole, cents := s, ""
	if at := strings.LastIndexAny(s, ".,"); at >= 0 && len(s)-at-1 != 3 {
		if strings.Contains(s[:at], s[at:at+1]) {
			return 0, false
		}
		whole, cents = s[:at], s[at+1:]
		if len(cents) != 1 && len(cents) != 2 {
			return 0, false
		}
	}
	if groups := strings.FieldsFunc(whole, func(r rune) bool { return r == '.' || r == ',' || r == ' ' }); len(groups) > 1 {
		if strings.ContainsAny(whole, ".") && strings.ContainsAny(whole, ",") || len(groups[0]) > 3 || groups[0][0] == '0' {
			return 0, false
		}
		for _, g := range groups[1:] {
			if len(g) != 3 {
				return 0, false
			}
		}
		if len(strings.Join(groups, ".")) != len(whole) {
			return 0, false // two dividers beside each other
		}
		whole = strings.Join(groups, "")
	}
	for len(cents) < 2 {
		cents += "0"
	}
	n, err := strconv.ParseUint(whole+cents, 10, 64)
	return int64(n), err == nil && n < maxAmount
}

// FormatAmount is an amount in hundredths as a card shows it: R$49.90.
func FormatAmount(hundredths int64, currency string) string {
	whole := false
	mark := currency + " "
	switch currency {
	case "":
		mark = ""
	case "BRL":
		mark = "R$"
	case "USD", "MXN", "ARS":
		mark = "$"
	case "EUR":
		mark = "€"
	case "GBP":
		mark = "£"
	case "INR":
		mark = "₹"
	case "IDR":
		mark, whole = "Rp", true
	case "JPY", "KRW", "VND", "CLP", "COP", "PYG":
		whole = true
	}
	s := strconv.FormatInt(hundredths/100, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if c := hundredths % 100; c != 0 || !whole {
		s += "." + strconv.FormatInt(c/10, 10) + strconv.FormatInt(c%10, 10)
	}
	return mark + s
}

// Money is the currency an amount is in, "" while none is given.
func (p *IxPayment) Money() string {
	if c := strings.ToUpper(trimmed(p.Currency)); c != "" {
		return c
	}
	if slices.ContainsFunc(p.ways(), func(m IxMethod) bool { return m.Kind.brazilian() }) {
		return "BRL"
	}
	return ""
}

// ways are the methods that count.
func (p *IxPayment) ways() []IxMethod {
	if p.Kind != IxPayOrder && len(p.Methods) > 1 {
		return p.Methods[:1]
	}
	return p.Methods
}

// Way is the one way to pay of a request or a Pix key.
func (p *IxPayment) Way() IxMethod {
	var m IxMethod
	if len(p.Methods) > 0 {
		m = p.Methods[0]
	}
	if p.Kind == IxPayPix {
		m.Kind = IxPayPixKey
	}
	return m
}

// IxSum is an order worked out, in hundredths.
type IxSum struct {
	Items                                    []IxLine
	Subtotal, Tax, Shipping, Discount, Total int64
	// HasTax and the others say which were given.
	HasTax, HasShipping, HasDiscount bool
	// None is set for a request without an amount.
	None bool
}

// IxLine is an item worked out.
type IxLine struct {
	Name         string
	Price, Count int64
}

// Pieces are how many things an order has in all.
func (s *IxSum) Pieces() int64 {
	var n int64
	for _, l := range s.Items {
		n += l.Count
	}
	return n
}

// Sum works the payment out. The error is what's wrong with its amounts.
func (p *IxPayment) Sum() (IxSum, error) {
	var s IxSum
	amount := func(what, text string) (int64, error) {
		n, ok := ParseAmount(text)
		if !ok {
			return 0, errors.New("Write " + what + " as an amount, like 49.90.")
		}
		return n, nil
	}
	var err error
	if p.Kind != IxPayOrder || len(p.Items) == 0 {
		if trimmed(p.Total) == "" {
			if p.Kind != IxPayRequest {
				return s, errors.New("Add an item, or write the total.")
			}
			s.None = true
			return s, nil
		}
		s.Total, err = amount("the total", p.Total)
		return s, err
	}
	for i, it := range p.Items {
		n := itoaModel(i + 1)
		if trimmed(it.Name) == "" {
			return s, errors.New("Name item " + n + ".")
		}
		l := IxLine{Name: trimmed(it.Name), Count: 1}
		if l.Price, err = amount("item "+n+"'s price", it.Price); err != nil {
			return s, err
		}
		if c := trimmed(it.Count); c != "" {
			if l.Count, err = strconv.ParseInt(c, 10, 64); err != nil || l.Count < 1 {
				return s, errors.New("Write how many of item " + n + " as a whole number.")
			}
		}
		if l.Price > 0 && l.Count >= (maxAmount-s.Subtotal)/l.Price {
			return s, errors.New("The order adds up to too much.")
		}
		s.Items, s.Subtotal = append(s.Items, l), s.Subtotal+l.Price*l.Count
	}
	for _, x := range []struct {
		what, text string
		to         *int64
		has        *bool
	}{{"the tax", p.Tax, &s.Tax, &s.HasTax}, {"the shipping", p.Shipping, &s.Shipping, &s.HasShipping}, {"the discount", p.Discount, &s.Discount, &s.HasDiscount}} {
		if trimmed(x.text) == "" {
			continue
		}
		if *x.to, err = amount(x.what, x.text); err != nil {
			return s, err
		}
		*x.has = true
	}
	s.Total = s.Subtotal + s.Tax + s.Shipping - s.Discount
	switch {
	case s.Total < 0:
		return s, errors.New("The discount is larger than the order.")
	case s.Total >= maxAmount:
		return s, errors.New("The order adds up to too much.")
	}
	return s, nil
}

var (
	refRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]+$`)
	evpRe = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	ixVar = regexp.MustCompile(`\{[\p{L}\p{M}\p{Nd}_]+\}`)
)

// PixKey reads a Pix key: the key without its dividers, and its kind as
// WhatsApp names it, "" for something else.
func PixKey(s string) (key, kind string) {
	s = trimmed(s)
	digits := strings.NewReplacer(" ", "", "-", "", ".", "", "/", "", "(", "", ")", "").Replace(s)
	number := strings.TrimPrefix(digits, "+")
	whole := number != "" && strings.Trim(number, "0123456789") == ""
	switch {
	case evpRe.MatchString(s):
		return s, "EVP"
	case strings.Contains(s, "@"):
		return s, "EMAIL"
	case strings.HasPrefix(digits, "+") && whole && phoneLike(digits):
		return digits, "PHONE"
	case whole && len(digits) == 11:
		return digits, "CPF"
	case whole && len(digits) == 14:
		return digits, "CNPJ"
	}
	return s, ""
}

// PixKeyLabel is how a card names a kind of Pix key.
func PixKeyLabel(kind string) string {
	switch kind {
	case "EMAIL":
		return "Email"
	case "PHONE":
		return "Phone"
	case "EVP":
		return "Random key"
	}
	return kind
}

// PixCode is the Pix code (copia e cola) of a key: what a bank's app takes,
// with the amount in it unless total is negative. ref is up to 25 letters
// and digits, or "".
func PixCode(name, key string, total int64, ref string) (string, error) {
	owner := strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}
		return r
	}, norm.NFD.String(name))
	owner = trimmed(owner[:min(len(owner), 25)])
	if key = trimmed(key); key == "" || owner == "" {
		return "", errors.New("a Pix code needs a key and a name")
	}
	long := false
	field := func(id, v string) string {
		long = long || len(v) > 99
		n := strconv.Itoa(len(v))
		if len(n) < 2 {
			n = "0" + n
		}
		return id + n + v
	}
	amount := ""
	if total >= 0 {
		v := FormatAmount(total, "")
		v = strings.ReplaceAll(v, ",", "")
		long = long || len(v) > 13
		amount = field("54", v)
	}
	if ref == "" {
		ref = "***"
	}
	code := "000201" + field("26", field("00", "br.gov.bcb.pix")+field("01", key)) + "520400005303986" + amount +
		"5802BR" + field("59", owner) + "6001*" + field("62", field("05", ref)) + "6304"
	if long {
		return "", errors.New("it's too long for a Pix code")
	}
	crc := uint16(0xffff) // CRC-16/CCITT-FALSE
	for _, c := range []byte(code) {
		crc ^= uint16(c) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	h := strings.ToUpper(strconv.FormatUint(uint64(crc), 16))
	return code + strings.Repeat("0", 4-len(h)) + h, nil
}

// problems checks a payment. In a flow its {values} are filled in as it's
// sent, so what holds one is taken as it is.
func (p *IxPayment) problems(pl *problemList) {
	const f = "payment"
	bad := func(s string) { pl.add(f, s, true) }
	open := func(s string) bool { return pl.vars && ixVar.MatchString(s) }
	link := func(s string) bool { return webLink(s) || open(s) }
	if p.Kind == IxPayRequest || p.Kind == IxPayReminder {
		if trimmed(p.Button) == "" {
			bad("Write the button's text.")
		} else if tooLong(p.Button, IxMaxLabel) {
			pl.add(f, "The button's text is long; WhatsApp may cut it.", false)
		}
	}
	if ref := trimmed(p.Ref); (p.Kind == IxPayOrder || p.Kind == IxPayUpdate) && ref != "" && !refRe.MatchString(ref) && !open(ref) {
		bad("An order's ID has letters, digits, _, - and . only.")
	}
	switch p.Kind {
	case IxPayUpdate:
		if trimmed(p.Ref) == "" {
			bad("Write the ID of the order it's about.")
		}
		if trimmed(p.Status) == "" {
			bad("Choose how the order is doing.")
		}
		return
	case IxPayReminder:
		if !link(p.URL) {
			bad("Give the page's link, starting with https://.")
		}
		return
	}
	ways := p.ways()
	if p.Kind == IxPayPix {
		ways = []IxMethod{p.Way()}
	}
	if len(ways) == 0 {
		bad("Add a way to pay.")
	}
	accounts, others := false, false
	for _, m := range ways {
		accounts = accounts || m.Kind == IxPayAccount
		others = others || m.Kind.brazilian()
		switch m.Kind {
		case IxPayLink:
			if !link(m.URL) {
				bad("Give the link to pay at, starting with https://.")
			}
		case IxPayAccount:
			if trimmed(m.Number) == "" {
				bad("Write the account's number.")
			}
			if trimmed(m.Name) == "" {
				bad("Write whose account it is.")
			}
			if trimmed(m.Bank) == "" {
				bad("Write which bank or wallet it's at.")
			}
		case IxPayBoleto:
			if trimmed(m.Code) == "" {
				bad("Write the boleto's number.")
			}
		default:
			if m.Kind == IxPayPixCode && trimmed(m.Code) == "" {
				bad("Paste the Pix code.")
			}
			if trimmed(m.Name) == "" {
				bad("Write whose Pix key it is.")
			}
			if trimmed(m.Key) == "" {
				bad("Write the Pix key.")
			} else if _, kind := PixKey(m.Key); kind == "" && !open(m.Key) {
				bad("That isn't a Pix key: it's an email, a CPF, a CNPJ, a random key, or a phone number starting with +55.")
			}
		}
	}
	if p.Kind == IxPayPix {
		return
	}
	if accounts && others {
		bad("WhatsApp shows an account beside links and other accounts only.")
	}
	amounts := *p
	if pl.vars && p.open() {
		amounts = p.supposed()
	}
	sum, err := amounts.Sum()
	if err != nil {
		bad(err.Error())
		return
	}
	if cur := p.Money(); !sum.None {
		switch {
		case cur == "":
			bad("Write the currency, like USD or IDR.")
		case !currencyLike(cur) && !open(cur):
			bad("A currency is three letters, like USD or IDR.")
		case cur != "BRL" && others && !open(cur):
			bad("Pix and boletos take the currency BRL only.")
		}
	}
	if m := p.Way(); p.Kind == IxPayRequest && m.Kind == IxPayPixKey && !pl.vars {
		if key, kind := PixKey(m.Key); kind != "" && trimmed(m.Name) != "" {
			if _, err := PixCode(m.Name, key, sum.pix(), ""); err != nil {
				bad("The Pix key's name or total doesn't fit in a Pix code.")
			}
		}
	}
}

// amounts are where the payment's amounts are.
func (p *IxPayment) amounts() []*string {
	out := []*string{&p.Total, &p.Tax, &p.Shipping, &p.Discount}
	for i := range p.Items {
		out = append(out, &p.Items[i].Price, &p.Items[i].Count)
	}
	return out
}

// open reports whether an amount is only known once {values} are filled in.
func (p *IxPayment) open() bool {
	return slices.ContainsFunc(p.amounts(), func(s *string) bool { return ixVar.MatchString(*s) })
}

// supposed is the payment with a number for each {value} in its amounts, to
// check the others. Whether the discount fits isn't known.
func (p *IxPayment) supposed() IxPayment {
	c := *p
	c.Items = slices.Clone(p.Items)
	for _, s := range c.amounts() {
		if ixVar.MatchString(*s) {
			*s = "1"
		}
	}
	if _, ok := ParseAmount(c.Discount); ok {
		c.Discount = ""
	}
	return c
}

// pix is the total as PixCode takes it.
func (s *IxSum) pix() int64 {
	if s.None {
		return -1
	}
	return s.Total
}

func currencyLike(s string) bool {
	return len(s) == 3 && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}

// Copies is what a request's button copies, or opens when link is set.
func (p *IxPayment) Copies() (what string, link bool) {
	switch m := p.Way(); m.Kind {
	case IxPayLink:
		return trimmed(m.URL), true
	case IxPayAccount:
		return trimmed(m.Number), false
	case IxPayPixKey:
		key, _ := PixKey(m.Key)
		if p.Kind == IxPayPix {
			return key, false
		}
		s, err := p.Sum()
		if err != nil {
			return "", false
		}
		code, _ := PixCode(m.Name, key, s.pix(), "")
		return code, false
	default:
		return trimmed(m.Code), false
	}
}

// Payment is a payment message's card, over its text.
type Payment struct {
	Ref    string // an order's ID
	Title  string // what the order is for, or whose Pix key it is
	Detail string // "3 items", or the Pix key
	Total  string // R$49.90
	Pix    bool   // it's a Pix key
}

// OrderCard is an order's card: its items' names, how many things they are,
// and its total in hundredths.
func OrderCard(ref string, names []string, pieces, total int64, currency string) *Payment {
	o := &Payment{Ref: ref, Title: strings.Join(names, ", "), Total: FormatAmount(total, currency)}
	switch {
	case len(names) == 0:
	case pieces == 1:
		o.Detail = "1 item"
	default:
		o.Detail = strconv.FormatInt(pieces, 10) + " items"
	}
	return o
}

// PixCard is a Pix key's card.
func PixCard(name, key, kind string) *Payment {
	return &Payment{Title: name, Detail: strings.TrimPrefix(PixKeyLabel(kind)+": "+key, ": "), Pix: true}
}

// UpdateText is an order update's text, which WhatsApp starts with how the
// order is doing.
func UpdateText(status, body string) string {
	return strings.TrimSpace("Status: " + lowerASCII(IxLabel(IxStatuses, status)) + "\n" + body)
}

// preview gives m the card and the button the payment shows.
func (p *IxPayment) preview(m *Message) {
	switch p.Kind {
	case IxPayUpdate:
		if p.Status != "" {
			m.Text = UpdateText(p.Status, m.Text)
		}
		return
	case IxPayReminder:
		m.Buttons = []Button{{Kind: ButtonURL, Label: first(trimmed(p.Button), "Pay now"), Value: trimmed(p.URL)}}
		return
	case IxPayRequest:
		b := Button{Kind: ButtonCopy, Label: first(trimmed(p.Button), "Pay")}
		what, link := p.Copies()
		if b.Value = what; link {
			b.Kind = ButtonURL
		}
		m.Buttons = []Button{b}
		return
	case IxPayPix:
		w := p.Way()
		key, kind := PixKey(w.Key)
		m.Payment = PixCard(trimmed(w.Name), key, kind)
		m.Buttons = []Button{{Kind: ButtonCopy, Label: "Copy Pix key", Value: key}}
		return
	}
	s, _ := p.Sum() // what there is of it so far
	var names []string
	for _, l := range s.Items {
		names = append(names, l.Name)
	}
	m.Payment = OrderCard(trimmed(p.Ref), names, s.Pieces(), max(0, s.Total), p.Money())
	m.Buttons = []Button{{Kind: ButtonPhone, Label: "View order", Value: p.Kind.NativeName()}}
}

// mapText is the payment with f done to each text it shows or sends.
func (p IxPayment) mapText(f func(string) string) IxPayment {
	for _, s := range []*string{&p.Button, &p.Ref, &p.Currency, &p.Tax, &p.Shipping, &p.Discount, &p.Total, &p.Title, &p.Due, &p.URL} {
		*s = f(*s)
	}
	p.Items = slices.Clone(p.Items)
	for i, it := range p.Items {
		p.Items[i] = IxItem{Name: f(it.Name), Price: f(it.Price), Count: f(it.Count)}
	}
	p.Methods = slices.Clone(p.Methods)
	for i := range p.Methods {
		m := &p.Methods[i]
		for _, s := range []*string{&m.URL, &m.Code, &m.Key, &m.Name, &m.Number, &m.Bank} {
			*s = f(*s)
		}
	}
	return p
}
