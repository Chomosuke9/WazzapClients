# Bot builder

A bot does something when a message arrives: it answers, reacts, sends a file or runs your
code. It answers from your own account, on this computer, while the app runs (with the window
closed too). Find it in **Settings > Extra features > Bot builder**. Nothing runs until **Run
bots** is on; saving your first bot turns it on.

There are three kinds:

- a **rule** is a form, without code;
- a **flow** is drawn: blocks on a canvas, connected by wires, also without code;
- a **JavaScript bot** is a script that can do anything. You write it in the app or import a
  file, such as a bot written for [Baileys](https://github.com/WhiskeySockets/Baileys).

> WhatsApp can restrict accounts that send many automatic messages. Keep bots to people who
> expect an answer.

## Rules

| Part | Choices |
| --- | --- |
| **When a message** | contains your words, is exactly them, starts with them, is a command (`!menu`), fits a regular expression, or is any message. Several lines mean "or" |
| **Where** | every chat, private chats, groups, or chats you choose |
| **Who writes it** | others, only you, or everyone |
| **Then rest in that chat for** | how long it stays quiet in a chat after it answered there |
| **Do this** | steps, one after another: reply, send a message, react, send a file, send a [snippet](extra-features.md#snippets), wait (showing "typing…"), mark as read, run JavaScript |

Messages take these variables: `{name}`, `{first}`, `{mention}`, `{text}` (the whole
message), `{args}` (what follows the words), `{arg1}`, `{arg2}`…, `{match}`, `{chat}`,
`{me}`, `{time}`, `{date}`, `{day}` and `{greeting}`.

The right side of the builder tries the rule: type what someone could write, and it shows what
the bot would do. Nothing is sent and no code runs there.

A **Run JavaScript** step is the body of an async function with `ctx`, `sock` and `require`,
the same as in a [JavaScript bot](#the-bot-helper):

```js
const res = await fetch("https://example.com/stock/" + ctx.args[0]);
await ctx.reply(await res.text());
```

A rule answers as often as it's asked, unless you give it a rest. Two bots can then answer each
other without end, and WhatsApp may ban an account that sends too much. A rule never answers a bot's own messages, and
leaves messages alone that are over 5 minutes old, came to a channel or a status, or came
while [`/ghost`](extra-features.md#slash-commands) is on.

## Flows

**New flow** opens an example to change, or start from empty. Drag blocks from the left onto the
canvas and pull wires from a block's dots to what comes next. A block with several ways on has a
dot for each: one for every button, for Yes and for No, for an answer and for none. Click a block to
fill it in on the right. A block that still needs something says so.

**Save** keeps the flow, and the switch beside it turns it on. A flow that can't run yet is saved
too, but stays off. Closing the editor without saving keeps your changes until the app closes. With
nothing selected, the right side shows what the flow did lately.

| Blocks | |
| --- | --- |
| **Start** | Message (with a rule's choices), Someone joins, Someone leaves, Someone reacts (to a message of yours), At a time |
| **Send** | Send message (to the chat, to them in private, or to another chat), Send buttons, Interactive message, Send file, React, Send poll, Send snippet, Forward |
| **Decide** | Ask and wait (for anything, or a number, email, phone number or link), If / Otherwise, Choose a way, Wait, Check the time, Repeat, Pick at random |
| **Values and code** | Set a value (or count, for this time, a person, a chat or the whole bot), Get from the web, Run JavaScript |
| **The chat** | Mark as read, Delete their message, Manage the group |

### Flows as files

**Export**, at the top of the editor, saves a flow to Downloads as a `.flow.json` file, and **Export all flows**, under
Your bots, saves them all to a zip. **Import flows** takes such files, several at once, or a zip of them.

- What's imported comes switched off. One flow opens in the editor; several are listed under Your bots.
- Before importing, the app says what the flows can do: run JavaScript, which sites they open, and whether they delete
  messages or change groups. JavaScript in a flow can do all a bot can, so only import flows you trust.
- A file has the blocks and wires alone. What the flow remembers isn't in it, nor are the chats, files and snippets
  chosen in it: those blocks ask for them again.
- Whatever is written in a block is in the file, keys in code or addresses too. Look before you share one.
- A flow that's here already isn't added twice, and another with the same name gets a number.
- A flow's file is at most 4 MB, a zip 32 MB and 200 flows. Other files in a zip are left out.

### Flows to import

[docs/flows](flows) has a few to begin with, a file each, and [all of them in a zip](flows/all-flows.zip).

| | |
| --- | --- |
| **Suit** | `.suit`, rock, paper, scissors with buttons, which counts each person's wins |
| **Photo to sticker** | `.s`, a sticker of a photo |
| **Welcome and goodbye** | greets who joins a group, and says goodbye to who leaves |
| **Anti group links** | deletes links to other groups, and removes who sends a third one; it needs you to be an admin |
| **Cuaca** | `.cuaca Bandung`, the weather, from wttr.in |
| **Kora** | an assistant |

[Kora](flows/kora-asisten-pintar.flow.json) is an assistant of 43 blocks that takes plain
sentences, slang and typos included, and several requests at once: `kora makan siang 25rb terus ingatkan aku besok jam 7
bayar listrik dan besok hujan nggak?`. It keeps track of money (categories, limits, reports), reminds, remembers what
it's told, keeps lists, does sums, and looks up the weather (Open-Meteo), exchange rates (open.er-api.com) and Wikipedia.
In private it listens to what comes next for a few minutes, so `kalau Surabaya?` or `eh jam 8 aja` is enough; in a group
it answers when it's called. No AI service is behind it. Anyone who writes "kora" to you gets an answer from your account,
unless its Message block is set to you alone.

They speak Indonesian. Commands begin with a dot or a slash, and anyone may use them, you too, unless the
start says otherwise. Those from the web send what's asked for to the site named.

### Interactive messages in a flow

An **Interactive message** block opens the [Interactive message builder](interactive-builder.md):
buttons, lists, carousels, offers, location requests and templates, with its preview and which
WhatsApp apps show them. Each quick reply, each row of a list and each location request gets a way
on of its own, and one more is for no answer. Links, codes and calls answer nothing, so a message
that has only those goes on at once. Renaming or taking out a button leaves the other wires alone.

Buttons lead on for 24 hours, and each may be pressed again. In a group anyone may press them.

### Values

Besides a rule's variables, a flow's texts take what its blocks kept: `{answer}` of an Ask and wait,
`{result}` of a page, whatever a Set a value names, `{button}` (what was pressed), `{emoji}` (a
reaction), `{turn}` (of a Repeat), and `{lat}`, `{lng}`, `{place}` and `{map}` of a location sent.
A Set a value can also **pick at random** from a list, one choice a line, or make a **random
number**, like `1 to 100`. JavaScript has them all in `ctx.vars`, and may change them:

```js
ctx.vars.total = Number(ctx.vars.cups) * 3;
return "$" + ctx.vars.total;
```

Only what the code returns is kept: without `return` the value stays empty. A value that nothing
gave on the way taken is left out of a message, and the flow's log says so. The editor points out
code that returns nothing, and names no block before gives.

### Trying and running

**Try it** is a made-up chat that follows the wires, and lights up the block it's at. Code runs there
and web addresses are opened, for real: a page that takes an order gets one. The account isn't: what
the code sends shows in that chat alone, a group has made-up members, and the rest of `sock`
(changing groups, contacts, your messages) fails, saying so. What `db` holds starts as the bot has it, and is dropped afterwards. An error stops
the flow, with its line.

A flow that waits goes on after the app restarts. Saving a flow ends the conversations it was in the
middle of. Nothing limits how often a flow answers, how many blocks it goes through or how many
conversations wait. One that leads back to itself goes on until you turn it off; its log says so after
1000 blocks without waiting for anyone. An At a time the app was closed for still runs within 10 minutes.

## JavaScript bots

**A bot isn't held back by anything.** It can read and send all your messages, read and change
your files, use the internet and run programs. Look inside a file before importing it. (Your
own [slash commands](commands.md) differ: they have the account, but no files or network.)

The app runs JavaScript with [goja](https://github.com/dop251/goja), without Node.js. It keeps a
copy of an imported file: click **Reload file** after changing it. The console beside the code
shows what the bot prints and its errors, with their line.

### The bot helper

```js
bot.prefix = ["!", "."]; // what commands start with

bot.command(["ping", "p"], (ctx) => ctx.reply("pong"));

bot.command("say", (ctx) => ctx.send(ctx.rest)); // !say hello there

bot.hears(/^order (\d+)/i, (ctx) => ctx.reply("Ordering " + ctx.match[1]));

bot.on("message", async (ctx) => {
  if (ctx.message.media === "image") await ctx.react("📸");
});
```

| `ctx` | |
| --- | --- |
| `text`, `command`, `args`, `rest`, `match` | the message, and what matched |
| `message`, `key`, `quoted` | the whole message, as Baileys gives it, and the one it replies to |
| `chat` | `id`, `name`, `group` |
| `sender` | `id`, `name`, `me` |
| `reply(x)`, `send(x)` | `x` is a text or any Baileys content, like `{ image: { url: "cat.jpg" } }` |
| `react(emoji)`, `typing()`, `read()` | |
| `download()` | the message's file, as a Buffer |
| `sock` | Baileys' socket |

Your own messages run no commands unless `bot.self = true`.

`db.get(key, fallback)`, `db.set(key, value)`, `db.has`, `db.delete`, `db.all` and `db.clear`
remember things between runs, in `db.json` of the bot's folder.

### Baileys bots

```js
const { default: makeWASocket, useMultiFileAuthState } = require("@whiskeysockets/baileys");

async function start() {
  const { state, saveCreds } = await useMultiFileAuthState("auth");
  const sock = makeWASocket({ auth: state });
  sock.ev.on("creds.update", saveCreds);
  sock.ev.on("messages.upsert", async ({ messages, type }) => {
    const m = messages[0];
    if (type !== "notify" || m.key.fromMe) return;
    if (m.message?.conversation === "!ping") {
      await sock.sendMessage(m.key.remoteJid, { text: "pong" }, { quoted: m });
    }
  });
}
start();
```

`makeWASocket` gives the account the app is linked with: there's no QR code, and the auth state
is a stand-in. `import` works like `require`, and the names of Baileys' forks give the same.

**Sending.** `sendMessage` takes what Baileys' does: text and media (a Buffer, `{ url }`, a stream or
a path, with `ptt`, `ptv`, `gifPlayback`...), albums, polls and quizzes, events, contacts, locations, group
invites, `contextInfo` (`externalAdReply`, `forwardedNewsletterMessageInfo`...), `mentionAll`, edits,
pins and `scheduledTimestamp`. Buttons, lists and carousels go in Baileys' form (`interactive`,
`replyButtons`, `list`) or the forks' (`interactiveButtons`, `buttons`, `templateButtons`, `sections`,
`cards`, `nativeFlow`), all as what WhatsApp shows today. `quoted` may be a message you made up, and
`status@broadcast` takes `statusJidList`, `backgroundColor` and `font`: without `statusJidList` a status
goes to the audience chosen in Status privacy.

**Messages of your own making.** `proto` has every type and enum, with `create`, `fromObject`, `encode`
and `decode`; `generateWAMessageFromContent`, `generateWAMessageContent`, `prepareWAMessageMedia` and
`relayMessage` (with `messageId`, `additionalNodes` and `statusJidList`) work as they do there.

**Events.** `connection.update`, `messages.upsert` (statuses, reactions and protocol messages too),
`messages.update` (edits, deletes, receipts and poll votes, for `getAggregateVotesInPollMessage`),
`messages.delete`, `messages.reaction`, `message-receipt.update`, `presence.update`, `call`,
`group-participants.update`, `groups.update`, `groups.upsert`, `group.join-request`, `contacts.update`,
`contacts.upsert`, `chats.update`, `chats.delete`, `blocklist.update`, and `ev.process`. History (`messaging-history.set`) and
`creds.update` never come. `sock.ws.on("CB:…")` hears the raw nodes, and `sock.query` and `sock.sendNode` send them.

**The rest of `sock`.** Groups (`groupCreate`, `groupAcceptInvite`, `groupRequestParticipantsList`...), communities,
channels, your profile and privacy, `rejectCall`, `fetchStatus`, `getBusinessProfile`, `sendReceipts` and more: about
125 of the 160 functions Baileys documents. The others (labels, quick replies, usernames, a business's own
catalog) fail saying that they aren't in this app. `logout` and `requestPairingCode` fail on purpose.

What still differs:

- **Who a message is from.** Most bots compare that with phone numbers, so the socket
  `makeWASocket` gives names people by their number's jid when it's known, with the LID beside it (`remoteJidAlt`,
  `participantAlt`, a member's `lid`). The global `sock` and `ctx` name them by LID, as the app does. Every
  function takes either.
- **A send resolves once it's queued**, not once WhatsApp has it.
- `relayMessage` can't send to one device (`participant`).
- `profilePictureUrl` gives a `data:` URL, which `sendMessage` and `fetch` take.
- `readMessages` reads whole chats, as the app does.

### What it has of Node

- `require` of your own files, JSON and `node_modules`, starting at the bot's folder (**Open its
  folder**). An imported file starts where that file is. A file taken out of `require.cache` is read again.
- `fs` (streams and `watchFile` too), `fs/promises`, `path`, `os`, `child_process` (`exec`, `execFile`, `spawn` and their `Sync`s), `crypto`
  (hashes, HMAC, AES, PBKDF2, random), `stream`, `http` and `https` (requests, and `http.createServer`), `zlib`, `events`,
  `util`, `buffer`, `url`, `querystring`, `readline`, `timers`, `assert`, `perf_hooks`, `process`.
- `fetch`, `FormData`, `Blob`, `AbortController`, `Buffer`, `setInterval`, `structuredClone`, `performance`, and `Intl` and
  `toLocaleString` in Indonesian, English, Spanish, Portuguese and German.
- Small stand-ins for the packages bots load most, used unless the real one is in `node_modules`: `axios`, `node-fetch`,
  `form-data`, `express`, `moment` and `moment-timezone`, `node-cron`, `node-schedule`, `node-cache`, `file-type`, `mime-types`,
  `dotenv`, `lowdb`, `uuid`, `chalk` and others that color text, `pino`, `@hapi/boom` and `qrcode-terminal`.

Not there: native modules (`sharp`, `canvas`, `better-sqlite3`), raw sockets (`net`, `ws`), workers, async generators
(`async function*`) and TypeScript. A program can stand in for some, run with `child_process`, such as `ffmpeg` or `python`.

### Limits

Nothing counts messages, calls or time, in rules, flows and scripts alike. What's left keeps the app
itself alive, and says so in the log:

- A script that adds more than 512 MB to the app's memory is stopped, and a regular expression fails
  after searching for 5 seconds: once begun, nothing else can stop one. Your own slash commands have
  these two limits as well.
- A script that runs a minute without waiting for anything goes on, and the log says so. Turning the
  bot off stops it.
- 10,000 events may wait for a script that's busy; those after them pass it by.
- A response of `fetch` holds at most 256 MB, and a bot's file 4 MB. Files over 64 KB can't be
  edited in the app.
- Messages that came while the app was closed arrive with type `append`, and run no commands.
- An account that isn't open in the window runs its bots only while it's connected in the
  background (**Settings > Account**).

Logging out turns the bots off and keeps them.
