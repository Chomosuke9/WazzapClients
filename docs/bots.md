# Bot builder

A bot does something when a message arrives: it answers, reacts, sends a file or runs your
code. It answers from your own account, on this computer, while the app runs (with the window
closed too). Find it in **Settings > Extra features > Bot builder**. Nothing runs until **Run
bots** is on; saving your first bot turns it on.

With an account that is [linked on another computer](../README.md#use-it-from-another-computer), such
as a headless server, the Bot builder makes and changes the bots of that computer, which is where they
run, their code included. See [Bots on another computer](#bots-on-another-computer).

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

[Drawing a flow](drawing-flows.md) goes through a first flow step by step, and says which block does what. To write
one as a file instead, by hand or with an AI, see [Writing a flow as a file](flows.md): it lists every block with its fields.

| Blocks | |
| --- | --- |
| **Start** | Message (with a rule's choices), Someone joins, Someone leaves, Someone reacts (to a message of yours), At a time |
| **Send** | Send message (to the chat, to them in private, or to another chat), Send buttons, Interactive message, Send file, React, Send poll, Send snippet, Forward |
| **Decide** | Ask and wait (for anything, or a number, email, phone number or link), If / Otherwise, Choose a way, Wait, Check the time, Repeat, Pick at random |
| **Values and code** | Set a value (or count, for this time, a person, a chat or the whole bot), Get from the web, Run JavaScript |
| **The chat** | Mark as read, Delete their message, Manage the group |

### Flows as files

What's inside one is in [Writing a flow as a file](flows.md).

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
| [**Rock paper scissors**](flows/rock-paper-scissors.flow.json) | `.rps`, a game with buttons, which counts each person's wins |
| [**Photo to sticker**](flows/photo-to-sticker.flow.json) | `.s`, a sticker of a photo |
| [**Welcome and goodbye**](flows/welcome-and-goodbye.flow.json) | greets who joins a group, and says goodbye to who leaves |
| [**Anti group links**](flows/anti-group-links.flow.json) | deletes links to other groups, and removes who sends a third one; it needs you to be an admin |
| [**Weather**](flows/weather.flow.json) | `.weather London`, the weather, from wttr.in |

Commands begin with a dot or a slash, and anyone may use them, you too, unless the start says otherwise. Weather
sends the city asked for to wttr.in.

### Interactive messages in a flow

An **Interactive message** block opens the [Interactive message builder](interactive-builder.md):
buttons, lists, carousels, offers, forms and payments, with its preview and which
WhatsApp apps show them. Each quick reply and each row of a list gets a way
on of its own, and one more is for no answer. Links, codes and calls answer nothing, so a message
that has only those goes on at once. Renaming or taking out a button leaves the other wires alone.

A **form** asks up to three steps of questions in one message. The flow waits until it's sent back,
and keeps each answer under a name of its own, which the builder shows beside the question: write
`{address}` in a later block. `{text}` has all the answers at once. In a group, phones send the answers
to you in private and WhatsApp Web to the group. The flow takes both, and goes on in the group: to answer someone alone, send to **Them, in private**. A **payment** can't be answered:
WhatsApp doesn't say whether anyone paid, so the flow goes on at once.

Buttons lead on for 24 hours, and each may be pressed again. In a group anyone may press them.

### Values

Besides a rule's variables, a flow's texts take what its blocks kept: `{answer}` of an Ask and wait,
`{result}` of a page, whatever a Set a value names, `{button}` (what was pressed), `{emoji}` (a
reaction), `{turn}` (of a Repeat), each answer to a form by its name, and `{lat}`, `{lng}`, `{place}` and `{map}` of a location sent.
A Set a value can also **pick at random** from a list, one choice a line, or make a **random
number**, like `1 to 100`. JavaScript has them all in `ctx.vars`, and may change them:

```js
ctx.vars.total = Number(ctx.vars.cups) * 3;
return "$" + ctx.vars.total;
```

The value the block names is what the code returns: without `return` it stays empty. A value that nothing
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
a path, with `ptt`, `ptv`, `gifPlayback`, `mimetype`, `seconds`, `jpegThumbnail`...), stickers with a `sound`,
sticker packs, albums, polls, quizzes and polls of images, events with their answers and edits (`eventResponse`, `eventEdit`),
contacts, locations and requests for one, group invites, `chatTheme`, `contextInfo` (`externalAdReply`,
`forwardedNewsletterMessageInfo`...), `mentionAll`, edits, pins and `scheduledTimestamp`. Buttons, lists and carousels go in Baileys' form (`interactive`,
`replyButtons`, `list`) or the forks' (`interactiveButtons`, `buttons`, `templateButtons`, `sections`,
`cards`, `nativeFlow`), all as what WhatsApp shows today. `quoted` may be a message you made up, and
`status@broadcast` takes `statusJidList`, `backgroundColor` and `font`: without `statusJidList` a status
goes to the audience chosen in Status privacy. `statusMentions` (at most 5) tells people and groups of a status that mentions
them, and `groupStatus` posts to a group's status. A broadcast list (`…@broadcast`) needs its people in `statusJidList`:
WhatsApp tells linked devices nothing of them.

