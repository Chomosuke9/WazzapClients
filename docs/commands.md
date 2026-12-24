# Writing your own slash commands

A command is a JavaScript file (`.js`). Turn on **Settings > Extra features > Slash
commands**, add the file under **Your commands** there, and it's in the `/` picker. A
command can do anything with your account, so look inside a file before you add it: what it
does is your responsibility. The app keeps a copy, so add the file again after changing it.
Examples are in [`commands/`](commands).

This page assumes you know [Baileys](https://github.com/WhiskeySockets/Baileys). If you do,
read [what differs from it](#what-differs-from-baileys) before porting anything.

Any editor will do. In VS Code, put [`wazzap.d.ts`](commands/wazzap.d.ts) beside your file
and start the file with `/// <reference path="wazzap.d.ts" />`: it then completes
everything below.

## A template

```js
command({
  name: "order",
  description: "Sends an order",
  options: [
    { type: "number", name: "qty", required: true, min: 1, max: 99 },
    { type: "text", name: "item", required: true },
  ],
  text: "*Order*\n{qty} × {item}",
});
```

`{option}` is filled in, as are `{name}`, `{first}`, `{chat}`, `{me}`, `{quote}`,
`{greeting}`, `{date}`, `{time}` and `{day}`, the variables snippets have. An option wins
over a variable of the same name, and one left out is empty. `\{` writes a brace (in a
JavaScript string, `"\\{"`); anything else in braces is sent as it is.

## A script

```js
command({
  name: "roll",
  description: "Rolls a die",
  async run(ctx) {
    await ctx.send(`🎲 ${1 + Math.floor(Math.random() * 6)}`);
  },
});
```

`command()` takes `name` (lowercase letters, digits and `_`, at most 24, and not one of the
app's own), `description`, `options`, `text` or `run`, `group` (only in groups) and `admin`
(only where you're an admin). All but `options`, `group` and `admin` are required, and any
other key is an error.

| Option | Value in `ctx.args.<name>` |
| --- | --- |
| `{ type: "text" }` | The rest of the line; must be last |
| `{ type: "number", min, max }` | A whole number; `min` is 0 unless you give it |
| `{ type: "choice", choices }` | One of `choices`: 1 to 25 words without spaces |
| `{ type: "member", multiple }` | A member, or a list of them with `multiple`; groups only |

One left out is `null`, or `[]` with `multiple`. Each has a `name`, and may have a
`description` and `required`; the required ones come first, and there are at most 10. A
member has `id`, `name`, `mention` (put it in a message to mention them), `admin` and `me`.

| `ctx` | |
| --- | --- |
| `await ctx.send(text)` | Sends a message in this chat, as a reply if you were replying, and gives it; at most 64 KB |
| `await ctx.members()` | The group's members |
| `await ctx.ask(text, buttons)` | Shows a note with 1 to 5 buttons; the one clicked, or `null` when dismissed |
| `await ctx.readFile(file, encoding)` | What a file from `sock.pickFile()` holds, at most 256 MB: a `Uint8Array`, or text with `"base64"` or `"utf8"` |
| `await ctx.note(text)` | Shows a note only you see |
| `await ctx.copy(text)` | Puts text on the clipboard |
| `ctx.quoted` | The message you reply to (`text`, `sender`, `fromMe`...), or `null` |
| `ctx.chat` | `id`, `name` and `group` |

There are also `await sleep(ms)`, `setTimeout`, `clearTimeout` and `console.log`, whose lines
show in a note once the command ends. `await` everything that has it above: an error then
says its line, and `try { ... } catch (e) { ... }` catches it.

## The language

The engine is [goja](https://github.com/dop251/goja), not Node: modern JavaScript, `async`
and `await`, private fields, `BigInt`, `Proxy` and Unicode regular expressions included. It
doesn't have:

- `await` outside a function, or async generators (`async function*`).
- Files, the network and other programs: no `fs`, `fetch` or `child_process`. A [bot](bots.md#javascript-bots) has them.

What it has besides: `Buffer`, `crypto`, `URL`, `atob`, `TextEncoder`, `structuredClone`, `setInterval`,
`AbortController`, and `Intl` and `toLocaleString` in Indonesian, English, Spanish, Portuguese and German.
`require` and `import` give `baileys`, `crypto`, `events`, `stream`, `util` and other modules that need nothing else.

## The whole account: `ctx.sock`

`ctx.sock` has Baileys' names, and can do nearly anything you can.

```js
async run(ctx) {
  const { sock, chat } = ctx;
  const m = await sock.sendMessage(chat.id, { text: "Hi @628123", mentions: ["628123@s.whatsapp.net"] });
  await sock.sendMessage(chat.id, { react: { text: "🔥", key: m.key } });
  await sock.relayMessage(chat.id, { extendedTextMessage: { text: "raw" } }, { quoted: m });
}
```

All but `user` need `await`.

| | |
| --- | --- |
| `sendMessage(jid, content, { quoted })` | Sends a message (below) and gives it once WhatsApp has it. `react`, `edit`, `delete` and `pin` give the message they were done to |
| `relayMessage(jid, message, { quoted, messageId, additionalNodes, additionalAttributes, statusJidList, ephemeralExpiration, groupStatus })` | Sends any `waE2E.Message`, in Baileys' spelling or whatsmeow's; bytes are base64 or a `Uint8Array` |
| `getMessage(message)` | A message's raw protobuf, as JSON has it |
| `fetchMessages(jid, limit)` | A chat's newest stored messages, oldest first: 20, or `limit` |
| `chats()`, `contacts()`, `user` | Your chats, your contacts, and you (`id`, `lid`, `name`) |
| `onWhatsApp(...phones)` | `[{ jid, exists, name }]`, one number after another |
| `pickFile(title)` | Asks you for a file to send or to read (`ctx.readFile`), or `null` |
| `readMessages(keys)` | Marks the chats they're in as read; takes jids too |
| `chatModify(changes, jid)` | `{ archive: true }`, `pin`, `markRead`, `mute` (milliseconds, or until when; `-1` for good, `null` to unmute), `star`, `clear`, `delete` and `deleteForMe` |
| `star(jid, messages, star)` | Stars messages |
| `updateBlockStatus(jid, action)` | `"block"` or `"unblock"` |
| `groupMetadata(jid)` | `id`, `subject`, `desc`, `owner`, `announce`, `restrict`, `creation`, `size`, `joinApprovalMode`, `memberAddMode`, `ephemeralDuration`, `participants` |
| `groupParticipantsUpdate(jid, participants, action)` | `"add"`, `"remove"`, `"promote"` or `"demote"`; gives `[{ jid, name, status, error }]` |
| `groupUpdateSubject(jid, text)`, `groupUpdateDescription(jid, text)` | |
| `groupSettingUpdate(jid, setting)` | `"announcement"`, `"not_announcement"`, `"locked"`, `"unlocked"` |
| `groupInviteCode(jid)`, `groupRevokeInvite(jid)`, `groupLeave(jid)` | |
| `downloadMedia(message)` | What a message's file holds |
| Baileys' others | Making and joining groups, communities, channels, your profile and privacy, receipts, raw nodes (`query`): see [every function of `sock`](bots.md#every-function-of-sock) |

`sendMessage`'s content is one of these:

| Content | |
| --- | --- |
| `{ text }` | With `mentions` (a list of jids) and `viewOnce` |
| `{ image: file }`, `video`, `audio`, `document` | A file from `pickFile()`, or bytes. `caption` and `mentions` with all but `audio`; `viewOnce` with `image` and `video`; `gifPlayback` with `video`; `ptt` with `audio`; and what Baileys lets you say of a file: `mimetype`, `fileName`, `seconds`, `pageCount`, `jpegThumbnail`... |
| `{ sticker: message }` | A sticker that was sent before, or a picture's bytes, with a `sound` (Opus in OGG, or an MP4) |
| `{ react: { text: "🔥", key: m.key } }` | Empty text takes it back |
| `{ edit: m.key, text }`, `{ delete: m.key }` | `edit` takes `mentions`; `delete` is for everyone |
| `{ forward: message }` | |
| `{ poll: { name, values, selectableCount } }` | 2 to 12 values; one answer only if `selectableCount` is 1 |
| `{ location: { degreesLatitude: -6.2, degreesLongitude: 106.8 } }` | |
| `{ contacts: [jid, ...] }` | |
| `{ pin: m.key, type: 1, time: seconds }` | `type` 2 unpins; 7 days unless you give `time` |
| Buttons, lists, cards, albums, events and their answers, sticker packs, chat themes, `contextInfo`... | As [bots](bots.md#baileys-bots) send them |

A message has `key` (`remoteJid`, `id`, `fromMe`, `participant`), `text`, `sender`,
`senderId`, `fromMe`, `time` (Unix seconds), `media` and `fileName`. `media` is `""`,
`"image"`, `"video"`, `"gif"`, `"ptt"`, `"audio"`, `"document"`, `"sticker"`, `"location"`,
`"contact"`, `"poll"`, `"event"` or `"stickerPack"`. A view once message's `text` is empty.
Where a message is wanted, its key does too.

## What differs from Baileys

- **No events.** A command runs when you type it, and ends: nothing comes from `sock.ev`. `logout` fails.
- **Messages aren't `WAMessage`s.** They have the fields above, not `message`, `pushName` or
  `messageTimestamp`. `getMessage` gives the protobuf, whose enums are names (`"REVOKE"`),
  64-bit numbers strings and bytes base64. `relayMessage` takes those back as they are, and
  enums as numbers too.
- **`relayMessage` gives a message**, where Baileys gives the ID: it's `.key.id`, even of one
  without a bubble, such as an album's header. `messageId` is 1 to 64 printable characters, no spaces.
- **Media is a file from `pickFile()`, or bytes**: no path or `{ url }` but a `data:` one, as a command opens
  nothing by itself. The app works out the type and thumbnail. A key that isn't Baileys' is an error, which finds typos.
- **`contacts` is a list of jids** too, besides Baileys' vCards.
- **Failures.** What can't be done throws, a message that couldn't be sent too ("it wasn't sent",
  and why), though it stays in the chat, marked as failed. `readMessages` does nothing offline. In ghost
  mode sends, reactions, edits, deletes and pins throw; group changes don't.
- **Fields a message doesn't have** are left out of what's relayed, as Baileys does, and a note says which.
  A kind of message that doesn't exist is an error.
- **LIDs.** A chat with a person has their LID as its `id` and `remoteJid` when it's known,
  and a member's `id` often is one. Functions take either form, but comparing with a
  `@s.whatsapp.net` jid is false for the same person: run the number through `onWhatsApp`, or
  use `user.lid` besides `user.id` for yourself. Neither of those has a device part.
- **`key.participant`** is there in chats with a person too.
- **`onWhatsApp`** gives numbers that aren't on WhatsApp too, with `exists: false` and `jid: null`.
- **`readMessages`** reads whole chats, as the app does.
- **`groupParticipantsUpdate`** gives `status` `"200"` or `"error"`, and why in `error`.
- **`chatModify`** needs no `lastMessages`.
- **A key is enough** to react to, edit, delete or pin a message that isn't stored here. Quoting or forwarding
  one takes the message, not just its key.
- **An edit** is only of a message of yours, at most 15 minutes old.
- **Posts for a channel's subscribers only** (`newsletterSubscriberOnly`) can't be sent, and `relayMessage` can't send
  to one device (`participant`). Both throw, and send nothing.
- **`status@broadcast`** isn't a chat here, but it's sent to: a status goes to `statusJidList`, or else to the
  audience chosen in Status privacy.

## Group statuses

```js
const s = await sock.sendMessage(groupJid, { text: "Hi" }, { groupStatus: true });
await sock.sendMessage(groupJid, { delete: s.key });
```

`relayMessage` takes `groupStatus` too, or a `groupStatusMessageV2`. The app adds the `is_group_status` meta node, the message secret and the `contextInfo` a
status needs, and keeps it with the statuses rather than among the chat's messages. `delete`
also takes back someone else's where you're an admin. Don't relay a bare `protocolMessage`
REVOKE for one: WhatsApp takes it for a chat message's, and the status stays up.

## Limits

Nothing counts what a run sends or asks for, or how long it takes. While it goes on, a note in the
chat has **Stop**, and closing the window stops it too. Sending a lot can get your account banned; that's up to you.
What's left:

- A file is at most 4 MB, and what it does as it's read, outside `run`, takes at most 10 seconds.
- A run that adds more than 512 MB to the app's memory is stopped, and a regular expression fails after
  searching for 5 seconds. Both say so in the chat.

Scripts reach no network but WhatsApp, and no files but those you pick: `pickFile` gives a file's name, never its path.