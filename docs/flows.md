# Writing a flow as a file

A flow can be written by hand, or by an AI, as a `.flow.json` file, and imported: **Settings > Extra
features > Bot builder > Import flows**. This page has everything such a file can hold. How to draw
one instead is in [Drawing a flow](drawing-flows.md).

Contents: [a whole file](#a-whole-file) · [the file](#the-file) · [wires and ports](#wires-and-ports) ·
[values](#values) · [every kind of block](#every-kind-of-block) · [recipes](#recipes) · [bigger flows](#bigger-flows) ·
[before you import it](#before-you-import-it)

## A whole file

`.hello` asks for a name. The answer is greeted, and no answer within 10 minutes ends with a goodbye.

```json
{
  "wazzapFlow": 1,
  "name": "Hello",
  "about": "Asks for a name and says hello. Try: .hello",
  "blocks": [
    { "id": 1, "kind": "message", "match": "command", "lines": [".hello", "/hello"], "from": "everyone" },
    { "id": 2, "kind": "ask", "text": "What's your name?", "save": "their_name", "unit": 1 },
    { "id": 3, "kind": "send", "text": "Hello, {their_name}! 👋", "quote": true },
    { "id": 4, "kind": "send", "text": "Nobody there? Goodbye!" }
  ],
  "links": [
    { "from": 1, "to": 2 },
    { "from": 2, "port": 0, "to": 3 },
    { "from": 2, "port": 1, "to": 4 }
  ]
}
```

Block 1 starts the flow, and the wires in `links` lead on from it. The *ask* block has two ways on:
port 0 when they answered, port 1 when they didn't.

## The file

| Field | |
| --- | --- |
| `wazzapFlow` | Always `1` |
| `name` | The flow's name, at most 60 characters |
| `about` | What it does, at most 200 characters; optional |
| `blocks` | The blocks, in any order |
| `links` | The wires between them |

It's plain JSON: no comments, no trailing commas, and line breaks inside a text written `\n`.

**Code in JSON** is where mistakes come from. Between two lines of code goes `\n`, one backslash. What the code itself writes with a
backslash gets a second one: its `"\n"` in quotes is `'\\n'`, and its `/\d+/` is `/\\d+/`. Quotes are easiest as `'`, which JSON leaves alone:

```json
{ "id": 2, "kind": "code", "text": "const list = ['Tea', 'Coffee'];\nreturn list.join('\\n');", "save": "menu" }
```

That's these two lines:

```js
const list = ['Tea', 'Coffee'];
return list.join('\n');
```

Every block has an `id` (a whole number from 1, each its own) and a `kind`. Its other fields depend on the
kind, and are in [the tables below](#every-kind-of-block); one left out is empty, `0` or `false`. A field that
isn't there is ignored without a word, so check the spelling. `x` and `y` are its place on the canvas: leave
them out of every block, and the editor lays the flow out.

## Wires and ports

A wire is `{ "from": 2, "port": 1, "to": 4 }`: from one way on (port) of block 2 to block 4. Ports are
counted from 0, and `port` may be left out when it's 0.

| Kind | Ports |
| --- | --- |
| `ask` | 0 answered, 1 no answer |
| `if`, `hours` | 0 yes, 1 no |
| `web` | 0 worked, 1 didn't work |
| `buttons` | One for each button, in the order of `lines`: 0, 1, 2… |
| `choose` | One for each of `lines`: 0, 1, 2…, and after them one more for "otherwise": with 3 lines, port 3 |
| `interactive` | One for each quick reply or row of a list, in order, and after them one more for "no answer". A form: 0 answered, 1 no answer |
| `repeat` | 0 each time, 1 done |
| `random` | One for each way: 0 to `num` − 1 |
| every other | 0 |

- **A port has one wire.** To do two things, put one after the other: `send` → `send`.
- Several wires may lead *to* one block, from different ways, and a wire may lead back to an earlier block.
- A wire to a block that isn't there, to a start, from a port that isn't there, or a second one from the same port is
  left out as the file is imported, without a word.
- A way on without a wire is fine: the flow just ends there.
- A block that fails, such as a `delete` or a `group` where you're no admin, is noted in the flow's log and the flow goes on. Only
  `code` that fails ends it, and `web` has a way of its own for it.

## Values

`{name}` in a text is replaced by that value. In a field that *names* a value (`save`, `what`) there are no braces:
`"save": "cups"`, then `"text": "{cups} cups"`.

| Value | |
| --- | --- |
| `{name}`, `{first}` | Who wrote: their name, and its first word |
| `{mention}` | Who wrote, as an @mention |
| `{text}` | The message: the one that started the flow, and after an `ask`, a button pressed or a form, that answer |
| `{args}`, `{arg1}`, `{arg2}`… | What follows the words the flow started with, whole and word by word. With `"match": "regex"`, the groups of the pattern |
| `{match}` | The words that were found |
| `{chat}`, `{me}` | The chat's name, and yours |
| `{time}`, `{date}`, `{day}`, `{greeting}` | `14:05`, `5 October 2026`, `Monday`, `Good morning` |
| what a `save` names | Set by an `ask`, `set`, `web` or `code` block |
| what a form's answers are called | Each answer to the form of an `interactive` block: [forms](#a-form) |
| `{button}` | The text of the button or row that was pressed |
| `{turn}` | Which time it is in a `repeat`: 1, 2, 3… |
| `{emoji}` | In a flow that starts with `reacted` |
| `{lat}`, `{lng}`, `{place}`, `{map}` | After a location was sent with an `interactive` block's location button; `{map}` is a link |

- Names are lowercase letters, digits and `_`.
- Values stay for the whole run: through an `ask`, a `wait`, a button and a restart of the app. Of the next run, only those that
  `keep` or code's `db` kept for good are there.
- A value is there only after the block that sets it, on the way taken. One that nothing set is empty, and the flow's
  log says so. To check for that, use an `if` with `"match": "empty"`.
- `\{` writes a brace (in JSON, `"\\{"`).

## Every kind of block

### Starts

A flow begins at one of these, and may have several: put each command in a start of its own. When a message fits
more than one, only the first of them in `blocks` runs.

**`message`**: someone writes.

| Field | |
| --- | --- |
| `lines` | The words to look for; any one of them will do. Capitals don't matter |
| `match` | `"command"`: the first word is one of `lines`, and the rest is `{args}`. `"contains"` (anywhere, even inside a longer word: `scam` finds `scammer`), `"exact"` (nothing else), `"starts"`, `"regex"` (a pattern, in Go's syntax: no lookahead), or `"any"`: every message, without `lines` |
| `where` | Left out for every chat, `"private"` or `"groups"` |
| `from` | Whose messages. **Give every command `"everyone"`**: left out, the flow answers other people only, and does nothing when you write the command yourself. `"me"` for yours alone |
| `forMe` | `true` for only the messages that mention you or answer yours |
| `cooldown` | Seconds the flow then rests in that chat. The rest begins as the flow starts, even if it then sends nothing. For "answer at most once an hour, but only when…", keep the time in code: see [recipes](#recipes) |

**`joins`**, **`leaves`**: someone joins or leaves a group; `{name}` and `{mention}` are theirs. `"admin": true` for only the
groups where you're an admin.

**`reacted`**: someone reacts to a message of yours. `text` is the emoji, or left out for any.

**`clock`**: at a time, by this computer's clock. You choose the chat after importing, and a `send` with `to` left out goes there.

| Field | |
| --- | --- |
| `clock` | `"08:00"`, 24 hours |
| `every` | `0` once, `1` every day, `2` Monday to Friday, `3` every week on `day` |
| `day` | `0` Sunday, `1` Monday… `6` Saturday |

### Sending

| Kind | Fields |
| --- | --- |
| `send` | `text`. `"quote": true` to reply to their message. `to`: `0` this chat, `1` them in private, `2` another chat, chosen after importing |
| `buttons` | `text`, and `lines`: 1 to 3 buttons, each different. Waits up to a day for one to be pressed, or its text to be written; `{button}` is which. Each later press goes on again, by itself. In a group anyone may press |
| `interactive` | Lists, links, codes and more: see [below](#interactive) |
| `react` | `text`: an emoji, put on their message |
| `poll` | `text`: the question. `lines`: 2 to 12 options. `"multi": true` for several answers. The flow goes on at once: votes lead nowhere |
| `file` | `text`: its caption. You choose the file after importing |
| `snippet`, `forward` | You choose the snippet, or the chat to forward to, after importing |

A `text` may have WhatsApp's `*bold*`, `_italic_` and `~struck~`.

### Deciding

**`ask`**: sends `text` and waits for the same person's next message in this chat. That message starts no flow, even
if it's a command.

| Field | |
| --- | --- |
| `save` | The value the answer is kept in |
| `want` | `0` anything, `1` a number, `2` an email, `3` a phone number, `4` a link. To a wrong answer it says "Please answer with a number." by itself and waits on, so only a right kind of answer goes on by port 0, and `ask` needs no `repeat` around it for that; the third wrong one counts as no answer |
| `else` | What to say to a wrong one, instead |
| `unit` | How long to wait: `0` a minute, `1` 10 minutes, `2` an hour, `3` a day |

**`if`**: looks at one value. Port 0 is yes and 1 is no.

| Field | |
| --- | --- |
| `what` | The value's name, without braces: any of the [values](#values), such as `"args"`, `"turn"` or `"cups"` |
| `match` | `"exact"` (capitals and spaces around it don't matter), `"contains"`, `"starts"`, `"regex"`, `"more"` or `"less"` (numbers: more than, less than), or `"empty"` |
| `lines` | What to compare it with: any one of them will do. May have values: `["{secret}"]`. None with `"empty"` |

**`choose`**: like `if`, with a way for each of `lines`. It goes the first way that fits. `what`, `match` (use `"exact"`), `lines`.

**`hours`**: is it now between two times? `clock` and `until` (`"09:00"`, `"17:00"`), and `days`: `0` for every day, or the sum of
Sunday 1, Monday 2, Tuesday 4, Wednesday 8, Thursday 16, Friday 32 and Saturday 64. Monday to Friday is `62`. It's this computer's clock. At `until` itself it's already no, and
`"22:00"` to `"06:00"` goes over midnight.

**`repeat`**: `num` times port 0, then port 1. Lead the last block of what's repeated back to the `repeat` block. To stop
early, lead a way elsewhere.

**`random`**: any one of `num` ways, 2 to 6.

**`wait`**: `num` with `unit` `0` seconds, `1` minutes or `2` hours; `num` is at most 999. It's a number in the file, never a value: for a time
that people choose, keep when it's due (`Date.now() + minutes * 60000`), wait a minute, have code look whether it's time, and lead back
to the `wait` if it isn't. A `wait` that ended while the app was closed goes on when it starts.

### Values and code

**`set`**: keeps a value.

| Field | |
| --- | --- |
| `save` | Its name |
| `text` | What to set, add…; may have values |
| `how` | `0` set to `text`, `1` add `text` to it, `2` subtract, `3` write `text` after it, `4` pick one of the lines of `text` at random, `5` a random whole number: `"text": "1 to 100"` |
| `keep` | `0` for this run alone, `1` for good, one for each person (the same one in every chat; for one in each group, use code's `db`), `2` one for each chat, `3` one for the whole flow |

A value kept for good is there from the start of every later run. Adding to one that isn't there yet starts from 0.

**`web`**: opens a page. Port 0 when it worked; 1 when the site can't be reached, answers with an error, or has no `part`.

| Field | |
| --- | --- |
| `text` | The address, from `https://`. Values in it are escaped |
| `save` | The value the answer is kept in |
| `part` | What to take of an answer in JSON: `"rates.IDR"`, `"items.0.name"`. Left out for all of it |
| `post`, `body` | `"post": true` sends `body` instead of just reading |

**`code`**: `text` is JavaScript, the inside of an async function, and `save` names the value that keeps what it **returns**.

```js
const total = Number(ctx.vars.price) * Number(ctx.vars.cups);
return "$" + total.toFixed(2);
```

- `ctx.vars` has the values, all as text: `ctx.vars.cups` is `"3"`. Setting `ctx.vars.x = 5` gives `{x}` as well.
- `ctx.args` is a list of words, `ctx.rest` what follows the command as one text, `ctx.text` the message, and `ctx.vars.match` the words that
  started the flow.
- `ctx.key.id` is the message's ID, different for each. `ctx` stays as it is after a `wait` and a restart of the app.
- **A number someone typed** is text, and an `ask` with `"want": 1` takes `1.5`, `0` and `-2` too. For a whole number above 0:
  `const n = Number(ctx.vars.quantity); if (!Number.isInteger(n) || n < 1) return 'bad';`
- `ctx.sender` has `id`, `name` and `me` (it's you), `ctx.chat` has `id`, `name` and `group`. The IDs always name the same person, or chat, the same way.
- **Who's mentioned**: `ctx.message.message?.extendedTextMessage?.contextInfo?.mentionedJid?.[0]` is the ID of the first one, `undefined` without any. In
  `ctx.text` and `ctx.args` a mention is a name, which may be several words (`@Budi Santoso`): read what follows it from the end,
  `ctx.args.at(-1)`. To mention someone: `ctx.send({ text: "Hi @" + id.split("@")[0], mentions: [id] })`.
- **The message they reply to** is `ctx.quoted`, or `null`: its `text`, `sender` (a name), `senderId` and `key` (`key.id` tells which it is).
- `await ctx.reply(x)`, `await ctx.send(x)`, `await ctx.react("👍")`, `sock`, `fetch` and `require` work as in
  [a JavaScript bot](bots.md#the-bot-helper).
- `db.get(key, fallback)`, `db.set(key, value)` and `db.delete(key)` keep anything JSON can hold for good. They're one store for the whole flow: put
  `ctx.sender.id` in the key for one each, or `ctx.chat.id`.
- `Date`, `Intl` and `toLocaleString("en-US")` are there: `Number(ctx.vars.price).toLocaleString("id-ID")` gives `16.000,5`.
- An error stops the flow: there's no way on for it, so `try` what may fail and `return` something an `if` can look at.

### The chat

| Kind | |
| --- | --- |
| `read` | Marks the chat as read |
| `delete` | Deletes their message for everyone; in a group you have to be an admin |
| `group` | Changes the group, where you're an admin. `how`: `0` removes the person who wrote, `1` makes them an admin, `2` no longer an admin, `3` only admins can write, `4` everyone can |

### Interactive

`interactive` sends a message of WhatsApp's business kinds, in its field `message`, whose own fields begin with a capital:

```json
{
  "id": 2,
  "kind": "interactive",
  "unit": 2,
  "message": {
    "Type": 1,
    "Header": { "Kind": 1, "Title": "Our menu" },
    "Body": "What would you like, {first}?",
    "Footer": "Open every day",
    "List": {
      "Label": "See the menu",
      "Sections": [
        { "Title": "Drinks", "Rows": [{ "Title": "Coffee", "Description": "$3" }, { "Title": "Tea" }] },
        { "Title": "Food", "Rows": [{ "Title": "Cake", "Description": "$5" }] }
      ]
    }
  }
}
```

This list's ports are 0 Coffee, 1 Tea, 2 Cake and 3 no answer, within the time `unit` gives (as for `ask`).

| Field of `message` | |
| --- | --- |
| `Type` | `0` buttons, `1` a list, `3` an offer, `6` a form, `7` a payment. (`2`, a carousel, needs pictures: make it in the editor. `4` and `5` aren't sent any more) |
| `Header` | `{ "Kind": 1, "Title": "…" }` for a line of text on top, at most 60 characters. Left out for none |
| `Body` | The text. Needed |
| `Footer` | Small text at the bottom, at most 60 characters; optional |
| `List` | For `Type` 1: `Label`, the button that opens it, and `Sections`, each a `Title` and `Rows` of a `Title` (at most 24 characters) and maybe a `Description` (72). At most 10 rows in all |
| `Buttons` | For `Type` 0, at most 10, each with a `Kind` and a `Label` (25 characters) |
| `Offer` | For `Type` 3: `Text`, and a `Code` to copy or a `URL` to open |
| `Form` | For `Type` 6: [a form](#a-form) |
| `Payment` | For `Type` 7: [a payment](#a-payment) |

| A button's `Kind` | Its other field |
| --- | --- |
| `0` quick reply: answers, and has a port | |
| `1` opens a link | `"URL": "https://…"` |
| `2` copies a code | `"Code": "SAVE10"` |
| `3` calls | `"Phone": "+628123456789"` |

- Each of WhatsApp's apps shows other kinds: [which shows what](interactive-builder.md). A code's button is hidden on a Mac, and in groups an iPhone
  hides the whole message; `"CopyForMac": true`, a field of `message`, sends the form a Mac shows instead, which WhatsApp Web doesn't.
- Links, codes and calls answer nothing. A message with only those has one port, 0, and the flow goes on at once.
- Don't mix quick replies with other buttons, nor use more than 3 links, codes and calls: WhatsApp Web then doesn't show the message.

### A form

`Type` 6 sends a button that opens a form of up to 3 steps. The flow waits for it: port 0 is answered, 1 no answer.

```json
{
  "id": 2,
  "kind": "interactive",
  "unit": 2,
  "message": {
    "Type": 6,
    "Body": "What can we get you, {first}?",
    "Form": {
      "Button": "Order",
      "Steps": [
        {
          "Kind": 1,
          "ID": "dish",
          "Label": "What would you like?",
          "Options": [
            { "Title": "Noodles", "Follow": [{ "ID": "heat", "Label": "How hot?", "Options": [{ "Title": "Mild" }, { "Title": "Hot" }] }] },
            { "Title": "Rice", "Default": true }
          ]
        },
        { "Kind": 0, "ID": "extras", "Label": "Extras", "Multiple": true, "Custom": true, "Options": [{ "Title": "Egg" }, { "Title": "Chili" }] },
        { "Kind": 2, "Label": "Where to?", "Button": "Send", "Fields": [{ "ID": "address", "Label": "Address", "Required": true }] }
      ]
    }
  }
}
```

After it `{dish}` is `Noodles`, `{heat}` is `Hot`, `{extras}` is `Egg, Chili`, and `{text}` has every question with its answer.

| Field of a step | |
| --- | --- |
| `Kind` | `0` options under each other (at most 100), `1` options in rows (14), `2` lines to write |
| `Label` | The question; for `Kind` 2, a title |
| `ID` | What the answer is called: letters, digits and `_`. Left out, it's made from `Label`, and then changes with it. For `Kind` 2 each of `Fields` has one instead |
| `Options` | For `Kind` 0 and 1: each a `Title`, `"Default": true` for one chosen from the start, and, for `Kind` 1, maybe `Follow`: up to 3 questions asked once it's chosen, each with an `ID`, `Label`, `Options`, `Multiple` and `Custom` |
| `Multiple` | `true` lets people choose several; `Follow` isn't asked then |
| `Custom` | `true` lets people write an answer of their own |
| `Fields` | For `Kind` 2, at most 5: each a `Label`, and maybe an `ID`, `"Required": true` and a `Default` text |
| `Button` | The text of the step's own button; optional |

- No two answers have the same name, and none has that of a value every flow has, such as `name` or `text`.
- An answer that wasn't given is empty: check it with an `if` and `"match": "empty"`.
- In a group anyone may fill it in, and the flow goes on in the group for each. Phones send the answers to you in private, WhatsApp Web to the
  group. To answer someone alone, `send` with `"to": 1`.

### A payment

`Type` 7 asks for money, or says how an order is doing. WhatsApp moves no money and never says whether anyone paid, so it answers nothing:
the flow goes on at once, on port 0.

```json
{
  "id": 2,
  "kind": "interactive",
  "message": {
    "Type": 7,
    "Body": "Thanks, {first}! Here's your order.",
    "Payment": {
      "Kind": 0,
      "Ref": "TEA-{points}",
      "Currency": "USD",
      "Items": [{ "Name": "Tea", "Price": "2.50", "Count": "{cups}" }],
      "Shipping": "1",
      "Methods": [{ "Kind": 0, "URL": "https://example.com/pay" }]
    }
  }
}
```

| `Kind` of `Payment` | Its fields |
| --- | --- |
| `0` an order | `Currency`, `Methods`, and `Items` (each a `Name`, a `Price` and maybe a `Count`) with maybe `Shipping`, `Tax` and `Discount`; or, without items, a `Total`. `Ref` is the order's ID, made up when it's left out |
| `1` a button to pay | `Button`, one of `Methods`, and maybe `Total` and `Currency` |
| `2` a Pix key | One of `Methods`: `{ "Kind": 2, "Name": "…", "Key": "…" }` |
| `3` an order's update | `Ref`, the order's ID, `Status`: `pending`, `confirmed`, `processing`, `shipped`, `out_for_delivery`, `delivered`, `completed`, `canceled`…, and maybe `Paid`: `pending`, `captured` or `failed`. Android doesn't show an update that says `confirmed`, `out_for_delivery`, `delayed`, `failed` or `refunded` |
| `4` a reminder | `Button`, `URL`, and maybe `Title`, `Total` (as it's shown) and `Due` |

| `Kind` of one of `Methods` | Its fields |
| --- | --- |
| `0` a link | `URL` |
| `1` an account | `Bank`, `Name` (whose it is), `Number`, `Account`: `bank_account`, `digital_wallet`, `mobile_money` or `qr_code`, and `NumberKind`: `account_number`, `phone_number`, `email`, `iban`, `qris`… |
| `2` a Pix key | `Name` and `Key` |
| `3` a Pix code | `Name`, `Key` and `Code` |
| `4` a boleto | `Code`, its number |

- Amounts are texts, as people write them: `"49.90"`, `"1.250,50"`, `"Rp 50.000"`. When a `{value}` makes one that isn't an amount, the message isn't sent: the
  flow ends there, and its log says why.
- An account doesn't go beside a Pix key, a Pix code or a boleto, and those three are in `BRL` only.
- WhatsApp may refuse a payment from an account that can't use them; the message then shows as not sent. A button with a link always goes.

## Recipes

Only `blocks` and `links`: put them in [a whole file](#a-whole-file).

**Count something for each person, and tell them.** Two starts; `{points}` is empty for someone who has none, so an `if` looks first.

```json
{
  "blocks": [
    { "id": 1, "kind": "message", "match": "contains", "lines": ["good job"], "where": "groups" },
    { "id": 2, "kind": "set", "save": "points", "text": "1", "how": 1, "keep": 1 },
    { "id": 3, "kind": "message", "match": "command", "lines": [".score"], "from": "everyone" },
    { "id": 4, "kind": "if", "what": "points", "match": "empty" },
    { "id": 5, "kind": "send", "text": "{first}, you have none yet." },
    { "id": 6, "kind": "send", "text": "{first}, you have {points}." }
  ],
  "links": [
    { "from": 1, "to": 2 },
    { "from": 3, "to": 4 },
    { "from": 4, "port": 0, "to": 5 },
    { "from": 4, "port": 1, "to": 6 }
  ]
}
```

**Ask up to 3 times, until it's right.** The wrong way leads back to the `repeat`.

```json
{
  "blocks": [
    { "id": 1, "kind": "message", "match": "command", "lines": [".quiz"], "from": "everyone" },
    { "id": 2, "kind": "send", "text": "What's the capital of Japan? You have 3 tries." },
    { "id": 3, "kind": "repeat", "num": 3 },
    { "id": 4, "kind": "ask", "text": "Try {turn} of 3:", "save": "answer", "unit": 1 },
    { "id": 5, "kind": "if", "what": "answer", "match": "exact", "lines": ["Tokyo"] },
    { "id": 6, "kind": "send", "text": "Right! 🎉" },
    { "id": 7, "kind": "send", "text": "Not {answer}." },
    { "id": 8, "kind": "send", "text": "It was Tokyo." }
  ],
  "links": [
    { "from": 1, "to": 2 },
    { "from": 2, "to": 3 },
    { "from": 3, "port": 0, "to": 4 },
    { "from": 3, "port": 1, "to": 8 },
    { "from": 4, "port": 0, "to": 5 },
    { "from": 5, "port": 0, "to": 6 },
    { "from": 5, "port": 1, "to": 7 },
    { "from": 7, "to": 3 }
  ]
}
```

**Read something from the web, with a word that may be missing.** Both what's missing and a page that doesn't work have an answer.

```json
{
  "blocks": [
    { "id": 1, "kind": "message", "match": "command", "lines": [".country"], "from": "everyone" },
    { "id": 2, "kind": "if", "what": "args", "match": "empty" },
    { "id": 3, "kind": "send", "text": "Which one? For example: .country Japan" },
    { "id": 4, "kind": "web", "text": "https://api.example.com/countries?name={args}", "part": "0.population", "save": "people" },
    { "id": 5, "kind": "code", "text": "return (Number(ctx.vars.people) / 1e6).toFixed(1);", "save": "millions" },
    { "id": 6, "kind": "send", "text": "{args} has {millions} million people." },
    { "id": 7, "kind": "send", "text": "Sorry, I couldn't look that up." }
  ],
  "links": [
    { "from": 1, "to": 2 },
    { "from": 2, "port": 0, "to": 3 },
    { "from": 2, "port": 1, "to": 4 },
    { "from": 4, "port": 0, "to": 5 },
    { "from": 5, "to": 6 },
    { "from": 4, "port": 1, "to": 7 }
  ]
}
```

**Answer at most once an hour, but only at some times.** A `cooldown` would rest after every message, answered or not; code keeps
when it last answered in each chat, and gives an empty text when it's too soon.

```json
{
  "blocks": [
    { "id": 1, "kind": "message", "match": "any", "where": "private" },
    { "id": 2, "kind": "hours", "clock": "22:00", "until": "06:00", "days": 0 },
    { "id": 3, "kind": "code", "text": "const key = \"last \" + ctx.chat.id;\nif (Date.now() - db.get(key, 0) < 3600e3) return \"\";\ndb.set(key, Date.now());\nreturn \"yes\";", "save": "answer_now" },
    { "id": 4, "kind": "if", "what": "answer_now", "match": "exact", "lines": ["yes"] },
    { "id": 5, "kind": "send", "text": "I'm asleep. I'll answer in the morning." }
  ],
  "links": [
    { "from": 1, "to": 2 },
    { "from": 2, "port": 0, "to": 3 },
    { "from": 3, "to": 4 },
    { "from": 4, "port": 0, "to": 5 }
  ]
}
```

## Bigger flows

Games, shops, balances and lists: what several messages or several people share. What to know first:

- **Every message starts a run of its own**, also while others wait: a `wait`, `ask` or `buttons` holds up nobody else, and many
  runs of one flow may be going in a chat. Runs share nothing but `db` and the values a `keep` keeps.
  Saving the flow in the editor ends the runs that wait; `db` stays.
- **Keep what's going on in `db`**, under a key with `ctx.chat.id` (one game for each group), `ctx.sender.id` (one for each person) or
  neither (one for everybody). Read it, look whether this is allowed now, change it, write it back, and say something.
- **Do what needs `await` before the code's first `db`**, or after its last `db.set`. Code reads all of `db` the first time it uses it, and
  `db.set` writes all of it back: what another message changed during an `await` in between would be lost.
- **Commands that share data are easiest in one code block**: one start with all the words in `lines`, code that looks at `ctx.vars.match`
  and returns what to say, and a `send`. If all it does is `return` a text, there's always an answer.
- **An `ask` hears one person only.** When anyone may answer, use a second start (`"match": "any"`, or the words) that looks in `db` whether
  something is open, and leads nowhere when it isn't.
- **A time limit that an answer beats**: a `wait` can't be stopped, so let it end and have code look in `db` whether what it waited for is still
  open. Give each one a number or an ID, kept in `ctx.vars`, or an old `wait` ends the next question.
- **`buttons` has no time limit** to lead anywhere; an `interactive` with `Type` 0 has: `unit`, and its last port. When nothing was pressed by then, its
  buttons do nothing any more. After a press they go on working for a day, so somebody can press an old one again.

**Several commands on one list, and who was mentioned.** `.vote @someone` counts, `.votes` tells.

```json
{
  "blocks": [
    { "id": 1, "kind": "message", "match": "command", "lines": [".vote", ".votes"], "where": "groups", "from": "everyone" },
    { "id": 2, "kind": "code", "text": "const id = ctx.message.message?.extendedTextMessage?.contextInfo?.mentionedJid?.[0];\nconst { participants } = await sock.groupMetadata(ctx.chat.id); // before db: see above\nconst votes = db.get(\"votes \" + ctx.chat.id, {}); // name and count, by person\nif (ctx.vars.match.toLowerCase() === \".votes\") {\n  const list = Object.values(votes).sort((a, b) => b.count - a.count);\n  return list.map((v) => v.name + \": \" + v.count).join(\"\\n\") || \"No votes yet.\";\n}\nif (!id) return \"Mention who you vote for: .vote @someone\";\nconst member = participants.find((p) => [p.id, p.lid, p.phoneNumber].includes(id));\nif (!member) return \"They aren't in this group.\";\nconst v = votes[member.id] ?? { count: 0 };\nvotes[member.id] = { name: member.name, count: v.count + 1 };\ndb.set(\"votes \" + ctx.chat.id, votes);\nreturn \"A vote for \" + member.name + \"!\";", "save": "answer" },
    { "id": 3, "kind": "send", "text": "{answer}" }
  ],
  "links": [
    { "from": 1, "to": 2 },
    { "from": 2, "to": 3 }
  ]
}
```

The code, as it reads without JSON's `\n` and `\"`:

```js
const id = ctx.message.message?.extendedTextMessage?.contextInfo?.mentionedJid?.[0];
const { participants } = await sock.groupMetadata(ctx.chat.id); // before db: see above
const votes = db.get("votes " + ctx.chat.id, {}); // name and count, by person
if (ctx.vars.match.toLowerCase() === ".votes") {
  const list = Object.values(votes).sort((a, b) => b.count - a.count);
  return list.map((v) => v.name + ": " + v.count).join("\n") || "No votes yet.";
}
if (!id) return "Mention who you vote for: .vote @someone";
const member = participants.find((p) => [p.id, p.lid, p.phoneNumber].includes(id));
if (!member) return "They aren't in this group.";
const v = votes[member.id] ?? { count: 0 };
votes[member.id] = { name: member.name, count: v.count + 1 };
db.set("votes " + ctx.chat.id, votes);
return "A vote for " + member.name + "!";
```

**The first to answer, within a time.** `.giveaway a book` gives it to whoever writes "me" first, and ends after a minute.

```json
{
  "blocks": [
    { "id": 1, "kind": "message", "match": "command", "lines": [".giveaway"], "where": "groups", "from": "everyone" },
    { "id": 2, "kind": "code", "text": "const key = \"giveaway \" + ctx.chat.id;\nif (db.get(key)) return \"busy\";\ndb.set(key, ctx.key.id); // which one is open\nctx.vars.which = ctx.key.id;\nreturn \"open\";", "save": "state" },
    { "id": 3, "kind": "if", "what": "state", "match": "exact", "lines": ["busy"] },
    { "id": 4, "kind": "send", "text": "There's one going on already." },
    { "id": 5, "kind": "send", "text": "🎁 {args}! The first to write \"me\" gets it." },
    { "id": 6, "kind": "wait", "num": 1, "unit": 1 },
    { "id": 7, "kind": "code", "text": "const key = \"giveaway \" + ctx.chat.id;\nif (db.get(key) !== ctx.vars.which) return \"taken\";\ndb.delete(key);\nreturn \"nobody\";", "save": "end" },
    { "id": 8, "kind": "if", "what": "end", "match": "exact", "lines": ["nobody"] },
    { "id": 9, "kind": "send", "text": "Nobody wanted {args}." },
    { "id": 10, "kind": "message", "match": "exact", "lines": ["me"], "where": "groups", "from": "everyone" },
    { "id": 11, "kind": "code", "text": "const key = \"giveaway \" + ctx.chat.id;\nif (!db.get(key)) return \"\";\ndb.delete(key);\nreturn \"won\";", "save": "result" },
    { "id": 12, "kind": "if", "what": "result", "match": "exact", "lines": ["won"] },
    { "id": 13, "kind": "send", "text": "It's yours, {mention}!" }
  ],
  "links": [
    { "from": 1, "to": 2 },
    { "from": 2, "to": 3 },
    { "from": 3, "port": 0, "to": 4 },
    { "from": 3, "port": 1, "to": 5 },
    { "from": 5, "to": 6 },
    { "from": 6, "to": 7 },
    { "from": 7, "to": 8 },
    { "from": 8, "port": 0, "to": 9 },
    { "from": 10, "to": 11 },
    { "from": 11, "to": 12 },
    { "from": 12, "port": 0, "to": 13 }
  ]
}
```

More whole files are in [flows](flows): a game with buttons, stickers from photos, a welcome, links that get people removed, and the weather.

## Before you import it

- Every block but the starts has a wire leading to it, and every start one leading on.
- Every port that matters has a wire, and no port has two. For `choose` and `interactive`, count the last one: otherwise, or no answer.
- What a text calls `{like_this}` is in the table of [values](#values), or the `save` of a block before it.
- `save` and `what` have no braces.
- Every start with `"match": "command"` has `"from": "everyone"`, or nothing happens when you write it yourself.
- After importing, choose what files leave out: the chat of a `clock`, `forward` or `send` with `to` 2, the file of a `file`, the snippet of a
  `snippet`. Until then the flow can't be turned on; the block says what it needs.
- An imported flow is off. **Try it** plays it in a made-up chat, and the switch beside **Save** turns it on.