`sendMessage` and `relayMessage` answer once WhatsApp has the message, and throw when it couldn't be sent, so editing it or
deleting its file right after works.

**Messages of your own making.** `proto` has every type and enum, with `create`, `fromObject`, `encode`
and `decode`; `generateWAMessageFromContent`, `generateWAMessageContent`, `prepareWAMessageMedia` and
`relayMessage` (with `messageId`, `additionalNodes`, `additionalAttributes`, `statusJidList` and `groupStatus`) work as they do
there. A field a message doesn't have is left out, and the bot's log says which.

**Events.** `connection.update`, `messages.upsert` (statuses, reactions and protocol messages too),
`messages.update` (edits, deletes, receipts and poll votes, for `getAggregateVotesInPollMessage`),
`messages.delete`, `messages.reaction`, `message-receipt.update`, `presence.update`, `call`,
`group-participants.update`, `groups.update`, `groups.upsert`, `group.join-request`, `contacts.update`,
`contacts.upsert`, `chats.update`, `chats.delete`, `blocklist.update`, and `ev.process`. History (`messaging-history.set`) and
`creds.update` never come. `sock.ws.on("CB:…")` hears the raw nodes, and `sock.query` and `sock.sendNode` send them.

**The rest of `sock`.** Groups, communities, channels, your profile, privacy and more: about 125 of the 160 functions
Baileys documents, all in [Every function of `sock`](#every-function-of-sock).

What still differs:

- **Who a message is from.** Most bots compare that with phone numbers, so the socket
  `makeWASocket` gives names people by their number's jid when it's known, with the LID beside it (`remoteJidAlt`,
  `participantAlt`, a member's `lid`). The global `sock` and `ctx` name them by LID, as the app does. Every
  function takes either.
- `relayMessage` can't send to one device (`participant`), nor `sendMessage` to a channel's subscribers only
  (`newsletterSubscriberOnly`). Both throw, and send nothing.
- `profilePictureUrl` gives a `data:` URL, which `sendMessage` and `fetch` take.
- `readMessages` reads whole chats, as the app does.

### Every function of `sock`

Arguments are Baileys' unless said otherwise, and all of them need `await`. They work in your own
[slash commands](commands.md) too, whose page says more about the first two rows. In ghost mode (`/ghost`), those others
would notice fail. Most of these ask WhatsApp, so they need a connection.

| Messages | |
| --- | --- |
| `sendMessage`, `relayMessage`, `chatModify`, `star`, `readMessages` | Sending, and what's done to chats and messages |
| `getMessage(key)`, `fetchMessages(jid, limit)`, `chats()`, `contacts()`, `pickFile(title)`, `downloadMedia(message)` | The app's own, not Baileys': what's stored here, and files |
| `unscheduleMessage(jid, key)` | Cancels a scheduled message |
| `sendReceipt(jid, participant, ids, type)`, `sendReceipts(keys, type)` | Receipts for single messages, where `readMessages` reads the chat |
| `sendPresenceUpdate(type, jid)`, `presenceSubscribe(jid)` | Typing and online; `presence.update` brings theirs |
| `fetchMessageHistory(count, oldestKey, oldestTime)` | Asks your phone for up to 50 older messages; the time is in milliseconds |
| `requestPlaceholderResend(key)` | Asks your phone for a message that didn't decrypt |
| `rejectCall(id, from)`, `createCallLink(type)` | `type` is `"audio"` or `"video"`; gives the link's token |

| People | |
| --- | --- |
| `onWhatsApp(...phones)` | Who has WhatsApp |
| `profilePictureUrl(jid, type)`, `fetchStatus(...jids)` | A picture, and what people wrote as their about |
| `getLIDsForPNs(jids)`, `getPNForLID(lid)`, `signalRepository.lidMapping` | Phone numbers to LIDs, and back |
| `resolveUsername(name)` | Who has a username |
| `updateBlockStatus(jid, action)`, `fetchBlocklist()` | Blocking |
| `fetchDisappearingDuration(...jids)` | Their default timers |
| `getBusinessProfile(jid)`, `getCatalog({ jid, limit, cursor })`, `getCollections(jid)`, `getOrderDetails(id, token)` | Businesses. The last three give whatsmeow's fields, not Baileys' |
| `getBotListV2()` | Meta's AI characters |

| You | |
| --- | --- |
| `updateProfileName(name)`, `updateProfileStatus(text)` | Your name and about |
| `updateProfilePicture(jid, picture)`, `removeProfilePicture(jid)` | Yours, or a group's; a Buffer or `{ url }`, cut to a square |
| `fetchPrivacySettings()` | All of them |
| `updateLastSeenPrivacy`, `updateOnlinePrivacy`, `updateProfilePicturePrivacy`, `updateStatusPrivacy`, `updateReadReceiptsPrivacy`, `updateGroupsAddPrivacy`, `updateMessagesPrivacy`, `updateCallPrivacy` | Take a value, such as `"all"`, `"contacts"` or `"none"` |
| `updateDefaultDisappearingMode(seconds)` | The timer of new chats |

| Groups | |
| --- | --- |
| `groupCreate(name, jids)`, `groupLeave(jid)` | |
| `groupMetadata(jid)`, `groupFetchAllParticipating()` | One group, or all you're in |
| `groupUpdateSubject(jid, text)`, `groupUpdateDescription(jid, text)`, `groupSettingUpdate(jid, setting)` | |
| `groupParticipantsUpdate(jid, jids, action)` | `"add"`, `"remove"`, `"promote"` or `"demote"` |
| `groupRequestParticipantsList(jid)`, `groupRequestParticipantsUpdate(jid, jids, action)` | Who asks to join; `"approve"` or `"reject"` |
| `groupInviteCode(jid)`, `groupRevokeInvite(jid)`, `groupGetInviteInfo(code)`, `groupAcceptInvite(code)`, `groupAcceptInviteV4(key, message)` | A code may be the whole link |
| `groupToggleEphemeral(jid, seconds)` | Disappearing messages, 0 for off |
| `groupMemberAddMode(jid, mode)` | `"all_member_add"` or `"admin_add"` |
| `groupJoinApprovalMode(jid, mode)` | `"on"` or `"off"` |
| `groupMemberShareHistoryMode(jid, mode)` | `"all_member_share"` or `"admin_share"` |
| `updateMemberLabel(jid, text)` | Your member tag there |

| Communities | |
| --- | --- |
| `communityCreate(name, description)`, `communityCreateGroup(name, jids, community)` | |
| `communityLinkGroup(group, community)`, `communityUnlinkGroup(group, community)`, `communityFetchLinkedGroups(jid)` | |
| `communityMetadata`, `communityFetchAllParticipating`, `communityUpdateSubject`, `communityUpdateDescription`, `communitySettingUpdate`, `communityLeave`, `communityParticipantsUpdate`, `communityRequestParticipantsList`, `communityRequestParticipantsUpdate`, `communityInviteCode`, `communityRevokeInvite`, `communityGetInviteInfo`, `communityAcceptInvite`, `communityAcceptInviteV4`, `communityToggleEphemeral`, `communityMemberAddMode`, `communityJoinApprovalMode` | The groups' functions by another name |

| Channels | |
| --- | --- |
| `newsletterCreate(name, description)`, `newsletterDelete(jid)` | |
| `newsletterMetadata("jid" or "invite", key)`, `newsletterSubscribers(jid)`, `newsletterAdminCount(jid)` | |
| `newsletterFollow(jid)`, `newsletterUnfollow(jid)`, `newsletterMute(jid)`, `newsletterUnmute(jid)` | |
| `newsletterUpdate(jid, { name, description, picture })`, `newsletterUpdateName(jid, name)`, `newsletterUpdateDescription(jid, text)`, `newsletterUpdatePicture(jid, picture)`, `newsletterRemovePicture(jid)` | |
| `newsletterChangeOwner(jid, user)`, `newsletterDemote(jid, user)` | |
| `newsletterReactMessage(jid, serverId, emoji)` | No emoji takes it back |
| `newsletterFetchMessages(jid, count, since, after, before)` | Up to 100; only `before`, a server ID, narrows them |
| `subscribeNewsletterUpdates(jid)` | Live reactions and views, for the seconds it gives |

| WhatsApp's own nodes | |
| --- | --- |
| `query(node)`, `sendNode(node)`, `generateMessageTag()`, `ws.on("CB:…")` | |
| `waUploadToServer(file, { mediaType })`, `uploadMedia(type, bytes)`, `downloadPart(type, message)` | Files on WhatsApp's servers |

These are there only so that bots that call them go on. The app sees to what they're for: `resyncAppState`, `cleanDirtyBits`,
`uploadPreKeys`, `uploadPreKeysToServerIfRequired`, `assertSessions`, `getUSyncDevices`, `fetchPrivacyTokens`,
`issuePrivacyTokens`, `sendPeerDataOperationMessage`, `sendWAMBuffer`, `executeInitQueries`, `refreshMediaConn`,
`updateMediaMessage`, `getMediaHost`, `fetchRecentConversations`, `waitForMessage`, `waitForSocketOpen`,
`waitForConnectionUpdate`, `onUnexpectedError`, `connect`, `disconnect`, `destroy`, `getStatus`. `end` only stops the events of `sock.ev`.

These fail: `logout` and `requestPairingCode` on purpose, and the rest because the app can't do them.

- Labels: `addLabel`, `addChatLabel`, `removeChatLabel`, `addMessageLabel`, `removeMessageLabel`.
- Contacts and usernames: `addOrEditContact`, `removeContact`, `getUsername`, `checkUsernameAvailability`, `setUsername`,
  `removeUsername`, `setUsernameKey`, `removeUsernameKey`, `fetchUsernames`.
- Groups: `groupAllowAdminReports`, `groupReportMessageToAdmins`, `groupFetchAdminReports`, `sendGroupHistory`,
  `importGroupHistoryBundle`.
- A business of your own: `updateBussinesProfile`, `updateCoverPhoto`, `removeCoverPhoto`, `productCreate`, `productUpdate`,
  `productDelete`, `addOrEditQuickReply`, `removeQuickReply`, `getAgents`, `getChatAssignment`, `assignChat`,
  `getAssignedChats`, `unassignChat`.
- Others: `updateDisableLinkPreviewsPrivacy`, `executeUSyncQuery`, `fetchAccountReachoutTimelock`, `setCallStanzaHandler`,
  `offerCall`, `updateServerSideStatus`, `sendStatusMentions`.

### What it has of Node

- `require` of your own files, JSON and `node_modules`, starting at the bot's folder (**Open its
  folder**). An imported file starts where that file is. A file taken out of `require.cache` is read again.
- `fs` (streams and `watchFile` too), `fs/promises`, `path`, `os`, `child_process` (`exec`, `execFile`, `spawn` and their `Sync`s), `crypto`
  (hashes, HMAC, AES, PBKDF2, random), `stream`, `http` and `https` (requests, and `http.createServer`), `zlib`, `events`,
  `util`, `buffer`, `url`, `querystring`, `string_decoder`, `readline`, `timers`, `assert`, `perf_hooks`, `process`, and
  `stream/promises`, `stream/consumers`, `stream/web`, `timers/promises` and `readline/promises`.
- In part: `module` (`createRequire`), `async_hooks` (`AsyncLocalStorage`), `dns` (`lookup` gives the name back as the
  address), `tty`, `v8` (memory), and `cluster` and `worker_threads`, which only say that this is the main process.
- `fetch`, `FormData`, `Blob`, `AbortController`, `Buffer`, `setInterval`, `structuredClone`, `performance`, and `Intl` and
  `toLocaleString` in Indonesian, English, Spanish, Portuguese and German.
- Small stand-ins for the packages bots load most, used unless the real one is in `node_modules`: `axios`, `node-fetch`, `undici`,
  `form-data`, `express`, `moment` and `moment-timezone`, `node-cron`, `node-schedule`, `node-cache`, `file-type`, `mime-types`,
  `dotenv`, `lowdb`, `uuid`, `chalk` and others that dress up text (`colors`, `figlet`, `gradient-string`, `boxen`, `ora`...), `pino`, `pino-pretty`,
  `@hapi/boom`, `qrcode-terminal`, `mime`, `cron`, `nanoid`, `ms`, `humanize-duration`, `parse-ms`, `async-mutex`, `cors` and `body-parser`.

Not there: native modules (`sharp`, `canvas`, `better-sqlite3`), raw sockets (`net`, `ws`), workers, async generators
(`async function*`) and TypeScript. A program can stand in for some, run with `child_process`, such as `ffmpeg` or `python`.

### Bots on another computer

- What you change while the other computer can't be reached goes there once it's back.
- The files a rule or a flow sends go there with it, into the bot's folder.
- An imported script goes there with the files it loads with `require("./…")` or `import`, from its own
  folder and those in it. Files it reads itself, and its `node_modules`, have to be there already;
  [the packages the app has](#what-it-has-of-node) are.
- **Reload file** reads the script from your computer again and sends it.
- **Download its files** in the console saves a zip of what the bot keeps to your Downloads.
- **Try it** runs a flow's code on the other computer too, and still sends nothing.
- The bots go on without you as long as the account is connected there: the one open there is, and for
  the others choose *Always connected* on the account's page in *Settings > Account*.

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
