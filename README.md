<div align="center">

<img src="installer/linux/icons/wazzapclients-128.png" alt="" width="96">

# WazzapClients

**A light WhatsApp desktop client that can answer for you.**

Draw a bot, run a group with slash commands, or blur every chat while you share your screen.
WazzapClients is written in Go and draws its own interface on the GPU: no WebView, no
Electron, no Chromium, and a small fraction of the official app's memory.

[![Build](https://github.com/chomosuke9/wazzapclients/actions/workflows/build.yml/badge.svg)](https://github.com/chomosuke9/wazzapclients/actions/workflows/build.yml)
[![Release](https://img.shields.io/github/v/release/chomosuke9/wazzapclients?include_prereleases&sort=semver)](https://github.com/chomosuke9/wazzapclients/releases)
![Go](https://img.shields.io/github/go-mod/go-version/chomosuke9/wazzapclients)
![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20Linux-25D366)
[![License](https://img.shields.io/badge/license-MPL--2.0-blue)](LICENSE)

[Website](https://chomosuke9.github.io/WazzapClients/) · [Download](#installation) · [Features](#features) · [Build from source](#building-from-source) · [Known limitations](#known-limitations) · [Contributing](#contributing)

<img src="docs/screenshots/hero.png" alt="WazzapClients in its light and dark themes" width="900">

</div>

## Contents

- [Why WazzapClients](#why-wazzapclients)
- [Features](#features)
- [The WhatsApp part](#the-whatsapp-part)
- [Installation](#installation)
- [Building from source](#building-from-source)
- [Smartwatch access and headless mode](#smartwatch-access-and-headless-mode)
- [Known limitations](#known-limitations)
- [Troubleshooting](#troubleshooting)
- [Architecture](#architecture)
- [Contributing](#contributing)
- [License](#license)
- [Disclaimer](#disclaimer)

## Why WazzapClients

The official desktop app is a web browser running a single web page. WazzapClients draws
its interface with [Gio](https://gioui.org) and talks to WhatsApp directly through
[hypermeow](https://github.com/polymorfa/hypermeow), a performance-focused fork of
whatsmeow.

- **Lightweight.** One executable. Caches are capped by size, and after ten idle seconds
  the app returns memory to the operating system.
- **Programmable.** Bots and slash commands run inside the app, from your own account, with no
  server to rent.
- **Local.** Messages are stored in a SQLite database on your computer. Transcription and
  translation also run on your computer.
- **Always connected.** Closing the window frees its GPU memory while the app keeps running
  in the tray, so notifications still arrive and bots still answer.

## Features

Features that WhatsApp itself doesn't offer are **off until you enable them** in
*Settings > Extra features*. They only use what WhatsApp lets every linked device do, and
they run from your own account.

### Bots

The **[Bot builder](docs/bots.md)** answers messages for you, in one of three ways:

- **a rule**, filled in as a form;
- **a flow**, drawn by dragging blocks and wiring them up, with buttons, lists and carousels to
  answer. See [how to draw one](docs/drawing-flows.md), or import [a few to start from](docs/bots.md#flows-to-import);
- **a JavaScript bot**, with most of [Baileys' functions](docs/bots.md#every-function-of-sock),
  files, the network and other programs at hand.

<img src="docs/screenshots/flow.png" alt="The flow editor, with a flow being tried in the chat beside it" width="900">

### Commands, privacy and more

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/slash.png" alt="Slash command picker"></td>
    <td width="50%"><img src="docs/screenshots/calc.png" alt="The /calc command"></td>
  </tr>
  <tr>
    <td><b>Slash commands.</b> Type <code>/</code> to manage a group you administer, make stickers, send saved snippets and more. You can also <a href="docs/commands.md">write your own</a> in JavaScript.</td>
    <td><b><code>/calc</code></b> calculates as you type and picks up the amounts in the message you reply to.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/interactive.png" alt="The Interactive message builder"></td>
    <td><img src="docs/screenshots/privacy.png" alt="Privacy mode"></td>
  </tr>
  <tr>
    <td><b><a href="docs/interactive-builder.md">Interactive messages</a></b>: buttons, lists, carousels, offers, forms and payments, as businesses send them. The builder says which WhatsApp apps show each.</td>
    <td><b>Privacy mode</b> turns names and messages into bars and blurs pictures until you point at them. Toggle it with Ctrl+Shift+P.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/scheduled.png" alt="Scheduled messages and AFK"></td>
    <td><img src="docs/screenshots/translate.png" alt="Translated messages"></td>
  </tr>
  <tr>
    <td><b><code>/afk</code></b> replies for you while you're away. Scheduled messages need no switch: they are WhatsApp's own.</td>
    <td><b>Translation on your computer</b> with Firefox's translation models. Languages download only when you ask for them.</td>
  </tr>
</table>

Also available:

- **Extended mentions:** `@admin`, and names of your own for a set of people in a group.
- **Palettes** such as [Catppuccin](docs/screenshots/palette.png), Tokyo Night or Gruvbox, and
  emoji in 2D, animated, 3D or a pack of your own.
- **[Your account on another computer](#use-it-from-another-computer):** open an account that is
  linked on one computer from another one, without linking a second device.
- **[Smartwatch access and headless mode](#smartwatch-access-and-headless-mode)**, to run it on
  a machine without a display.
- **Raw photo quality**, Block screen recording (Windows) and Premium stickers.

A separate page, *Ethically gray features*, contains features that show more than the
sender intended, such as Keep deleted messages, Edit history, `/ghost` and `/whisper`.
Each has its own switch and asks you to acknowledge a privacy warning before it turns on.

See **[Optional features](docs/extra-features.md)** for every slash command, snippet
variables, `/whisper`, `/catch` and the ethically gray features in detail.

## The WhatsApp part

Chats, groups, communities, channels, status, stickers, polls and voice messages are here too,
laid out as in the official app. What isn't is under [Known limitations](#known-limitations).

<details>
<summary><b>Everything it covers</b></summary>

| Area | Features |
| --- | --- |
| **Messaging** | Drafts per chat, @mentions, a formatting toolbar, edits, link previews, albums, documents, disappearing messages, WhatsApp's scheduled messages (right-click or hold the send button, or Ctrl+Shift+Enter) |
| **Media** | Voice messages, video notes and videos played by the system's own decoders (no bundled codecs); voice message recording; voice message transcripts in 38 languages made locally with [whisper.cpp](https://github.com/ggml-org/whisper.cpp) |
| **Chats** | Pinned, archived and muted chats, Favourites and custom lists, member tags, group reactions, call history, Meta AI responses with code blocks and tables |
| **Privacy** | App lock, Chat lock for chats locked on your phone, Advanced chat privacy, Privacy mode for screen sharing |
| **Desktop** | Tray icon, unread count on the taskbar button (Windows), start at login, system notifications with Mark as read and Reply (Windows and KDE), `whatsapp:` and wa.me links, drag and drop, full keyboard navigation and shortcuts, font size from 80% to 200% |
| **Accounts** | Several linked accounts, each either kept connected, checked every few minutes or left off |
| **Updates** | Automatic updates from signed GitHub releases, downloading only what changed |

</details>

<details>
<summary><b>Screenshots</b></summary>

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/login.png" alt="Linking with a QR code"></td>
    <td width="50%"><img src="docs/screenshots/group-info.png" alt="Group info panel"></td>
  </tr>
  <tr>
    <td><b>Link with a QR code</b> or your phone number, as with WhatsApp Web, and choose how much history to copy from your phone.</td>
    <td><b>Groups and communities</b>, with an info panel for members, settings, pinned messages and shared media.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/reactions.png" alt="Message menu with reactions"></td>
    <td><img src="docs/screenshots/search.png" alt="Searching a chat"></td>
  </tr>
  <tr>
    <td><b>Reactions, replies, forwarding, pinning and starring</b>, plus select mode and deleting, from the message menu.</td>
    <td><b>Search within a chat</b> with highlighted matches. Selecting a result jumps to it, however far back.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/emoji.png" alt="Emoji picker"></td>
    <td><img src="docs/screenshots/gallery.png" alt="Media panel"></td>
  </tr>
  <tr>
    <td><b>Emoji, stickers and GIFs</b>, animated ones included. Emoji can be 2D, animated, 3D or a pack of your own.</td>
    <td><b>The Media panel</b> collects photos, videos, documents and links from every chat, or from one.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/poll.png" alt="A poll and its votes"></td>
    <td><img src="docs/screenshots/msginfo.png" alt="Message info"></td>
  </tr>
  <tr>
    <td><b>Polls, events, locations and contacts</b> as cards. Vote with a click and see who voted for what.</td>
    <td><b>Message info</b> shows who each of your messages was delivered to and read by, and when.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/stickers.png" alt="Sticker reactions"></td>
    <td><img src="docs/screenshots/status.png" alt="Status updates"></td>
  </tr>
  <tr>
    <td><b>Sticker reactions</b> along the bubble, sticker packs, Lottie stickers and stickers with sound.</td>
    <td>View and post <b>status updates</b>, with per-audience privacy and a list of who viewed yours.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/channels.png" alt="Channels"></td>
    <td><img src="docs/screenshots/communities.png" alt="Communities"></td>
  </tr>
  <tr>
    <td>Follow, read and react to <b>channels</b>, and post to your own.</td>
    <td><b>Communities</b> with their announcements and groups.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/editor.png" alt="Drawing, text and emoji on a photo"></td>
    <td><img src="docs/screenshots/filter.png" alt="Photo filters"></td>
  </tr>
  <tr>
    <td>Crop, rotate, draw, and add text, shapes, emoji and stickers before sending.</td>
    <td>Filters, and Standard or HD quality. Pick, paste or drop files onto the window.</td>
  </tr>
</table>

</details>

## Installation

Prebuilt packages for Windows and Linux (amd64) are on the
[Releases](https://github.com/chomosuke9/wazzapclients/releases) page.

| Platform | File | Notes |
| --- | --- | --- |
| Windows | `WazzapClients-Setup.exe` | Installs for your user only; no administrator rights needed |
| Windows | `WazzapClients-windows-amd64.exe` | Portable executable, no installer |
| Linux | `WazzapClients-linux-amd64.tar.gz` | Installs for your user with a menu entry and icon; no root needed |
| Linux | `WazzapClients-linux-amd64` | Standalone executable |

To install the Linux package:

```sh
tar xf WazzapClients-linux-amd64.tar.gz
./WazzapClients/install.sh
```

Uninstall it with `~/.local/share/WazzapClients/uninstall.sh`.

The app updates itself in the background and installs new releases when it restarts. You can
turn this off, or update immediately, in *Settings > Help and feedback*. See
[docs/releasing.md](docs/releasing.md) for how releases are built and signed.

### Optional dependencies

| Dependency | Used for |
| --- | --- |
| [ffmpeg](https://ffmpeg.org) on `PATH` | Voice message recording and transcripts, animated stickers, sharing video posts to status |
| GStreamer (Linux) | Playing videos and voice messages in the app. Without it they open in your default player |
| A StatusNotifier tray (Linux) | The tray icon (KDE, waybar and most panels; GNOME needs the AppIndicator extension). Without it, closing the window quits |
| `xdg-utils`, `pactl` (Linux) | Opening WhatsApp links, and listing microphones and speakers |

### Try it without an account

Demo mode starts the app with sample chats and no network connection. All the screenshots in
this README come from it.

```sh
go run ./cmd/wazzap -demo
```

## Building from source

Requirements:

- The Go version in [`go.mod`](go.mod)
- On Linux, Gio's [system dependencies](https://gioui.org/doc/install/linux)
- On Linux, optionally GStreamer for in-app playback: `gst-plugins-base`, `gst-plugins-good`
  and `gst-libav` on Arch; `gstreamer1.0-plugins-base`, `gstreamer1.0-plugins-good` and
  `gstreamer1.0-libav` on Debian and Ubuntu

```sh
git clone https://github.com/chomosuke9/wazzapclients
cd wazzapclients
sh patches/apply.sh            # once after cloning: builds the patched go-text, Gio and hypermeow
go build ./...
go run ./cmd/wazzap            # run the app and link it with a QR code or phone number
```

| Flag | Effect |
| --- | --- |
| `-demo` | Sample chats, no network |
| `-debug` | Log protocol traffic to `wazzap.log` |
| `-background` | Start in the tray without a window |
| `-headless` | No window; run only the smartwatch server (see below) |

Videos decode in software by default, which starts immediately and keeps a laptop's discrete
GPU asleep. Set `WAZZAP_HWDEC=1` to use hardware decoding (VA-API) instead.

## Smartwatch access and headless mode

**Smartwatch access** lets [WazzapWatch](https://github.com/Chomosuke9/WazzapWatch), an app
for Amazfit watches (Zepp OS, in development), read your chats and send replies through this
computer. It serves a small HTTP API on port 8642, only to this computer and its
[Tailscale](https://tailscale.com) addresses unless you allow every network, and every
request needs the token shown in the settings.

To run it on a machine without a display, such as a home server, start the app
**headless**. Link the account from the terminal (the QR code is drawn as text, or enter your
phone number for a pairing code), with `-phone`, or from the server's `/login` page:

```sh
wazzapclients -headless -host localhost,tailscale -port 8642 -token "$(openssl rand -base64 24)"
```

`-host` takes IP addresses, host names, `localhost`, `tailscale` and `all`. The token can also
come from `$WAZZAP_TOKEN`, which keeps it out of the process list. Without one, the app
generates a token once, prints it and reuses it.

### Use it from another computer

WazzapClients can open an account that is linked on another computer, or on a headless server.
It uses the same address and token as the watch, and WhatsApp sees one linked device.

1. On the computer where the account is linked, turn on *Settings > Extra features > Smartwatch
   and remote* and click **Connection code** to copy it.
2. On the other computer, open the ⋮ menu, choose *Switch account > Connect to another computer*
   (or *Use an account linked on another computer* on the login screen) and paste it.

Chats, files, statuses, channels and settings work as if the account was linked there. Chats
you've read open without a connection too, and what you send waits until there is one. The first
computer has to be on, with the app running.

[Bots](docs/bots.md) and `/afk` run on the first computer, also while yours is off, and you make,
change, try and switch bots from yours with the same Bot builder. The files a bot sends go there with
it. *Settings > Account* then opens the account's page, where you choose whether it stays connected on
the first computer, link more accounts there by scanning their QR code from yours, or log it out: a
headless server needs no terminal after it's started.

*Settings > Help and feedback > Check for updates* is then about the first computer too: it downloads
the new version, checks that it's signed and that it runs there, and restarts, and the page shows how
far it has got. A headless server updates by itself only if you turn on *Automatic updates* there.

Whoever has the connection code can use all the accounts on that computer and read its files,
so give it only to people you trust. The API itself isn't encrypted: Tailscale encrypts it, and
other networks don't.

## Known limitations

- **Calls.** Voice and video calls aren't supported. Calls appear in chats as cards, with
  their duration when your phone syncs it.
- **View once media from official apps.** WhatsApp delivers view once media only to the
  phone. The app used to open it from the media keys in replies that quote it, but since
  about 12 November 2026 the official apps strip those keys from quotes
  ([#44](https://github.com/Chomosuke9/WazzapClients/issues/44)). View once messages sent
  from official apps therefore can't be opened here, and **Replay view once** only works
  for messages sent from WazzapClients.
- **Event responses** are shown but can't be sent from the app.
- **Reports** to WhatsApp can only be sent from your phone. The app offers to block instead.
- **Advanced chat privacy.** While it's on, other members' phones don't send messages to
  linked devices. The app requests them again once it's turned off.
- **Status music** is shown by title but doesn't play: linked devices can't reach Meta's
  music service.
- **macOS** has no prebuilt package and isn't tested.

## Troubleshooting

- **Where is my data?** In `%AppData%\WazzapClients` on Windows, and in the user config
  directory (`~/.config/WazzapClients`) on Linux. The database is `wazzap.db`.
- **Something is missing or wrong.** Run the app with `-debug` and check `wazzap.log` in the
  data directory, then [open an issue](https://github.com/chomosuke9/wazzapclients/issues)
  with the relevant lines. Remove phone numbers and message text first.
- **Videos open in an external player on Linux.** Install GStreamer and its plugins (see
  [Building from source](#building-from-source)).
- **No tray icon on GNOME.** Install the AppIndicator extension.

## Architecture

```
cmd/wazzap/           the desktop app
cmd/screenshot/       renders the UI to PNG, or next to a WhatsApp screenshot for comparison
cmd/memprobe/         memory and frame-time benchmark
internal/model/       what the UI sees: chats, messages, events and the Backend interface
internal/ui/          the Gio interface, from the chat list to the photo editor
internal/wa/          hypermeow backend and the SQLite message store
internal/mock/        the demo backend
internal/command/     slash commands
internal/usercmd/     slash commands and bots written in JavaScript
internal/bot/         the Bot builder: rules, flows and what runs them
internal/auto/        AFK replies
internal/accounts/    linked accounts and how each runs in the background
internal/sticker/     sticker creation, with its own lossless WebP encoder
internal/lottie/      Lottie sticker renderer
internal/webpanim/    animated WebP decoder
internal/video/       video and audio playback through the OS's decoders
internal/record/      voice message recording
internal/transcribe/  voice message transcripts with whisper.cpp
internal/translate/   message translation with Bergamot in WebAssembly
internal/klipy/       GIF search
internal/remote/      the HTTP API of the watch app and of other computers, and its client
internal/notify/      system notifications
internal/desktop/     tray icon, single instance, start at login, link handling
internal/update/      signed self-updates
patches/              patches to go-text, Gio and hypermeow
```

The UI never handles protocol types. `internal/wa` converts hypermeow events into
`internal/model` events, and the UI processes them on its own goroutine, so UI state needs
no locks.

## Contributing

Contributions are welcome. Before changing code, read [AGENTS.md](AGENTS.md): it covers the
conventions, the known pitfalls of the pinned Gio version, and the screenshot tools used to
match WhatsApp Desktop.

- Low memory use is the reason this project exists. Measure with `cmd/memprobe` before and
  after a change.
- Run `gofmt`, `go vet ./...` and `go build ./...` before opening a pull request.
- Regenerate the README screenshots with
  `go run ./cmd/screenshot -readme -w 1600 -h 1000 -scale 1 -out docs/screenshots`.

## License

The source code is licensed under the [Mozilla Public License 2.0](LICENSE). If you change one
of its files and distribute the result, that file's source must remain available under the
same license. Your own code in separate files can use any license.

The app links [libsignal-protocol-go](https://github.com/polymorfa/libsignal-protocol-go)
through hypermeow, which is licensed under the GNU GPL version 3, so the executables as a
whole are distributed under the GPL version 3. Third-party software and its licenses are
listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md), which ships with every release.

## Disclaimer

WazzapClients is an unofficial client. It is not affiliated with, endorsed by or sponsored by
WhatsApp LLC or Meta Platforms, Inc. "WhatsApp" is a trademark of WhatsApp LLC and "KLIPY" a
trademark of its owner; both names are used only to describe what the app works with. The app
doesn't use either logo, and forks shouldn't add them.

Using a third-party client may violate WhatsApp's Terms of Service and can result in your
account being banned. Use it at your own risk. The software is provided without warranty (see
sections 6 and 7 of the license).
