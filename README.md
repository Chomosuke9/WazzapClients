<div align="center">

<img src="installer/linux/icons/wazzapclients-128.png" alt="" width="96">

# WazzapClients

**A lightweight, native WhatsApp desktop client for Windows and Linux.**

[![Build](https://github.com/chomosuke9/wazzapclients/actions/workflows/build.yml/badge.svg)](https://github.com/chomosuke9/wazzapclients/actions/workflows/build.yml)
[![Release](https://img.shields.io/github/v/release/chomosuke9/wazzapclients?include_prereleases&sort=semver)](https://github.com/chomosuke9/wazzapclients/releases)
![Go](https://img.shields.io/github/go-mod/go-version/chomosuke9/wazzapclients)
![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20Linux-25D366)
[![License](https://img.shields.io/badge/license-MPL--2.0-blue)](LICENSE)

[Website](https://chomosuke9.github.io/WazzapClients/) · [Download](#installation) · [Documentation](#documentation) · [Contributing](#contributing)

<p><img src="docs/screenshots/hero.png" alt="WazzapClients in its light and dark themes" width="800"></p>

</div>

WazzapClients is written in Go. It draws its own interface on the GPU with
[Gio](https://gioui.org) and talks to WhatsApp directly through
[hypermeow](https://github.com/polymorfa/hypermeow), a performance-focused fork of whatsmeow.
There is no WebView, Electron or Chromium inside. The
[website](https://chomosuke9.github.io/WazzapClients/) shows what it does.

> [!WARNING]
> This is an unofficial client. Using one may violate WhatsApp's Terms of Service and can get
> your account banned. See the [disclaimer](#disclaimer).

## Features

- **Low memory use.** After ten minutes with the same account, the app used 178 MB with its window
  open and 79 MB in the tray, and WhatsApp Web used 822 MB
  ([how it was measured](https://chomosuke9.github.io/WazzapClients/#light)).
- **[Bots](docs/bots.md)** that answer from your own account, without a server: fill in a rule, draw a
  flow, or write JavaScript with most of Baileys' functions.
- **[Slash commands](docs/extra-features.md#slash-commands)** to manage groups, make stickers,
  calculate and reply while you're away, and [your own](docs/commands.md) in JavaScript.
- **[Interactive messages](docs/interactive-builder.md):** buttons, lists, carousels, offers, forms
  and payments.
- **Privacy mode**, which hides names, messages and pictures while you share your screen.
- **Translation and voice message transcripts** made on your computer.
- **Several accounts**, also [from another computer or a headless server](docs/remote.md).

The usual parts of WhatsApp are here too, apart from the [known limitations](#known-limitations).
What WhatsApp itself doesn't offer is off until you enable it in *Settings > Extra features*.

## Documentation

| Guide | About |
| --- | --- |
| [Optional features](docs/extra-features.md) | Every slash command, snippets, extended mentions and the ethically gray features |
| [Bot builder](docs/bots.md) | Rules, flows and JavaScript bots |
| [Drawing a flow](docs/drawing-flows.md) | The flow editor, step by step |
| [Flows as files](docs/flows.md) | The format of a flow's file |
| [Your own commands](docs/commands.md) | Slash commands in JavaScript |
| [Interactive messages](docs/interactive-builder.md) | Each type, and which WhatsApp apps show it |
| [Remote access](docs/remote.md) | Headless mode, other computers and smartwatches |

The [website](https://chomosuke9.github.io/WazzapClients/#docs-start) has them too, with a search.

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

Demo mode starts the app with sample chats and no network connection. It needs a
[copy of the source](#building-from-source):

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
| `-headless` | No window; run only the server of [remote access](docs/remote.md) |

Videos decode in software by default, which starts immediately and keeps a laptop's discrete
GPU asleep. Set `WAZZAP_HWDEC=1` to use hardware decoding (VA-API) instead.

## Smartwatch access and headless mode

The app can serve its accounts to other devices through a small HTTP API, protected by a token:
to WazzapClients on another computer, or to
[WazzapWatch](https://github.com/Chomosuke9/WazzapWatch), an app for Amazfit watches (in
development). It listens only on this computer and its [Tailscale](https://tailscale.com)
addresses unless you allow every network. On a machine without a display, run it headless and
link the account from the terminal:

```sh
wazzapclients -headless -host localhost,tailscale
```

### Use it from another computer

Copy the **Connection code** from *Settings > Extra features > Smartwatch and remote* on the
computer where the account is linked, and paste it on the other one under *Switch account >
Connect to another computer*. Whoever has the code can use all the accounts on that computer and
read its files.

[Remote access](docs/remote.md) has the details: the headless flags, bots and updates on a server,
and security.

## Troubleshooting

- **Where is my data?** In `%AppData%\WazzapClients` on Windows, and in the user config
  directory (`~/.config/WazzapClients`) on Linux. The database is `wazzap.db`.
- **Something is missing or wrong.** Run the app with `-debug` and check `wazzap.log` in the
  data directory, then [open an issue](https://github.com/chomosuke9/wazzapclients/issues)
  with the relevant lines. Remove phone numbers and message text first.
- **Videos open in an external player on Linux.** Install GStreamer and its plugins (see
  [Building from source](#building-from-source)).
- **No tray icon on GNOME.** Install the AppIndicator extension.

## Known limitations

- **Calls** can't be made or answered. They appear in chats as cards.
- **View once media from official apps** can't be opened: WhatsApp delivers it only to the phone
  ([#44](https://github.com/Chomosuke9/WazzapClients/issues/44)). View once messages sent from
  WazzapClients can.
- **Event responses** are shown but can't be sent.
- **Reports** to WhatsApp can only be sent from your phone. The app offers to block instead.
- **Advanced chat privacy.** While it's on, other members' phones don't send messages to
  linked devices. The app requests them again once it's turned off.
- **Status music** is shown by title but doesn't play.
- **macOS** has no prebuilt package and isn't tested.

## Architecture

| Path | Contents |
| --- | --- |
| `cmd/wazzap` | The desktop app |
| `cmd/screenshot`, `cmd/memprobe` | Headless rendering of the interface, and the memory and frame-time benchmark |
| `internal/ui` | The Gio interface |
| `internal/model` | What the interface sees: chats, messages, events and the `Backend` interface |
| `internal/wa` | The hypermeow backend and the SQLite message store |
| `internal/mock` | The demo backend |
| `internal/bot`, `internal/command`, `internal/usercmd` | Bots, slash commands and the JavaScript they run |
| `internal/remote` | The HTTP API for other devices, and its client |
| `patches` | Patches to go-text, Gio and hypermeow |

The UI never handles protocol types. `internal/wa` converts hypermeow events into
`internal/model` events, and the UI processes them on its own goroutine, so UI state needs
no locks. [AGENTS.md](AGENTS.md#layout) describes every package.

## Contributing

Contributions are welcome. Before changing code, read [AGENTS.md](AGENTS.md): it covers the
conventions, the known pitfalls of the pinned Gio version, and the tools used to compare the
interface with WhatsApp Desktop.

- Low memory use is the reason this project exists. Measure with `cmd/memprobe` before and
  after a change.
- Run `gofmt`, `go vet ./...`, `go test ./...` and `go build ./...` before opening a pull request.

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
