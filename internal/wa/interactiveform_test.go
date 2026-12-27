package wa

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// sameJSON compares JSON, whatever order its fields are in.
func sameJSON(t *testing.T, name, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("%s: %v in %s", name, err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("%s: the test's own: %v", name, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s:\n%s\nwant\n%s", name, got, want)
	}
}

func testForm() model.IxForm {
	opts := func(titles ...string) []model.IxOption {
		var out []model.IxOption
		for _, s := range titles {
			out = append(out, model.IxOption{Title: s})
		}
		return out
	}
	f := model.IxForm{Button: "Order", Steps: []model.IxStep{
		{Kind: model.IxStepPills, ID: "form", Label: "What would you like?", Options: opts("Shirt", "Mug")},
		{ID: "extras", Label: "Extras", Multiple: true, Custom: true, Options: opts("Gift box", "Card"), Button: "Next"},
		{Kind: model.IxStepText, Label: "Address", Fields: []model.IxField{{ID: "step_3", Label: "Street", Required: true}, {Label: "City", Default: "Springfield"}}},
	}}
	f.Steps[0].Options[0].Follow = []model.IxStep{{ID: "size", Label: "Which size?", Options: opts("S", "M")}}
	f.Steps[1].Options[0].Default = true
	f.Steps[0].Options[0].Follow[0].Options[1].Default = true
	return f
}

// The form is laid out as Baileys' buildFormMessage does.
func TestFormJSON(t *testing.T) {
	sameJSON(t, "form", formJSON(testForm()), `{"version":"2","payload":{"type":"a2ui_form","data":{"root":"form_","components":[
		{"id":"form_","component":"form","children":["form","extras","step_3_"]},
		{"id":"form","component":"CompositePillWithChoicePicker","variant":"mutuallyExclusive","label":"What would you like?","allow_custom_answer":false,"options":[
			{"id":"shirt","title":"Shirt","children":[{"id":"size","component":"ChoicePicker","variant":"mutuallyExclusive","label":"Which size?",
				"allow_custom_answer":false,"options":[{"id":"s","title":"S"},{"id":"m","title":"M"}],"default_id":"m"}]},
			{"id":"mug","title":"Mug"}]},
		{"id":"extras","component":"ChoicePicker","variant":"multipleSelection","label":"Extras","allow_custom_answer":true,"options":[
			{"id":"gift_box","title":"Gift box"},{"id":"card","title":"Card"}],"default_id":["gift_box"],"button":"Next"},
		{"id":"step_3_","component":"InputFields","label":"Address","fields":[
			{"id":"step_3","label":"Street","type":"text","required":true},{"id":"city","label":"City","type":"text","required":false,"default":"Springfield"}]}
	]}}}`)
	f := testForm()
	if got, want := formQuestions(formJSON(f)), f.Questions(); !reflect.DeepEqual(got, want) {
		t.Errorf("read back as %+v, want %+v", got, want)
	}
}

// An answer says what was asked, from either shape phones and Web send, with
// the form it answers or without.
func TestFormReply(t *testing.T) {
	asked, err := buildInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "Order here", Form: testForm()}, time.Unix(100, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	const answers = `{"form":"shirt","size":"m","extras":["gift_box","no ribbon"],"step_3":"Jl. Merdeka 1","odd":1}`
	wrapped, _ := json.Marshal(map[string]string{"response": answers})
	reply := func(params string, quoted *waE2E.Message) *waE2E.Message {
		return &waE2E.Message{InteractiveResponseMessage: &waE2E.InteractiveResponseMessage{
			Body:        &waE2E.InteractiveResponseMessage_Body{Text: proto.String("Sent")},
			ContextInfo: &waE2E.ContextInfo{QuotedMessage: quoted},
			InteractiveResponseMessage: &waE2E.InteractiveResponseMessage_NativeFlowResponseMessage_{
				NativeFlowResponseMessage: &waE2E.InteractiveResponseMessage_NativeFlowResponseMessage{Name: proto.String("form_message"), ParamsJSON: proto.String(params)}},
		}}
	}
	for name, params := range map[string]string{"Web": answers, "a phone": string(wrapped)} {
		if got := describe(reply(params, asked)).text; got != "*What would you like?*\nShirt\n*Which size?*\nM\n*Extras*\nGift box, no ribbon\n*Street*\nJl. Merdeka 1" {
			t.Errorf("%s: %q", name, got)
		}
		if got := describe(reply(params, nil)).text; got != "*Extras*\ngift_box, no ribbon\n*Form*\nshirt\n*Size*\nm\n*Step 3*\nJl. Merdeka 1" {
			t.Errorf("%s, without the form: %q", name, got)
		}
	}
	// WhatsApp Web's, which quotes nothing but says it all in its body.
	web := reply(`{"dish":["2nd","option_1"],"who":"Sari"}`, nil)
	web.InteractiveResponseMessage.ContextInfo = nil
	for body, want := range map[string]string{
		"Which dish?\n*2nd, Option 1*\n\nWho?\n*Sari*": "*Which dish?*\n2nd, Option 1\n*Who?*\nSari",
		"Which dish?\n*2nd*\n\nand more":               "*Dish*\n2nd, option_1\n*Who*\nSari",
	} {
		web.InteractiveResponseMessage.Body.Text = proto.String(body)
		if got := describe(web).text; got != want {
			t.Errorf("the body %q: %q", body, got)
		}
	}
	if got := describe(reply(`{}`, asked)).text; got != "Sent" {
		t.Errorf("nothing answered: %q", got)
	}
}

// What each payment sends is what Baileys' buildPaymentButton makes.
func TestPayParams(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	params := func(p model.IxPayment) string {
		t.Helper()
		s, err := payParams(&p, now)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// The IDs made for items and orders differ each time.
	fixed := func(s string) string {
		var v map[string]any
		_ = json.Unmarshal([]byte(s), &v)
		made := func(m map[string]any, k string) {
			if id, _ := m[k].(string); len(id) == 11 && strings.ToUpper(id) == id {
				m[k] = "made"
			}
		}
		made(v, "reference_id")
		if o, ok := v["order"].(map[string]any); ok {
			items, _ := o["items"].([]any)
			for _, it := range items {
				made(it.(map[string]any), "retailer_id")
			}
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	order := testOrder()
	order.Methods = append(order.Methods, model.IxMethod{Kind: model.IxPayLink, URL: "https://example.com/pay"}, model.IxMethod{Kind: model.IxPayBoleto, Code: "3419"})
	sameJSON(t, "order", fixed(params(order)), `{"reference_id":"ORDER-1042","type":"physical-goods","payment_configuration":"merchant_categorization_code",
		"payment_settings":[{"type":"pix_static_code","pix_static_code":{"merchant_name":"Loja Azul","key":"pix@example.com","key_type":"EMAIL"}},
			{"type":"payment_link","payment_link":{"uri":"https://example.com/pay"}},{"type":"boleto","boleto":{"digitable_line":"3419"}}],
		"currency":"BRL","total_amount":{"value":4990,"offset":100},"order":{"status":"pending","items":[
			{"retailer_id":"made","name":"Blue mug","amount":{"value":2000,"offset":100},"quantity":2},
			{"retailer_id":"made","name":"Gift box","amount":{"value":500,"offset":100},"quantity":1}],
		"subtotal":{"value":4500,"offset":100},"shipping":{"value":1000,"offset":100},"discount":{"value":510,"offset":100}}}`)

	bank := model.IxMethod{Kind: model.IxPayAccount, Number: "0321", Name: "Toko Rey", Bank: "BCA"}
	sameJSON(t, "total", fixed(params(model.IxPayment{Currency: "idr", Total: "50.000", Methods: []model.IxMethod{bank}})),
		`{"reference_id":"made","type":"physical-goods","payment_type":"upr","payment_settings":[{"type":"payment_account","payment_account":{
			"account_type":"bank_account","identifier_type":"account_number","identifier_value":"0321","institution_name":"BCA","beneficiary_name":"Toko Rey"}}],
		"currency":"IDR","total_amount":{"value":5000000,"offset":100}}`)

	sameJSON(t, "Pix key", fixed(params(model.IxPayment{Kind: model.IxPayPix, Methods: []model.IxMethod{{Name: "Loja Azul", Key: "+5511999999999"}}})),
		`{"reference_id":"made","type":"physical-goods","payment_configuration":"merchant_categorization_code",
		"payment_settings":[{"type":"pix_static_code","pix_static_code":{"merchant_name":"Loja Azul","key":"+5511999999999","key_type":"PHONE"}}],
		"currency":"BRL","total_amount":{"value":0,"offset":100},"order":{"status":"pending","items":[
			{"retailer_id":"made","name":"","amount":{"value":0,"offset":100},"quantity":0}],"subtotal":{"value":0,"offset":100}}}`)

	code, _ := model.PixCode("Loja", "pix@example.com", 4990, "")
	sameJSON(t, "request", params(model.IxPayment{Kind: model.IxPayRequest, Button: "Copy Pix code", Total: "49.90",
		Methods: []model.IxMethod{{Kind: model.IxPayPixKey, Name: "Loja", Key: "pix@example.com"}}}),
		`{"display_text":"Copy Pix code","payment_setting":{"type":"pix_dynamic_code","pix_dynamic_code":{"code":"`+code+`","merchant_name":"Loja",
		"key":"pix@example.com","key_type":"EMAIL"}},"total_amount":{"value":4990,"offset":100},"currency":"BRL"}`)
	sameJSON(t, "request without a total", params(model.IxPayment{Kind: model.IxPayRequest, Button: "Pay now", Methods: []model.IxMethod{{URL: "https://example.com"}}}),
		`{"display_text":"Pay now","payment_setting":{"type":"payment_link","payment_link":{"uri":"https://example.com"}}}`)

	sameJSON(t, "update", params(model.IxPayment{Kind: model.IxPayUpdate, Ref: "A", Status: "shipped", Paid: "captured"}),
		`{"reference_id":"A","order":{"status":"shipped"},"payment":{"status":"captured","timestamp":1800000000}}`)
	sameJSON(t, "reminder", params(model.IxPayment{Kind: model.IxPayReminder, Button: "Pay now", URL: "https://example.com", Title: "Invoice", Due: "15/01/2027"}),
		`{"url":"https://example.com","pay_now_button_text":"Pay now","title":"Invoice","due_date":"15/01/2027","is_overdue":false}`)
}
