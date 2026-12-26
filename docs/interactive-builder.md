# Interactive message builder

An [extra feature](extra-features.md): turn on *Settings > Extra features >
Messages > Interactive message builder*. The attach menu's **Interactive message** then
writes and sends the messages bots and businesses send. It covers every kind in Baileys'
[Interactive messages](https://baileys.wiki/messaging/interactive-messages),
which is also where the table of what each app shows comes from.

WhatsApp's apps each show other kinds, and a message its app doesn't show is
still delivered, without a word to either side. So the dialog says it before
sending: under the type, under each button, and in the panel at the bottom
right, which sums the whole message up for Web & Windows, Android, Android
Business, iPhone and Mac.

## Layers

| Layer | File | What it does |
|---|---|---|
| Model | `internal/model/interactive.go` | `InteractiveDraft`, the limits, `Problems()` (blocking errors and warnings), `Preview()` and `CarouselPreview()`, which turn a draft into `model.Message`s |
| Support | `internal/model/interactivereach.go` | `Reach(group)`: which apps show the draft and why some don't; `IxFlows`, the native flows WhatsApp Web knows |
| UI | `internal/ui/interactivenew.go` | The form, the preview (the chat's own `layoutBubble`) and the disclosures (`ixLimits`, `ixReach`); a carousel's cards, there and in the chat, are in `carousel.go` |
| Protocol | `internal/wa/interactivebuild.go` | `buildInteractive(draft, now, media, cardMedia...)` lays a draft out |
| Per device | `internal/wa/interactivepatch.go` | `forDevice`: the form of a copy-code button or offer each device shows |
| Sending | `internal/wa/interactivesend.go` | `Backend.SendInteractive`: reads and uploads the header's or cards' files, then sends |
| Reading | `internal/wa/interactive.go` | `describeInteractive` and friends read them back, offers and carousels too |

hypermeow's patch (`patches/README.md`) makes the `<biz>` node the one the
apps expect, and lets each device get its own form.

## Types

| Type | Sent as | Limits shown |
|---|---|---|
| Buttons | `interactiveMessage` with native flow buttons | by button, below |
| List | `listMessage` (stanza type `product_list`) | shows everywhere |
| Carousel | `interactiveMessage` of 2 to 10 cards | Mac shows a placeholder |
| Offer | `limited_time_offer` in `messageParamsJson` | WhatsApp Web shows no offer, so it gets a button (or the text) instead; Mac hides that button |
| Ask location | `requestLocationMessage` | phones show it, Web doesn't |
| Template | `templateMessage` | no app shows it: only the official Business API may send one |

An offer shows as phones draw it: a card under the header and over the text,
with its title, when it ends and its code (`internal/ui/offercard.go`).
Clicking it copies the code or opens the link.

A raw `buttonsMessage` isn't offered: the server refuses it with error 400.

## Buttons

| Kind | Native flow | Limits shown |
|---|---|---|
| Quick reply | `quick_reply` | none |
| Link | `cta_url` | none |
| Call | `cta_call` | none |
| Copy code | `cta_copy` | Mac hides it; in groups iPhone hides the whole message. **Phones & Mac** sends the form Mac shows; WhatsApp Web shows it without the button, or not at all with a media or location header |
| List | `single_select` | Web and iPhone hide the whole message: use the List type |
| Location | `send_location` | Android, iPhone and Web hide the whole message: use Ask location |
| Other | any name and JSON | what the flow needs, and that it depends on the account |

Together: WhatsApp Web refuses a message that mixes quick replies with other
buttons, one with more than 3 links, calls and codes, and flows that must come
first when they don't.

Headers: none, text, image, video, document or location (Web leaves a location
out). Lists, offers and templates take a text header only.

## Tried on the apps

Messages of every type, sent from this app in December 2026 and looked at on
an iPhone, an Android phone and WhatsApp Web. `TestReachMatchesResults` keeps
`Reach` to it. In a group, nothing of these showed:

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
`interactivelocation`, `interactivetemplate`, `interactiveimage`,
`interactivevideo`, `interactivedoc` (pictures from `IX_DEMO_IMAGE`),
`interactivecarousel`, `interactivecarousel2` (`card1.png`… from
`IX_DEMO_DIR`) and `interactivesent` (a carousel in the chat).
