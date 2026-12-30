# Optional features

These features aren't part of WhatsApp. Each one is **off until you enable it** in
*Settings > Extra features*, on the page of its kind (Slash commands, Messages, Media, Screen
privacy, Smartwatch...). They only use what WhatsApp lets every linked device do, and they run
from your own account.

- [Slash commands](#slash-commands)
- [Bot builder](bots.md)
- [Snippets](#snippets)
- [`/catch`](#catch)
- [Extended mentions and other switches](#extended-mentions-and-other-switches)
- [Ethically gray features](#ethically-gray-features)
- [`/whisper`](#whisper)

## Slash commands

Type `/` in the composer to open the command picker. Group commands work in groups where
you're an admin.

| Command | What it does |
| --- | --- |
| `/add <contact>` | Adds people to the group |
| `/kick <member>` | Removes members from the group |
| `/promote <member>` / `/demote <member>` | Makes members admins, or dismisses admins |
| `/link` | Shows the group's invite link |
| `/lockdown on\|off` | Lets only admins send messages, or everyone again |
| `/description <text>` | Changes the group description |
| `/sticker [include-audio] <top text>` | Turns a photo into a sticker, meme text included; a new line (Shift+Enter) starts the bottom text. A video, GIF or animated sticker becomes an animated sticker (its first 6 seconds, at the best frame rate and quality that fit in 1 MB), silent unless `include-audio` comes first. Animated stickers need [ffmpeg](https://ffmpeg.org) |
| `/purge <count>` | Deletes your last messages for everyone |
| `/raffle <winners>` | Draws group members at random and announces them |
| `/calc <sum>` | A calculator: `12 x 4500`, `15k x 3`, `15% x 80000`. It picks up the amounts in the message you reply to |
| `/afk <reason>` | Auto-replies while you're away, until you send something |
| `/ghost` | Goes invisible: no read receipts, shown offline, no sending (an [ethically gray feature](#ethically-gray-features)) |
| `/whisper @member @member <text>` | Sends text or files to selected group members only (an [ethically gray feature](#whisper)) |
| `/snippet send <name>` | Sends a saved message; the picker offers them as you type |
| `/snippet save [name]` | Saves the whole message you reply to (a poll, document or photo too), under that name or a generated one |
| `/catch` | Opens the stored payload of the message you reply to |

You can also add commands of your own, as templates or small scripts with a Baileys-like
`sock`, under *Extra features > Slash commands > Your commands*. See
[Writing your own slash commands](commands.md).

To answer what others write, make a bot: see [Bot builder](bots.md).

Scheduled messages don't need a switch: they are WhatsApp's own. Right-click or hold the send
button, or press Ctrl+Shift+Enter.

## Snippets

Manage saved messages in *Settings > Extra features > Snippets*: search, add text or message
JSON, edit, rename and delete. Snippets belong to the current account.

Their text (and a payload's text and captions) can use variables, filled in when you send:

| Variable | Value |
| --- | --- |
| `{name}` | Who you're writing to: the contact, or in a group the author of the message you reply to (otherwise the group) |
| `{first}` | The first word of `{name}` |
| `{mention}` | @mentions the author of the message you reply to; without a reply, the contact, or the group by its name, notifying no one |
| `{chat}` | The chat's name |
| `{me}` | Your name |
| `{quote}` | The text of the message you reply to |
| `{greeting}` | Good morning, Good afternoon or Good evening |
| `{date}`, `{time}`, `{day}` | Today's date (5 October 2026), the time (14:05) and the weekday (Monday) |

Unknown `{...}` stays as it is, and `\{name}` sends `{name}` literally. Saving a media snippet
downloads a separate copy for reuse; sending it uploads that copy again. A snippet sent while
you reply goes as a reply.

## `/catch`

`/catch` opens the stored payload of the message you reply to, with Copy JSON and Export JSON.
The result is local: nothing is sent to the chat.

Raw payloads are stored for newly received, synced and outgoing messages; older messages may
not have one. The JSON includes the fields the pinned protocol schema understands, and unknown
protobuf fields remain in the database. An edited message shows its latest edit. Deleted
payloads follow your deletion preferences, and exporting a view once message requires
Replay view once.

## Extended mentions and other switches

- **Extended mentions:** `@admin` mentions every admin of a group at once; custom mentions
  name a set of people you pick in a group (`@Tim frontend`, from the group's ⋮ menu or its
  info) and mention them all at once; and `@` in a private chat mentions the person you're
  talking to.
- **Privacy mode** turns names and messages into bars and blurs pictures until you point at
  them. Toggle it with Ctrl+Shift+P or the eye in the title bar. *Extra features > Screen
  privacy* picks what it hides: profile pictures, names, message previews in the chat list and
  messages. Notifications hide both name and text whatever you pick.
- **Block screen recording** keeps the window out of screen captures (Windows).
- **Raw quality** sends JPEG and PNG photos exactly as they are.
- **Interactive message builder** adds *Interactive message* to the attach menu, to send the
  messages bots do: buttons, lists, carousels, offers, forms and payments. It says which WhatsApp apps
  show each kind. See [Interactive message builder](interactive-builder.md).
- **Premium stickers** adds a diamond to the sticker picker. While it's on, the stickers you
  send are marked premium, which people without premium can't save. They don't get a premium
  sticker's effect, which is part of its file.
- **Smartwatch access and remote control** serves the API for
  [WazzapWatch](https://github.com/Chomosuke9/WazzapWatch), and lets WazzapClients on another computer
  use the accounts of this one, their bots included. See [the README](../README.md#use-it-from-another-computer).

## Ethically gray features

*Settings > Extra features > Ethically gray features* holds the features that show more than
the sender meant you to see. Each has its own switch.

<table>
  <tr>
    <td width="50%"><img src="screenshots/edits.png" alt="Edit history"></td>
    <td width="50%"><img src="screenshots/ghost.png" alt="Ghost mode"></td>
  </tr>
  <tr>
    <td><b>Edit history</b> shows what an edited message said before each edit.</td>
    <td><b><code>/ghost</code></b> reads chats and statuses invisibly: no read receipts, shown offline, and nothing sent from you until you turn it off.</td>
  </tr>
</table>

- **Keep deleted messages** keeps messages and statuses deleted for everyone, marked
  Deleted, with who deleted them when that was you or a group admin.
- **Replay view once** opens view once messages as often as you like, screenshots allowed.
  Since about 12 November 2026 the official apps no longer include the media's keys when
  someone replies to a view once message, so this only works for view once messages sent
  from WazzapClients
  ([#44](https://github.com/Chomosuke9/WazzapClients/issues/44)).
- **`/whisper`**, below.

Turning one on opens a warning about privacy expectations. You must check the acknowledgment
and choose **Enable feature** before it is activated. Turning it off is immediate; turning it
back on asks again.

## `/whisper`

> [!WARNING]
> This feature can easily get your account banned.

`/whisper` sends group text, or photos, videos and files, to the selected members' devices
only. It is experimental. Enabling it requires a second confirmation with a separate
acknowledgment; the switch stays off until both are completed, and canceling either leaves it
off.

To use it, enable **Slash commands** and the `/whisper` switch, then pick one or more members
and type the message, for example `/whisper @Budi @Siti Meet at 8`. The first word that isn't
a mention starts the message body, where `@mentions` work as in any message. To start the
body with a mention, put it on a new line (Shift+Enter) after the members: `/whisper @Budi`,
then `@Siti is here` below. It respects admin-only groups and ghost mode. Recipients can still
copy, quote or forward what they receive.

To whisper photos, videos or files, attach them as usual and type the command as the caption
in the send view: `/whisper @Budi here's the plan`, or just `/whisper @Budi` for no caption.
Every file goes to those members as a message of its own (an album is sent as separate
photos); the command's text is the caption of the file it was typed on, and the other files
keep their captions. The files are uploaded first, so nothing is sent if an upload fails.

A sent whisper leaves a record in the chat, drawn as yours but tinted differently and headed
**"Only you can see this"** with the members it went to. The record exists only on this
device: it is never sent to the group or synced to your other devices.

### How it works

Whisper uses hypermeow's internal, retry-shaped individual envelopes, not a supported
WhatsApp feature. The record reports submission, not confirmed delivery. It is not sent as an
ordinary group message, doesn't retry automatically and never falls back to a group
broadcast. A partial failure may leave some devices with the message, and resending manually
can duplicate it. Interoperability with live recipients hasn't been verified; local tests
cover routing, validation and failure handling.
