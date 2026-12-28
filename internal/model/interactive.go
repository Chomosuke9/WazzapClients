package model

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// An interactive message is one you write in the Interactive message
// builder (ui/interactivenew.go): one of IxTypes, laid out and sent by
// wa/interactivebuild.go. Which WhatsApp apps show what is in Reach
// (interactivereach.go). The
// draft is the builder's model: the UI edits it, Problems checks it, and
// Preview turns it into a Message so the conversation's own bubble draws
// what the recipient will see.

// IxButtonKind is what an interactive message's button does. Each is a
// native flow button's name.
type IxButtonKind int

const (
	IxQuickReply   IxButtonKind = iota // quick_reply: answers with its ID
	IxURL                              // cta_url: opens a link
	IxCopy                             // cta_copy: copies a code
	IxCall                             // cta_call: calls a number
	IxSingleSelect                     // single_select: a list to pick a row from
	IxSendLocation                     // send_location: asks for a location
	IxNative                           // any other native flow, by name and JSON
)

// IxButtonKinds are the kinds in the order the builder offers them.
var IxButtonKinds = []IxButtonKind{IxQuickReply, IxURL, IxCopy, IxCall, IxSingleSelect, IxSendLocation, IxNative}

// NativeName is the native flow button's name.
func (k IxButtonKind) NativeName() string {
	switch k {
	case IxURL:
		return "cta_url"
	case IxCopy:
		return "cta_copy"
	case IxCall:
		return "cta_call"
	case IxSingleSelect:
		return "single_select"
	case IxSendLocation:
		return "send_location"
	case IxNative:
		return "" // IxButton.Flow
	}
	return "quick_reply"
}

// Label is the kind's name in the builder.
func (k IxButtonKind) Label() string {
	switch k {
	case IxURL:
		return "Link"
	case IxCopy:
		return "Copy code"
	case IxCall:
		return "Call"
	case IxSingleSelect:
		return "List"
	case IxSendLocation:
		return "Location"
	case IxNative:
		return "Other"
	}
	return "Quick reply"
}

// IxHeaderKind is what heads an interactive message.
type IxHeaderKind int

const (
	IxHeaderNone IxHeaderKind = iota
	IxHeaderText
	IxHeaderImage
	IxHeaderVideo
	IxHeaderDocument
	IxHeaderLocation
)

// IxHeaderKinds are the header kinds in the order the builder offers them.
var IxHeaderKinds = []IxHeaderKind{IxHeaderNone, IxHeaderText, IxHeaderImage, IxHeaderVideo, IxHeaderDocument, IxHeaderLocation}

// Label is the header kind's name in the builder.
func (k IxHeaderKind) Label() string {
	switch k {
	case IxHeaderText:
		return "Text"
	case IxHeaderImage:
		return "Image"
	case IxHeaderVideo:
		return "Video"
	case IxHeaderDocument:
		return "Document"
	case IxHeaderLocation:
		return "Location"
	}
	return "None"
}

// IxHeader is an interactive message's header.
type IxHeader struct {
	Kind IxHeaderKind
	// Title is the bold line over the body. With a media header it is
	// the line under the picture.
	Title    string
	Subtitle string
	// File is the picture, video or document a media header sends.
	File string
	// Thumb is a small JPEG of File, for the preview.
	Thumb []byte
	// Lat and Lng are a location header's coordinates, as typed, and
	// Title its place's name.
	Lat, Lng string
}

// Coords are a location header's coordinates; ok is false for ones that
// aren't.
func (h IxHeader) Coords() (lat, lng float64, ok bool) {
	lat, err := strconv.ParseFloat(trimmed(h.Lat), 64)
	lng, err2 := strconv.ParseFloat(trimmed(h.Lng), 64)
	return lat, lng, err == nil && err2 == nil && math.Abs(lat) <= 90 && math.Abs(lng) <= 180
}

// media reports whether the header is a file.
func (h IxHeader) media() bool {
	return h.Kind == IxHeaderImage || h.Kind == IxHeaderVideo || h.Kind == IxHeaderDocument
}

