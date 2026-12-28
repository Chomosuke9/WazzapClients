# Interactive message builder

An [extra feature](extra-features.md): turn on *Settings > Extra features >
Messages > Interactive message builder*. The attach menu's **Interactive message** then
writes and sends the messages bots and businesses send. It covers Baileys'
[Interactive messages](https://baileys.wiki/messaging/interactive-messages),
[Forms](https://baileys.wiki/messaging/forms) and
[Payment buttons](https://baileys.wiki/messaging/payment-buttons),
which is also where the tables of what each app shows come from.

WhatsApp's apps each show other kinds, and a message its app doesn't show is
still delivered, without a word to either side. So the dialog says it before
sending: under the type, under each button, and in the panel at the bottom
right, which sums the whole message up for Web & Windows, Android, Android
Business, iPhone and Mac.

## Layers

| Layer | File | What it does |
|---|---|---|
| Model | `internal/model/interactive.go` | `InteractiveDraft`, the limits, `Problems()` (blocking errors and warnings), `Preview()` and `CarouselPreview()`, which turn a draft into `model.Message`s |
| Forms, payments | `internal/model/interactiveform.go`, `interactivepay.go` | `IxForm`: its steps, the names its answers go by, what was answered. `IxPayment`: amounts as people type them, an order's sum, Pix keys and codes |
| Support | `internal/model/interactivereach.go` | `Reach(group)`: which apps show the draft and why some don't; `IxFlows`, the native flows WhatsApp Web knows |
| UI | `internal/ui/interactivenew.go` | The form, the preview (the chat's own `layoutBubble`) and the disclosures (`ixLimits`, `ixReach`); a carousel's cards, there and in the chat, are in `carousel.go`. A form's steps, and the form as it opens, are in `ixform.go`; a payment's fields in `ixpay.go`, and its card in the chat in `paycard.go` |
| Protocol | `internal/wa/interactivebuild.go` | `buildInteractive(draft, now, media, cardMedia...)` lays a draft out; a form's JSON and its answers are in `interactiveform.go`, a payment's in `interactivepay.go` |
| Per device | `internal/wa/interactivepatch.go` | `forDevice`: the form of a copy-code button or offer each device shows |
| Sending | `internal/wa/interactivesend.go` | `Backend.SendInteractive`: reads and uploads the header's or cards' files, then sends |
| Reading | `internal/wa/interactive.go` | `describeInteractive` and friends read them back, offers and carousels too |

hypermeow's patch (`patches/README.md`) makes the `<biz>` node the one the
apps expect (forms and most payments go by a name of their own there, without which
Android drops them), and lets each device get its own form.

## Types

| Type | Sent as | Limits shown |
|---|---|---|
| Buttons | `interactiveMessage` with native flow buttons | by button, below |
| List | `listMessage` (stanza type `product_list`) | shows everywhere |
| Carousel | `interactiveMessage` of 2 to 10 cards | Mac shows a placeholder |
| Offer | `limited_time_offer` in `messageParamsJson` | WhatsApp Web shows no offer, so it gets a button (or the text) instead; Mac hides that button |
| Form | `form_message`, its questions in `messageParamsJson` | showed on Android and Web; your own copy on Web has no button |
| Payment | by kind, below | by kind, below |

An offer shows as phones draw it: a card under the header and over the text,
with its title, when it ends and its code (`internal/ui/offercard.go`).
Clicking it copies the code or opens the link.

A raw `buttonsMessage` isn't offered: the server refuses it with error 400. Nor are
`requestLocationMessage`, which only phones show and which asks nothing the app can use,
and `templateMessage`, which no app shows from an account like yours. They were types once
(4 and 5): a flow that still has one says to choose another, and keeps what it says.
Received ones are read as before.

## Forms

A form is a button that opens up to 3 steps, answered in the chat and sent back as one
message. The whole form is in the message; unlike a WhatsApp Flow, Meta keeps nothing.

| Step | What it asks |
|---|---|
| Choice | One of up to 100 options, or several, or an answer of one's own |
| Pills | The same with up to 14 options in rows. Each may ask up to 3 more questions once it's chosen |
| Text | Up to 5 lines to write, each maybe required, or filled in already |

Every question's answer has a name, made from the question unless one is typed: "Your
address?" is `your_address`. In a flow that's the value the answer is kept in, as the
option's words, not its ID. A name every flow has already (`name`, `text`, `time`…) isn't
given: "Name" becomes `form_name`.

The preview has the form too, as its button opens it, and it can be clicked through. In the
chat an answer that comes back is shown with its questions (`formReply`). Filling in a form
you received works on the phone only.

Sent to a group, a form comes back in two ways (three Android phones and two linked devices,
December 2026):

| Answered on | Goes to | Quotes the form |
|---|---|---|
| Android | the form's sender, in private | yes, with the group as its `remoteJID` |
| WhatsApp Web | the group, where everyone sees it | no: only its body has the questions |

A flow that sent the form takes both, from anyone, and goes on in the group. An answer that
quotes nothing counts in the chat the form is in, and is known by the names its answers have.

## Payments

WhatsApp moves no money for these, and says nothing about whether anyone paid. The builder
says so.

| Kind | Native flow | Limits shown |
|---|---|---|
| Order | `review_and_pay` | items, or a total alone, and ways to pay |
| Pay button | `payment_request` | Android shows only the text until WhatsApp turns these on for the person who gets it |
| Pix key | `payment_info` | Android shows the key without the message's text |
| Order update | `review_order` | names the order's ID; shows as a reply to it, and on Android not at all for some statuses |
| Reminder | `payment_reminder` | most people see only the text and the button |

Ways to pay are a link, a bank account or wallet, a Pix key, a Pix code from a provider and a
boleto. An account can't be beside a Pix key or a boleto, and those two are in BRL. For a pay
button with a Pix key the app makes the Pix code itself, with the total in it (`PixCode`).

The server refuses some of them (error 473) from an account that can't use payments: the
message is then marked as not sent.

Every kind went to a group in December 2026, none was refused, and one Android phone showed:

- Orders, Pix keys and reminders with their buttons, and pay buttons as text alone.
- An order's update as a reply to it when its status is pending, processing, preparing to ship,
  partially shipped, shipped, delivered, completed, payment requested or canceled.
- Nothing at all of an update whose status is confirmed, out for delivery, delayed, failed or
  refunded, though it arrived (`payReach`).
- The order marked as paid by shipped, delivered and completed, without a payment in the update.
- After an order was canceled, no other update of it but another cancel.

## Buttons

| Kind | Native flow | Limits shown |
|---|---|---|
| Quick reply | `quick_reply` | none |
| Link | `cta_url` | none |
| Call | `cta_call` | none |
| Copy code | `cta_copy` | Mac hides it; in groups iPhone hides the whole message. **Phones & Mac** sends the form Mac shows; WhatsApp Web shows it without the button, or not at all with a media or location header |
| List | `single_select` | Web and iPhone hide the whole message: use the List type |
| Location | `send_location` | Android, iPhone and Web hide the whole message |
| Other | any name and JSON | what the flow needs, and that it depends on the account |

Together: WhatsApp Web refuses a message that mixes quick replies with other
buttons, one with more than 3 links, calls and codes, and flows that must come
first when they don't.

Headers: none, text, image, video, document or location (Web leaves a location
out). Every other type takes a text header only.

## Tried on the apps

Messages of every type, sent from this app in December 2026 and looked at on
an iPhone, an Android phone and WhatsApp Web, before there were forms and payments.
`TestReachMatchesResults` keeps `Reach` to it. In a group, nothing of these showed:

| App | Not shown |
|---|---|
| iPhone | copy code (outside a carousel), list button, location button, template |
| Android | location button, template |
| WhatsApp Web | list button, location button, quick reply beside others, more than 3 links, calls and codes, ask location, template |

- On the iPhone one such button takes the message with it: an image with a
  link, a call and a copy code didn't show at all. A copy code sent as
  **Phones & Mac**, and those in a carousel, did.
- 10 quick replies showed on every app.
- WhatsApp Web shows an offer sent to a group as its text alone, without the
  card: put the code or link in the text too.
- In a private chat copy codes and offers showed on all three. WhatsApp Web
  gets a link button for an offer with a link (`forLinked`).

## Not verified

- Payments on other apps than Android: what's said of them is Baileys'. A form was sent to a
  group too: it was answered on Android and WhatsApp Web. What the iPhone makes of one isn't
  known.
- Audio in the footer. `InteractiveMessage.Footer` has a field for an
  `AudioMessage`; a message with one showed on all three apps, but whether its
  audio did isn't known, so the builder doesn't offer it.
- WhatsApp Business and WhatsApp for Mac: what's said of them is Baileys'.
- Whether a **Phones & Mac** copy button itself shows on WhatsApp Web (the
  message does), and one with a media or location header at all: `Reach` says
  not, as Baileys does.
- "Not sure" marks what that page hasn't checked either, and mixed buttons
  inside a carousel's card.
- The length limits are the Cloud API's; warnings only.
- A carousel's card with a video shows its still picture; clicking it plays the
  video in the viewer, which hasn't been tried with a received one.

## Screenshots

`go run ./cmd/screenshot -overlay <name>`: `interactive` (empty),
`interactivedemo`, `interactivelist`, `interactiveoffer`, `interactiveflow`,
`interactiveform`, `interactivesteps` (its steps), `interactivepayment`,
`interactiveways` (its ways to pay), `interactivepix`, `interactiverequest`,
`interactiveupdate`, `interactivereminder`, `flowform` (a form in a flow, being filled in
where it's tried), `interactiveimage`,
`interactivevideo`, `interactivedoc` (pictures from `IX_DEMO_IMAGE`),
`interactivecarousel`, `interactivecarousel2` (`card1.png`… from
`IX_DEMO_DIR`) and `interactivesent` (a carousel in the chat).
