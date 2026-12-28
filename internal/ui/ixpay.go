package ui

import (
	"slices"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The Interactive message builder's Payment type: an order with ways to
// pay, a button for one way, a Pix key, how an order is doing, or a
// reminder. Its card in the chat is in paycard.go.

// ixPayState is a payment being written.
type ixPayState struct {
	kind                                          model.IxPayKind
	button, ref, currency, total, title, due, url widget.Editor
	tax, shipping, discount                       widget.Editor
	items                                         []*ixItemState
	methods                                       []*ixMethodState // the first is the only one but for an order's
	status, paid                                  string
}

type ixItemState struct{ name, price, count widget.Editor }

type ixMethodState struct {
	kind                               model.IxMethodKind
	url, code, key, name, number, bank widget.Editor
	account, numberKind                string
}

func newIxItem() *ixItemState {
	s := &ixItemState{}
	oneLine(&s.name, &s.price, &s.count)
	return s
}

func newIxMethod(k model.IxMethodKind) *ixMethodState {
	s := &ixMethodState{kind: k, account: model.IxAccounts[0].Name, numberKind: model.IxNumbers[0].Name}
	oneLine(&s.url, &s.code, &s.key, &s.name, &s.number, &s.bank)
	return s
}

// init makes an order without anything in it.
func (s *ixPayState) init() {
	oneLine(&s.button, &s.ref, &s.currency, &s.total, &s.title, &s.due, &s.url, &s.tax, &s.shipping, &s.discount)
	s.methods = []*ixMethodState{newIxMethod(model.IxPayLink)}
}

// load fills the payment's part of the builder.
func (s *ixPayState) load(p *model.IxPayment) {
	for ed, v := range map[*widget.Editor]string{&s.button: p.Button, &s.ref: p.Ref, &s.currency: p.Currency, &s.total: p.Total, &s.title: p.Title,
		&s.due: p.Due, &s.url: p.URL, &s.tax: p.Tax, &s.shipping: p.Shipping, &s.discount: p.Discount} {
		ed.SetText(v)
	}
	s.kind, s.status, s.paid, s.items = p.Kind, p.Status, p.Paid, nil
	for _, it := range p.Items {
		n := newIxItem()
		n.name.SetText(it.Name)
		n.price.SetText(it.Price)
		n.count.SetText(it.Count)
		s.items = append(s.items, n)
	}
	if len(p.Methods) > 0 {
		s.methods = nil
	}
	for _, m := range p.Methods {
		n := newIxMethod(m.Kind)
		for ed, v := range map[*widget.Editor]string{&n.url: m.URL, &n.code: m.Code, &n.key: m.Key, &n.name: m.Name, &n.number: m.Number, &n.bank: m.Bank} {
			ed.SetText(v)
		}
		if m.Kind == model.IxPayAccount {
			n.account, n.numberKind = m.Account, m.NumberKind
		}
		s.methods = append(s.methods, n)
	}
}

// draft is the payment the builder holds: what its kind has.
func (s *ixPayState) draft() model.IxPayment {
	p := model.IxPayment{Kind: s.kind}
	method := func(m *ixMethodState, k model.IxMethodKind) model.IxMethod {
		d := model.IxMethod{Kind: k}
		switch k {
		case model.IxPayLink:
			d.URL = m.url.Text()
		case model.IxPayAccount:
			d.Account, d.Number, d.NumberKind = m.account, m.number.Text(), m.numberKind
			d.Bank, d.Name = m.bank.Text(), m.name.Text()
		case model.IxPayBoleto:
			d.Code = m.code.Text()
		default:
			d.Key, d.Name = m.key.Text(), m.name.Text()
			if k == model.IxPayPixCode {
				d.Code = m.code.Text()
			}
		}
		return d
	}
	switch s.kind {
	case model.IxPayOrder:
		p.Ref, p.Currency = s.ref.Text(), s.currency.Text()
		for _, it := range s.items {
			p.Items = append(p.Items, model.IxItem{Name: it.name.Text(), Price: it.price.Text(), Count: it.count.Text()})
		}
		if len(s.items) == 0 {
			p.Total = s.total.Text()
		} else {
			p.Tax, p.Shipping, p.Discount = s.tax.Text(), s.shipping.Text(), s.discount.Text()
		}
		for _, m := range s.methods {
			p.Methods = append(p.Methods, method(m, m.kind))
		}
	case model.IxPayRequest:
		p.Button, p.Total, p.Currency = s.button.Text(), s.total.Text(), s.currency.Text()
		p.Methods = []model.IxMethod{method(s.methods[0], s.methods[0].kind)}
	case model.IxPayPix:
		p.Methods = []model.IxMethod{method(s.methods[0], model.IxPayPixKey)}
	case model.IxPayUpdate:
		p.Ref, p.Status, p.Paid = s.ref.Text(), s.status, s.paid
	case model.IxPayReminder:
		p.Button, p.URL, p.Title, p.Total, p.Due = s.button.Text(), s.url.Text(), s.title.Text(), s.total.Text(), s.due.Text()
	}
	return p
}

// ixPayClicks handles the payment's own controls.
func (u *UI) ixPayClicks(gtx C, ix *ixState) {
	if ix.typ != model.IxTypePayment {
		return
	}
	s := &ix.pay
	for i, k := range model.IxPayKinds {
		if u.btn("ix:pk:"+itoa(i)).Clicked(gtx) && s.kind != k {
			s.kind = k
			ix.side.Position = layout.Position{}
		}
	}
	for i, st := range model.IxStatuses {
		if u.btn("ix:st:" + itoa(i)).Clicked(gtx) {
			s.status = st.Name
		}
	}
	for i, st := range model.IxPaid {
		if u.btn("ix:pd:" + itoa(i)).Clicked(gtx) {
			s.paid = st.Name
		}
	}
	if u.btn("ix:additem").Clicked(gtx) {
		s.items = append(s.items, newIxItem())
		u.requestFocus(&s.items[len(s.items)-1].name)
	}
	for i := 0; i < len(s.items); i++ {
		if u.btn("ix:it:" + itoa(i) + ":del").Clicked(gtx) {
			s.items = slices.Delete(s.items, i, i+1)
			i--
		}
	}
	if u.btn("ix:addway").Clicked(gtx) {
		s.methods = append(s.methods, newIxMethod(model.IxPayLink))
		u.requestFocus(&s.methods[len(s.methods)-1].url)
	}
	for i := 0; i < len(s.methods); i++ {
		m := s.methods[i]
		key := "ix:w:" + itoa(i) + ":"
		for j, k := range model.IxMethodKinds {
			if u.btn(key + "k:" + itoa(j)).Clicked(gtx) {
				m.kind = k
			}
		}
		for j, a := range model.IxAccounts {
			if u.btn(key + "a:" + itoa(j)).Clicked(gtx) {
				m.account = a.Name
			}
		}
		for j, n := range model.IxNumbers {
			if u.btn(key + "n:" + itoa(j)).Clicked(gtx) {
				m.numberKind = n.Name
			}
		}
		if u.btn(key+"del").Clicked(gtx) && len(s.methods) > 1 {
			s.methods = slices.Delete(s.methods, i, i+1)
			i--
		}
	}
}

// ixPayAbout says what each kind of payment does.
func ixPayAbout(k model.IxPayKind) string {
	switch k {
	case model.IxPayRequest:
		return "A button that opens a page to pay at, or copies a number or a code."
	case model.IxPayPix:
		return "A card with your Pix key, and a button that copies it. For Brazil."
	case model.IxPayUpdate:
		return "How an order you sent before is doing."
	case model.IxPayReminder:
		return "A message with a button to the page to pay at."
	}
	return "What someone ordered, its total, and the ways to pay."
}

// ixNamed are the pills of all, and which of them is name: one of its own
// when the builder doesn't offer it.
func ixNamed(all []model.IxNamed, name string) (labels []string, on int) {
	on = -1
	for i, n := range all {
		labels = append(labels, n.Label)
		if n.Name == name {
			on = i
		}
	}
	if on < 0 && name != "" {
		labels, on = append(labels, model.IxLabel(all, name)), len(labels)
	}
	return labels, on
}

// ixPayRows are the form's rows for a payment, under its body.
func (u *UI) ixPayRows(ix *ixState, problems []model.IxProblem, heading func(s, aside string) layout.Widget) []layout.Widget {
	p, s := u.pal, &ix.pay
	field := func(ed *widget.Editor, hint string) layout.Widget {
		return func(gtx C) D { return u.pollField(gtx, ed, hint) }
	}
	// pair and more are fields beside each other.
	pair := func(a *widget.Editor, ah string, b *widget.Editor, bh string) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, a, ah, false) }),
					layout.Rigid(layout.Spacer{Width: 12}.Layout),
					layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, b, bh, false) }))
			})
		}
	}
	pills := func(prefix string, all []model.IxNamed, name string) layout.Widget {
		labels, on := ixNamed(all, name)
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 4, Bottom: 4}.Layout(gtx, func(gtx C) D { return u.ixPills(gtx, prefix, labels, on) })
		}
	}
	const currency = "Currency, like USD or IDR"
	var rows []layout.Widget
	switch s.kind {
	case model.IxPayOrder:
		rows = append(rows, heading("Order", ""))
		for i, it := range s.items {
			rows = append(rows, func(gtx C) D {
				return layout.Inset{Left: 24, Right: 20}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(5, func(gtx C) D { return u.pollLine(gtx, &it.name, "Item "+itoa(i+1), false) }),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(3, func(gtx C) D { return u.pollLine(gtx, &it.price, "Price, like 49.90", false) }),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(2, func(gtx C) D { return u.pollLine(gtx, &it.count, "How many", false) }),
						layout.Rigid(func(gtx C) D { return u.ixTakeOut(gtx, "ix:it:"+itoa(i)+":del", true) }))
				})
			})
		}
		add := "Add item"
		if len(s.items) == 0 {
			add = "Add what it's for"
			rows = append(rows, field(&s.total, "Total, like 49.90"))
		}
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D { return u.ixLink(gtx, "ix:additem", add) })
		})
		if len(s.items) > 0 {
			rows = append(rows, func(gtx C) D {
				return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
					// Named above: an amount alone doesn't say which it is.
					gap := layout.Rigid(layout.Spacer{Width: 12}.Layout)
					amount := func(name string, ed *widget.Editor) layout.FlexChild {
						return layout.Flexed(1, func(gtx C) D {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(u.label(12.5, name, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
								layout.Rigid(func(gtx C) D { return u.pollLine(gtx, ed, "Optional", false) }))
						})
					}
					return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
						return layout.Flex{}.Layout(gtx, amount("Shipping", &s.shipping), gap, amount("Tax", &s.tax), gap, amount("Discount", &s.discount))
					})
				})
			})
		}
		rows = append(rows, pair(&s.currency, currency, &s.ref, "Order's ID (optional)"))
		rows = append(rows, heading("Ways to pay", ""))
		for i := range s.methods {
			rows = append(rows, func(gtx C) D { return u.ixMethodCard(gtx, s, i) })
		}
		rows = append(rows, func(gtx C) D { return u.formRow(gtx, "ix:addway", "Add way to pay", iconW(icAdd, 24, p.Green)) })
	case model.IxPayRequest:
		rows = append(rows, heading("Button", ""), field(&s.button, "Button text, like Pay now"),
			pair(&s.total, "Total (optional)", &s.currency, currency), heading("What it opens or copies", ""),
			func(gtx C) D { return u.ixMethodCard(gtx, s, 0) })
	case model.IxPayPix:
		m := s.methods[0]
		rows = append(rows, heading("Pix key", ""), field(&m.name, "Whose key it is"), field(&m.key, "Email, CPF, CNPJ, random key, or +55 phone number"))
	case model.IxPayUpdate:
		rows = append(rows, heading("Order", ""), field(&s.ref, "The ID of the order it's about"),
			heading("How it's doing", ""), pills("ix:st:", model.IxStatuses, s.status),
			heading("Its payment", "optional"), pills("ix:pd:", model.IxPaid, s.paid))
	case model.IxPayReminder:
		rows = append(rows, heading("Button", ""), pair(&s.button, "Button text, like Pay now", &s.url, "https://…"),
			heading("What's due", "optional"), field(&s.title, "What it's for, like Invoice 1042"),
			pair(&s.total, "Amount, like $49.90", &s.due, "Date, like 15 January"))
	}
	for _, pr := range problems {
		if pr.Field == "payment" {
			rows = append(rows, func(gtx C) D {
				return layout.Inset{Left: 24, Right: 24, Top: 6}.Layout(gtx, u.ixProblem(pr))
			})
			break
		}
	}
	return append(rows, layout.Spacer{Height: 16}.Layout)
}