// IxButton is one of an interactive message's buttons. Which fields count
// depends on Kind.
type IxButton struct {
	Kind  IxButtonKind
	Label string // display_text, or a list's title
	ID    string // quick_reply's and cta_copy's id
	URL   string // cta_url's
	Code  string // cta_copy's copy_code
	Phone string // cta_call's phone_number
	// Flow and Params are an IxNative button's name and its
	// buttonParamsJson.
	Flow, Params string
	// Sections are single_select's.
	Sections []ListSection
}

// Name is the native flow button's name.
func (b IxButton) Name() string {
	if b.Kind == IxNative {
		return trimmed(b.Flow)
	}
	return b.Kind.NativeName()
}

// typed is b as the kind its native flow has of its own, when it's one
// written out by name (IxNative): it's sent, and shows, the same.
func (b IxButton) typed() IxButton {
	if b.Kind != IxNative {
		return b
	}
	for k := range IxNative {
		if k.NativeName() != b.Name() {
			continue
		}
		b.Kind = k
		if k == IxCopy {
			var p struct {
				Text string `json:"display_text"`
				Code string `json:"copy_code"`
			}
			_ = json.Unmarshal([]byte(b.Params), &p)
			b.Label, b.Code = p.Text, p.Code
		}
		break
	}
	return b
}

// IxType is which message a draft is sent as.
type IxType int

const (
	IxTypeButtons  IxType = iota // an interactiveMessage with native flow buttons
	IxTypeList                   // a listMessage
	IxTypeCarousel               // an interactiveMessage of cards
	IxTypeOffer                  // an interactiveMessage with a limited_time_offer
	ixTypeLocation               // a requestLocationMessage, which isn't offered any more
	ixTypeTemplate               // a templateMessage, neither
	IxTypeForm                   // an interactiveMessage with a form_message
	IxTypePayment                // an interactiveMessage with a payment's button
)

// IxTypes are the types in the order the builder offers them.
var IxTypes = []IxType{IxTypeButtons, IxTypeList, IxTypeCarousel, IxTypeOffer, IxTypeForm, IxTypePayment}

// Label is the type's name in the builder.
func (t IxType) Label() string {
	switch t {
	case IxTypeButtons:
		return "Buttons"
	case IxTypeList:
		return "List"
	case IxTypeCarousel:
		return "Carousel"
	case IxTypeOffer:
		return "Offer"
	case ixTypeLocation:
		return "Ask location"
	case ixTypeTemplate:
		return "Template"
	case IxTypeForm:
		return "Form"
	case IxTypePayment:
		return "Payment"
	}
	return "Message"
}

// Offered reports whether the builder still makes messages of the type:
// flows saved before may hold one it doesn't.
func (t IxType) Offered() bool { return slices.Contains(IxTypes, t) }

// IxOffer is an offer card's: a title, and a code it copies or a link it
// opens. With both, WhatsApp copies the code.
type IxOffer struct {
	Text, Code, URL string
	// For is how long the offer lasts from when it's sent, 0 for no end.
	For time.Duration
}

// InteractiveDraft is an interactive message being written. A carousel
// has no header, footer or buttons of its own: Body is the text over its
// cards, and each card has its own.
type InteractiveDraft struct {
	Type    IxType
	Header  IxHeader
	Body    string
	Footer  string
	Buttons []IxButton
	Cards   []IxCard // a carousel's
	List    IxButton // a list message's button, sections and rows (IxSingleSelect)
	Offer   IxOffer
	Form    IxForm    `json:",omitzero"`
	Payment IxPayment `json:",omitzero"`
	// CopyForMac sends a copy-code button in the form WhatsApp for Mac
	// shows, which WhatsApp Web doesn't.
	CopyForMac bool
}

// IxCard is one of a carousel's cards: a picture or video, its text, and
// its buttons (no lists).
type IxCard struct {
	Header  IxHeader // IxHeaderImage or IxHeaderVideo
	Body    string
	Footer  string
	Buttons []IxButton
}

// Limits the builder holds a draft to. WhatsApp's Cloud API documents
// most of them; native flow messages from a linked device aren't
// documented, and recipients' apps cut or drop what goes past them.
const (
	IxMaxButtons      = 10
	IxMaxHeaderText   = 60
	IxMaxBody         = 1024
	IxMaxFooter       = 60
	IxMaxLabel        = 25 // a button's text; the Cloud API says 20 for reply buttons
	IxMaxSections     = 10
	IxMaxRows         = 10 // across all of a list's sections
	IxMaxRowTitle     = 24
	IxMaxRowDesc      = 72
	IxMaxSectionTitle = 24
	IxMinCards        = 2
	IxMaxCards        = 10
	IxMaxCardButtons  = 2
	IxMaxCardBody     = 160
)

