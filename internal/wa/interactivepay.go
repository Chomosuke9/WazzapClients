package wa

import (
	"encoding/json"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The parameters of a payment's button, as Baileys writes them:
// https://baileys.wiki/messaging/payment-buttons. Amounts are in hundredths,
// whatever the currency.

type payAmount struct {
	Value  int64 `json:"value"`
	Offset int64 `json:"offset"`
}

func hundredths(n int64) payAmount { return payAmount{n, 100} }

func (a *payAmount) in100() int64 {
	if a == nil || a.Offset <= 0 {
		return 0
	}
	return a.Value * 100 / a.Offset
}

type payItem struct {
	ID       string    `json:"retailer_id"`
	Name     string    `json:"name"`
	Amount   payAmount `json:"amount"`
	Quantity int64     `json:"quantity"`
}

type payOrder struct {
	Status   string     `json:"status"`
	Items    []payItem  `json:"items"`
	Subtotal payAmount  `json:"subtotal"`
	Tax      *payAmount `json:"tax,omitempty"`
	Shipping *payAmount `json:"shipping,omitempty"`
	Discount *payAmount `json:"discount,omitempty"`
}

type payReview struct {
	Ref           string           `json:"reference_id"`
	Type          string           `json:"type"`
	PaymentType   string           `json:"payment_type,omitempty"`
	Configuration string           `json:"payment_configuration,omitempty"`
	Settings      []map[string]any `json:"payment_settings"`
	Currency      string           `json:"currency"`
	Total         payAmount        `json:"total_amount"`
	Order         *payOrder        `json:"order,omitempty"`
}

// orderRef makes an order's ID, as WhatsApp Web does.
func orderRef(now time.Time) string {
	n := strconv.Itoa(rand.IntN(10_000))
	id, _ := strconv.ParseUint(strconv.FormatInt(now.UnixMilli(), 10)+strings.Repeat("0", 4-len(n))+n, 10, 64)
	return strings.ToUpper(strconv.FormatUint(id, 36))
}

// paySetting is a way to pay as WhatsApp names it. total is what a Pix code
// made from a key asks for, negative for none.
func paySetting(m model.IxMethod, code bool, total int64) (map[string]any, error) {
	set := func(kind string, v any) (map[string]any, error) { return map[string]any{"type": kind, kind: v}, nil }
	t := strings.TrimSpace
	key, kind := model.PixKey(m.Key)
	pix := map[string]string{"merchant_name": t(m.Name), "key": key, "key_type": kind}
	switch m.Kind {
	case model.IxPayPixKey:
		if !code {
			return set("pix_static_code", pix)
		}
		c, err := model.PixCode(m.Name, key, total, "")
		if err != nil {
			return nil, err
		}
		pix["code"] = c
		return set("pix_dynamic_code", pix)
	case model.IxPayPixCode:
		pix["code"] = t(m.Code)
		return set("pix_dynamic_code", pix)
	case model.IxPayBoleto:
		return set("boleto", map[string]string{"digitable_line": t(m.Code)})
	case model.IxPayAccount:
		return set("payment_account", map[string]string{
			"account_type": first(t(m.Account), model.IxAccounts[0].Name), "identifier_type": first(t(m.NumberKind), model.IxNumbers[0].Name),
			"identifier_value": t(m.Number), "institution_name": t(m.Bank), "beneficiary_name": t(m.Name)})
	}
	return set("payment_link", map[string]string{"uri": t(m.URL)})
}

// payParams is a payment button's buttonParamsJson.
func payParams(p *model.IxPayment, now time.Time) (string, error) {
	t := strings.TrimSpace
	var v any
	switch p.Kind {
	case model.IxPayPix:
		s, err := paySetting(p.Way(), false, -1)
		if err != nil {
			return "", err
		}
		none := hundredths(0)
		v = payReview{Ref: orderRef(now), Type: "physical-goods", Configuration: "merchant_categorization_code", Settings: []map[string]any{s},
			Currency: "BRL", Total: none, Order: &payOrder{Status: "pending", Items: []payItem{{ID: orderRef(now), Amount: none}}, Subtotal: none}}
	case model.IxPayUpdate:
		type paid struct {
			Status string `json:"status"`
			Time   int64  `json:"timestamp"`
		}
		u := struct {
			Ref   string            `json:"reference_id"`
			Order map[string]string `json:"order"`
			Paid  *paid             `json:"payment,omitempty"`
		}{Ref: t(p.Ref), Order: map[string]string{"status": p.Status}}
		if p.Paid != "" {
			u.Paid = &paid{p.Paid, now.Unix()}
		}
		v = u
	case model.IxPayReminder:
		m := map[string]any{"url": t(p.URL), "pay_now_button_text": t(p.Button), "is_overdue": false}
		for k, s := range map[string]string{"title": p.Title, "amount_due": p.Total, "due_date": p.Due} {
			if s = t(s); s != "" {
				m[k] = s
			}
		}
		v = m
	case model.IxPayRequest:
		sum, err := p.Sum()
		if err != nil {
			return "", err
		}
		total := sum.Total
		if sum.None {
			total = -1
		}
		s, err := paySetting(p.Way(), true, total)
		if err != nil {
			return "", err
		}
		m := map[string]any{"display_text": t(p.Button), "payment_setting": s}
		if !sum.None {
			m["total_amount"], m["currency"] = hundredths(total), p.Money()
		}
		v = m
	default:
		sum, err := p.Sum()
		if err != nil {
			return "", err
		}
		r := payReview{Ref: first(t(p.Ref), orderRef(now)), Type: "physical-goods", Configuration: "merchant_categorization_code",
			Currency: p.Money(), Total: hundredths(sum.Total)}
		for _, m := range p.Methods {
			s, err := paySetting(m, false, -1)
			if err != nil {
				return "", err
			}
			if m.Kind == model.IxPayAccount {
				r.PaymentType, r.Configuration = "upr", ""
			}
			r.Settings = append(r.Settings, s)
		}
		if len(sum.Items) > 0 {
			o := &payOrder{Status: "pending", Subtotal: hundredths(sum.Subtotal)}
			for _, l := range sum.Items {
				o.Items = append(o.Items, payItem{ID: orderRef(now), Name: l.Name, Amount: hundredths(l.Price), Quantity: l.Count})
			}
			some := func(n int64, has bool) *payAmount {
				if !has {
					return nil
				}
				a := hundredths(n)
				return &a
			}
			o.Tax, o.Shipping, o.Discount = some(sum.Tax, sum.HasTax), some(sum.Shipping, sum.HasShipping), some(sum.Discount, sum.HasDiscount)
			r.Order = o
		}
		v = r
	}
	b, err := json.Marshal(v)
	return string(b), err
}

// payment is what a payment's button shows.
type payment struct {
	card   *model.Payment // over the message's text
	button model.Button   // none without a Label
	status string         // an order update's, which its text starts with
}

// readPayment reads a payment's button. ok is false for any other.
func readPayment(name, params string) (p payment, ok bool) {
	switch name {
	case "review_and_pay", "payment_info":
		var v struct {
			Ref      string     `json:"reference_id"`
			Currency string     `json:"currency"`
			Total    *payAmount `json:"total_amount"`
			Order    *struct {
				Items []struct {
					Name     string  `json:"name"`
					Quantity float64 `json:"quantity"`
				} `json:"items"`
			} `json:"order"`
			Settings []struct {
				Pix *struct {
					Name string `json:"merchant_name"`
					Key  string `json:"key"`
					Kind string `json:"key_type"`
				} `json:"pix_static_code"`
			} `json:"payment_settings"`
		}
		if json.Unmarshal([]byte(params), &v) != nil {
			return p, false
		}
		if name == "payment_info" {
			if len(v.Settings) == 0 || v.Settings[0].Pix == nil || v.Settings[0].Pix.Key == "" {
				return p, false
			}
			x := v.Settings[0].Pix
			p.card = model.PixCard(x.Name, x.Key, x.Kind)
			p.button = model.Button{Kind: model.ButtonCopy, Label: "Copy Pix key", Value: x.Key}
			return p, true
		}
		if v.Total == nil {
			return p, false
		}
		var names []string
		var pieces int64
		if v.Order != nil {
			for _, it := range v.Order.Items {
				names, pieces = append(names, it.Name), pieces+int64(it.Quantity)
			}
		}
		p.card = model.OrderCard(v.Ref, names, pieces, v.Total.in100(), v.Currency)
		p.button = model.Button{Kind: model.ButtonPhone, Label: "View order", Value: name}
		return p, true
	case "review_order", "order_status":
		var v struct {
			Order struct {
				Status string `json:"status"`
			} `json:"order"`
		}
		if json.Unmarshal([]byte(params), &v) != nil || v.Order.Status == "" {
			return p, false
		}
		p.status = v.Order.Status
		return p, true
	case "payment_reminder":
		var v struct {
			URL  string `json:"url"`
			Text string `json:"pay_now_button_text"`
		}
		if json.Unmarshal([]byte(params), &v) != nil || v.URL == "" {
			return p, false
		}
		p.button = model.Button{Kind: model.ButtonURL, Label: first(v.Text, "Pay now"), Value: v.URL}
		return p, true
	case "payment_request":
		var v struct {
			Text    string `json:"display_text"`
			Setting struct {
				Link struct {
					URI string `json:"uri"`
				} `json:"payment_link"`
				Boleto struct {
					Line string `json:"digitable_line"`
				} `json:"boleto"`
				Pix struct {
					Code string `json:"code"`
				} `json:"pix_dynamic_code"`
				Account struct {
					Number string `json:"identifier_value"`
				} `json:"payment_account"`
			} `json:"payment_setting"`
		}
		if json.Unmarshal([]byte(params), &v) != nil {
			return p, false
		}
		s := v.Setting
		p.button = model.Button{Kind: model.ButtonCopy, Label: first(v.Text, "Pay"), Value: first(s.Pix.Code, first(s.Boleto.Line, s.Account.Number))}
		if s.Link.URI != "" {
			p.button.Kind, p.button.Value = model.ButtonURL, s.Link.URI
		}
		return p, p.button.Value != ""
	}
	return p, false
}