// ixMethodCard is one way to pay.
func (u *UI) ixMethodCard(gtx C, s *ixPayState, i int) D {
	p := u.pal
	m := s.methods[i]
	key := "ix:w:" + itoa(i) + ":"
	kinds := make([]string, len(model.IxMethodKinds))
	for j, k := range model.IxMethodKinds {
		kinds[j] = k.Label()
	}
	line := func(ed *widget.Editor, hint string) layout.Widget {
		return func(gtx C) D { return u.pollLine(gtx, ed, hint, false) }
	}
	pair := func(a, b layout.Widget) layout.Widget {
		return func(gtx C) D {
			return layout.Flex{}.Layout(gtx, layout.Flexed(1, a), layout.Rigid(layout.Spacer{Width: 12}.Layout), layout.Flexed(1, b))
		}
	}
	pills := func(prefix string, all []model.IxNamed, name string) layout.Widget {
		labels, on := ixNamed(all, name)
		return func(gtx C) D {
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
				return u.ixPillsBy(gtx, func(j int) string { return prefix + itoa(j) }, labels, on, 12)
			})
		}
	}
	parts := []layout.Widget{func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if s.kind != model.IxPayOrder {
					return D{}
				}
				return layout.Inset{Right: 10}.Layout(gtx, u.label(13, itoa(i+1), p.TextSecondary, labelOpts{weight: font.Medium}).Layout)
			}),
			layout.Flexed(1, func(gtx C) D { return u.ixPills(gtx, key+"k:", kinds, slices.Index(model.IxMethodKinds, m.kind)) }),
			layout.Rigid(func(gtx C) D {
				if s.kind != model.IxPayOrder || len(s.methods) < 2 {
					return D{}
				}
				return u.iconButton(gtx, u.btn(key+"del"), icDelete, 30, 20, p.Danger)
			}))
	}}
	switch m.kind {
	case model.IxPayLink:
		parts = append(parts, line(&m.url, "https://…"))
	case model.IxPayAccount:
		parts = append(parts, pair(line(&m.bank, "Bank or wallet, like BCA"), line(&m.name, "Whose account it is")), line(&m.number, "Its number"),
			pills(key+"a:", model.IxAccounts, m.account), pills(key+"n:", model.IxNumbers, m.numberKind))
	case model.IxPayBoleto:
		parts = append(parts, line(&m.code, "Boleto's number (linha digitável)"))
	default:
		parts = append(parts, pair(line(&m.name, "Whose key it is"), line(&m.key, "Pix key")))
		if m.kind == model.IxPayPixCode {
			parts = append(parts, line(&m.code, "Pix code from your payment provider, 000201…"))
		}
	}
	return u.ixCard(gtx, parts)
}