// IxProblem is something wrong with a draft. Blocking ones keep it from
// being sent; the others are warnings.
type IxProblem struct {
	// Field names where: "body", "footer", "header", "buttons", or
	// "button:N" (N from 0).
	Field    string
	Text     string
	Blocking bool
}

func tooLong(s string, n int) bool { return utf8.RuneCountInString(s) > n }

func trimmed(s string) string { return strings.TrimSpace(s) }

// problemList collects problems, blocking ones apart.
type problemList struct {
	hard, soft []IxProblem
	vars       bool // the draft's {values} are still to be filled in
}

func (pl *problemList) add(field, text string, blocking bool) {
	p := IxProblem{Field: field, Text: text, Blocking: blocking}
	if blocking {
		pl.hard = append(pl.hard, p)
	} else {
		pl.soft = append(pl.soft, p)
	}
}

// Problems lists what is wrong with d, blocking problems first.
func (d *InteractiveDraft) Problems() []IxProblem { return d.problems(false) }

// FlowProblems is Problems for a flow's message, whose {values} are filled in
// as it's sent: an amount or a page may be one.
func (d *InteractiveDraft) FlowProblems() []IxProblem { return d.problems(true) }

func (d *InteractiveDraft) problems(vars bool) []IxProblem {
	pl := &problemList{vars: vars}
	switch {
	case !d.Type.Offered():
		pl.add("type", "“"+d.Type.Label()+"” messages aren't made any more. Choose another type.", true)
	case d.Type == IxTypeCarousel:
		d.carouselProblems(pl)
	default:
		d.messageProblems(pl)
	}
	return append(pl.hard, pl.soft...)
}

func (d *InteractiveDraft) bodyProblems(pl *problemList) {
	if trimmed(d.Body) == "" {
		pl.add("body", "Write the message's text.", true)
	} else if tooLong(d.Body, IxMaxBody) {
		pl.add("body", "The text is longer than 1024 characters.", false)
	}
}

func (d *InteractiveDraft) messageProblems(pl *problemList) {
	add := pl.add
	d.bodyProblems(pl)
	switch d.Header.Kind {
	case IxHeaderText:
		if trimmed(d.Header.Title) == "" {
			add("header", "Write the header's text, or choose no header.", true)
		} else if tooLong(d.Header.Title, IxMaxHeaderText) {
			add("header", "The header is longer than 60 characters.", false)
		}
	case IxHeaderImage, IxHeaderVideo, IxHeaderDocument:
		if d.Header.File == "" {
			add("header", "Choose the header's file.", true)
		}
	case IxHeaderLocation:
		if _, _, ok := d.Header.Coords(); !ok {
			add("header", "Give the place's latitude and longitude, like -6.2 and 106.8.", true)
		}
	}
	if d.Type == IxTypeList && d.Header.Kind != IxHeaderNone && d.Header.Kind != IxHeaderText {
		add("header", "This type can only have a text header.", true)
	}
	if tooLong(d.Footer, IxMaxFooter) {
		add("footer", "The footer is longer than 60 characters.", false)
	}
	switch d.Type {
	case IxTypeList:
		list := d.List
		list.Kind = IxSingleSelect
		buttonProblems(pl, "button:", []IxButton{list}, map[string]bool{})
		return
	case IxTypeForm, IxTypePayment:
		if d.Header.Kind != IxHeaderNone && d.Header.Kind != IxHeaderText {
			add("header", "This type can only have a text header.", true)
		}
		if d.Type == IxTypeForm {
			d.Form.problems(pl)
		} else {
			d.Payment.problems(pl)
		}
		return
	}
	if d.Type == IxTypeOffer {
		if d.Header.media() {
			add("header", "An offer can only have a text header.", true)
		}
		if trimmed(d.Offer.Text) == "" {
			add("offer", "Write the offer's title.", true)
		}
		if trimmed(d.Offer.Code) == "" && trimmed(d.Offer.URL) == "" {
			add("offer", "Give the offer a code to copy or a link to open.", true)
		} else if trimmed(d.Offer.Code) == "" && !webLink(d.Offer.URL) {
			add("offer", "Give the link, starting with https://.", true)
		} else if trimmed(d.Offer.Code) != "" && trimmed(d.Offer.URL) != "" {
			add("offer", "The link is ignored: with a code, the offer copies it.", false)
		}
	} else if len(d.Buttons) == 0 {
		add("buttons", "Add at least one button.", true)
	}
	if len(d.Buttons) > IxMaxButtons {
		add("buttons", "A message can have up to 10 buttons.", true)
	}
	if buttonProblems(pl, "button:", d.Buttons, map[string]bool{}) > 1 {
		add("buttons", "A message can have one list.", true)
	}
}

// carouselProblems checks a carousel: its text, and each card.
func (d *InteractiveDraft) carouselProblems(pl *problemList) {
	if trimmed(d.Body) == "" {
		pl.add("body", "Write the text over the cards.", true)
	} else if tooLong(d.Body, IxMaxBody) {
		pl.add("body", "The text is longer than 1024 characters.", false)
	}
	switch {
	case len(d.Cards) < IxMinCards:
		pl.add("cards", "A carousel needs at least 2 cards.", true)
	case len(d.Cards) > IxMaxCards:
		pl.add("cards", "A carousel can have up to 10 cards.", true)
	}
	ids := map[string]bool{}
	for i, c := range d.Cards {
		f := "card:" + itoaModel(i)
		n := "Card " + itoaModel(i+1) + ": "
		if c.Header.Kind != IxHeaderImage && c.Header.Kind != IxHeaderVideo {
			pl.add(f, n+"a card is headed by an image or a video.", true)
		} else if c.Header.File == "" {
			pl.add(f, n+"choose its "+lowerASCII(c.Header.Kind.Label())+".", true)
		}
		if tooLong(c.Body, IxMaxCardBody) {
			pl.add(f, n+"its text is longer than 160 characters; WhatsApp may cut it.", false)
		}
		if tooLong(c.Footer, IxMaxFooter) {
			pl.add(f, n+"its footer is longer than 60 characters.", false)
		}
		switch {
		case len(c.Buttons) == 0:
			pl.add(f, n+"add a button.", true)
		case len(c.Buttons) > IxMaxCardButtons:
			pl.add(f, n+"a card can have up to 2 buttons.", true)
		}
		for _, b := range c.Buttons {
			if b.Kind == IxSingleSelect || b.Kind == IxSendLocation || b.Kind == IxNative {
				pl.add(f, n+"a card has quick replies, links, calls and codes only.", true)
			}
		}
		buttonProblems(pl, f+":button:", c.Buttons, ids)
		if i > 0 && !sameButtonKinds(c.Buttons, d.Cards[0].Buttons) {
			pl.add(f, n+"its buttons differ from card 1's. WhatsApp's own carousels keep them the same.", false)
		}
	}
}

func sameButtonKinds(a, b []IxButton) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind {
			return false
		}
	}
	return true
}

func lowerASCII(s string) string { return strings.ToLower(s) }

// buttonProblems checks buttons, each's field prefix+N, against the IDs
// already used, and returns how many lists there are.
func buttonProblems(pl *problemList, prefix string, buttons []IxButton, ids map[string]bool) int {
	add := pl.add
	lists := 0
	for i, b := range buttons {
		f := prefix + itoaModel(i)
		if b.Kind == IxNative || b.Kind == IxSendLocation && trimmed(b.Label) == "" {
			// Its text, if any, is in its parameters, or the app's own.
		} else if trimmed(b.Label) == "" {
			add(f, "Give the button its text.", true)
		} else if tooLong(b.Label, IxMaxLabel) {
			add(f, "The button's text is long; WhatsApp may cut it.", false)
		}
		switch b.Kind {
		case IxQuickReply:
			id := trimmed(b.ID)
			if id == "" {
				add(f, "Give the quick reply an ID.", true)
			} else if ids[id] {
				add(f, "Two buttons have the ID "+id+".", true)
			}
			ids[id] = true
		case IxURL:
			if !webLink(b.URL) {
				add(f, "Give the link, starting with https://.", true)
			}
		case IxCopy:
			if trimmed(b.Code) == "" {
				add(f, "Give the code to copy.", true)
			}
		case IxCall:
			if !phoneLike(b.Phone) {
				add(f, "Give the number with its country code, like +62812…", true)
			}
		case IxNative:
			var params map[string]any
			if trimmed(b.Flow) == "" {
				add(f, "Give the button's native flow name.", true)
			} else if json.Unmarshal([]byte(first(trimmed(b.Params), "{}")), &params) != nil {
				add(f, "The parameters aren't a JSON object.", true)
			}
		case IxSingleSelect:
			lists++
			rows := 0
			if len(b.Sections) > IxMaxSections {
				add(f, "A list can have up to 10 sections.", true)
			}
			for _, s := range b.Sections {
				if len(b.Sections) > 1 && trimmed(s.Title) == "" {
					add(f, "Give each section a title when there are several.", true)
				}
				for _, r := range s.Rows {
					rows++
					switch {
					case trimmed(r.Title) == "":
						add(f, "Give each row a title.", true)
					case trimmed(r.ID) == "":
						add(f, "Give each row an ID.", true)
					case ids[trimmed(r.ID)]:
						add(f, "Two choices have the ID "+trimmed(r.ID)+".", true)
					}
					ids[trimmed(r.ID)] = true
					if tooLong(r.Title, IxMaxRowTitle) || tooLong(r.Description, IxMaxRowDesc) {
						add(f, "A row's title or description is long; WhatsApp may cut it.", false)
					}
				}
			}
			if rows == 0 {
				add(f, "Add at least one row to the list.", true)
			} else if rows > IxMaxRows {
				add(f, "A list can have up to 10 rows in all.", true)
			}
		}
	}
	return lists
}

// Ready reports whether d has no blocking problem.
func (d *InteractiveDraft) Ready() bool {
	for _, p := range d.Problems() {
		if p.Blocking {
			return false
		}
	}
	return true
}

func webLink(s string) bool {
	s = trimmed(s)
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// phoneLike reports whether s looks like a number with its country code.
func phoneLike(s string) bool {
	s = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(trimmed(s))
	s = strings.TrimPrefix(s, "+")
	if len(s) < 7 || len(s) > 15 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// IxAnswer is one way to answer an interactive message.
type IxAnswer struct {
	ID    string // what the answer carries
	Label string // what it says
	// Row is set for a list's row, and Place when the answer is a location.
	Row, Place bool
	// Form is what a form asks: its answer has one for each.
	Form []IxQuestion `json:",omitempty"`
}

// Answers are the ways to answer d, in the order it shows them: its quick
// replies, its lists' rows, a location it asks for, or all of a form at
// once. Links, codes, calls and payments answer nothing. One without an ID of
// its own gets one, in d too, so that the answer says which it was.
func (d *InteractiveDraft) Answers() []IxAnswer { return d.AnswersAfter(0) }

// AnswersAfter is Answers with the IDs it gives numbered from past n, for
// those an earlier version of d gave and that may not come back.
func (d *InteractiveDraft) AnswersAfter(n int) []IxAnswer {
	d.Map(func(s string) string { n = max(n, IxMadeID(s)); return s })
	var out []IxAnswer
	id := func(s *string) string {
		if trimmed(*s) == "" {
			n++
			*s = "wz" + itoaModel(n)
		}
		return *s
	}
	add := func(buttons []IxButton) {
		for i := range buttons {
			b := &buttons[i]
			switch b.Kind {
			case IxQuickReply:
				out = append(out, IxAnswer{ID: id(&b.ID), Label: trimmed(b.Label)})
			case IxSingleSelect:
				for _, s := range b.Sections {
					for j := range s.Rows {
						out = append(out, IxAnswer{ID: id(&s.Rows[j].ID), Label: trimmed(s.Rows[j].Title), Row: true})
					}
				}
			case IxSendLocation:
				out = append(out, IxAnswer{Label: first(trimmed(b.Label), "Send location"), Place: true})
			}
		}
	}
	switch d.Type {
	case IxTypeForm:
		if len(d.Form.Steps) == 0 {
			return nil
		}
		return []IxAnswer{{Label: "Answered", Form: d.Form.Questions()}}
	case IxTypePayment, ixTypeLocation, ixTypeTemplate:
	case IxTypeList:
		list := d.List
		list.Kind = IxSingleSelect
		add([]IxButton{list})
	case IxTypeCarousel:
		for _, c := range d.Cards {
			add(c.Buttons)
		}
	default:
		add(d.Buttons)
	}
	return out
}

// IxMadeID is the number of an ID Answers gave, 0 for any other text.
func IxMadeID(s string) int {
	digits, ok := strings.CutPrefix(s, "wz")
	n, err := strconv.Atoi(digits)
	if !ok || err != nil || n <= 0 || n > 1e6 {
		return 0
	}
	return n
}

// Clone is a copy that shares nothing with d but its pictures.
func (d *InteractiveDraft) Clone() *InteractiveDraft {
	c := d.Map(func(s string) string { return s })
	return &c
}

// Map is d with f done to each text it shows or sends, but for the files.
func (d *InteractiveDraft) Map(f func(string) string) InteractiveDraft {
	header := func(h IxHeader) IxHeader {
		h.Title, h.Subtitle, h.Lat, h.Lng = f(h.Title), f(h.Subtitle), f(h.Lat), f(h.Lng)
		return h
	}
	button := func(b IxButton) IxButton {
		b.Label, b.ID, b.URL, b.Code, b.Phone, b.Params = f(b.Label), f(b.ID), f(b.URL), f(b.Code), f(b.Phone), f(b.Params)
		secs := slices.Clone(b.Sections)
		for i := range secs {
			secs[i].Title = f(secs[i].Title)
			secs[i].Rows = slices.Clone(secs[i].Rows)
			for j, r := range secs[i].Rows {
				secs[i].Rows[j] = ListRow{ID: f(r.ID), Title: f(r.Title), Description: f(r.Description)}
			}
		}
		b.Sections = secs
		return b
	}
	buttons := func(bs []IxButton) []IxButton {
		bs = slices.Clone(bs)
		for i := range bs {
			bs[i] = button(bs[i])
		}
		return bs
	}
	c := *d
	c.Header, c.Body, c.Footer = header(d.Header), f(d.Body), f(d.Footer)
	c.Buttons, c.List = buttons(d.Buttons), button(d.List)
	c.Offer.Text, c.Offer.Code, c.Offer.URL = f(d.Offer.Text), f(d.Offer.Code), f(d.Offer.URL)
	c.Form, c.Payment = d.Form.mapText(f), d.Payment.mapText(f)
	c.Cards = slices.Clone(d.Cards)
	for i, k := range c.Cards {
		c.Cards[i] = IxCard{Header: header(k.Header), Body: f(k.Body), Footer: f(k.Footer), Buttons: buttons(k.Buttons)}
	}
	return c
}

// Preview is the message as a recipient's bubble shows it: the header's
// title over the body, the footer, and the buttons. A call button is
// shown as a link to its tel: address. now is when it's sent, which an
// offer's end counts from.
func (d *InteractiveDraft) Preview(id string, now time.Time) *Message {
	m := &Message{ID: id, FromMe: true, Kind: KindText, Footer: trimmed(d.Footer)}
	body := strings.TrimRight(d.Body, " \n")
	title := trimmed(d.Header.Title)
	switch d.Header.Kind {
	case IxHeaderImage:
		m.Kind, m.Media, m.Thumb = KindImage, MediaImage, d.Header.Thumb
	case IxHeaderVideo:
		m.Kind, m.Media, m.Thumb = KindImage, MediaVideo, d.Header.Thumb
	case IxHeaderDocument:
		m.Media, m.FileName = MediaDocument, first(baseName(d.Header.File), "Document")
	case IxHeaderNone:
		title = ""
	case IxHeaderLocation:
		title, body = "", PlaceLine(title)+"\n"+body
	}
	switch {
	case title != "" && body != "":
		m.Text = "*" + title + "*\n" + body
	case title != "":
		m.Text = "*" + title + "*"
	default:
		m.Text = body
	}
	switch d.Type {
	case IxTypeForm:
		m.Buttons = []Button{{Kind: ButtonPhone, Label: first(trimmed(d.Form.Button), "Open form"), Value: "form_message"}}
		return m
	case IxTypePayment:
		d.Payment.preview(m)
		return m
	case IxTypeList:
		list := d.List
		list.Kind = IxSingleSelect
		m.Buttons = previewButtons([]IxButton{list})
		return m
	case IxTypeOffer:
		o := &Offer{Header: title, Text: trimmed(d.Offer.Text), Code: trimmed(d.Offer.Code)}
		if o.Code == "" {
			o.URL = trimmed(d.Offer.URL)
		}
		if d.Offer.For > 0 {
			o.Ends = now.Add(d.Offer.For)
		}
		m.Offer = o
	}
	buttons := d.Buttons
	if i := d.offerButton(); i >= 0 {
		// The form WhatsApp for Mac shows is an offer with the code, which
		// takes the title too (wa's forPhone).
		code := buttons[i].typed()
		m.Offer = &Offer{Text: first(title, first(trimmed(code.Label), "Copy code")), Code: trimmed(code.Code)}
		m.Text = body
		buttons = slices.Delete(slices.Clone(buttons), i, i+1)
	}
	m.Buttons = previewButtons(buttons)
	return m
}

// offerButton is the button that CopyForMac turns into an offer, or -1: the
// first copy-code one, unless the header is a file or a place.
func (d *InteractiveDraft) offerButton() int {
	if !d.CopyForMac || d.Type != IxTypeButtons || d.Header.media() || d.Header.Kind == IxHeaderLocation {
		return -1
	}
	i := slices.IndexFunc(d.Buttons, func(b IxButton) bool { return b.Name() == "cta_copy" })
	if i >= 0 && trimmed(d.Buttons[i].typed().Code) == "" {
		return -1
	}
	return i
}

// PlaceLine is how a location header shows over a message's text.
func PlaceLine(name string) string { return "📍 " + first(trimmed(name), "Location") }

// CardID is the message ID a carousel's card n goes by, for its picture
// (Backend.MediaData) and its buttons (Backend.PressButton).
func CardID(msgID string, n int) string { return msgID + cardMark + itoaModel(n) }

const cardMark = "~card~"

// SplitCard undoes CardID: ok is false for any other ID.
func SplitCard(id string) (msgID string, n int, ok bool) {
	msgID, s, ok := strings.Cut(id, cardMark)
	if !ok {
		return id, 0, false
	}
	n, err := strconv.Atoi(s)
	return msgID, n, err == nil && n >= 0
}

// CarouselPreview is a carousel as a recipient sees it: the message over
// the cards, and the cards.
func (d *InteractiveDraft) CarouselPreview(id string) (*Message, []*Message) {
	top := &Message{ID: id, FromMe: true, Kind: KindText, Text: strings.TrimRight(d.Body, " \n")}
	var cards []*Message
	for i, c := range d.Cards {
		cd := &InteractiveDraft{Header: c.Header, Body: c.Body, Footer: c.Footer, Buttons: c.Buttons}
		cm := cd.Preview(CardID(id, i), time.Time{})
		cm.FromMe = false
		cards = append(cards, cm)
	}
	return top, cards
}

// previewButtons are a draft's buttons as a bubble shows them.
func previewButtons(buttons []IxButton) []Button {
	var out []Button
	for _, b := range buttons {
		pb := Button{Label: trimmed(b.Label)}
		switch b.Kind {
		case IxQuickReply:
			pb.Kind, pb.Value = ButtonReply, b.ID
		case IxURL:
			pb.Kind, pb.Value = ButtonURL, b.URL
		case IxCopy:
			pb.Kind, pb.Value = ButtonCopy, b.Code
		case IxCall:
			pb.Kind, pb.Value = ButtonCall, "tel:"+b.Phone
		case IxSingleSelect:
			pb.Kind, pb.Sections = ButtonList, b.Sections
			if pb.Label == "" {
				pb.Label = "Select"
			}
		case IxSendLocation, IxNative:
			pb.Kind, pb.Value = ButtonPhone, b.Name()
			if b.Kind == IxNative {
				pb.Label = FlowLabel(b.Flow, b.Params)
			} else if pb.Label == "" {
				pb.Label = "Send location"
			}
		}
		if pb.Label == "" {
			pb.Label = b.Kind.Label()
		}
		out = append(out, pb)
	}
	return out
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func itoaModel(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	return string(b[n:])
}
