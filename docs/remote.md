# Remote access

An account linked on one computer can be used from others: a second computer running
WazzapClients, or a smartwatch. The computer it's linked on can be your desktop, or a server
without a screen.

## The server

*Settings > Extra features > Smartwatch and remote* turns on **Smartwatch access**, a small HTTP
API on port 8642. It answers only this computer and its [Tailscale](https://tailscale.com)
addresses unless you allow every network, and every request needs the token shown there.

> [!WARNING]
> Whoever has the token or the connection code can use all the accounts on that computer and read
> its files, so give it only to people you trust. The API itself isn't encrypted: Tailscale
> encrypts it, and other networks don't.

## Headless mode

To run it on a machine without a display, such as a home server, start the app **headless**. It
then has no window, tray icon or notifications:

```sh
wazzapclients -headless -host localhost,tailscale -port 8642 -token "$(openssl rand -base64 24)"
```

Link the account in one of three ways:

- from the terminal, which draws the QR code as text, or takes your phone number and shows a
  pairing code;
- with `-phone <number>`, for a pairing code;
- from the server's `/login` page.

| Flag | Effect |
| --- | --- |
| `-host` | Where the server listens: IP addresses, host names, `localhost`, `tailscale` or `all`, separated by commas |
| `-port` | The server's port |
| `-token` | The token every request needs. `$WAZZAP_TOKEN` works too, and keeps it out of the process list. Without one, the app makes a token once, prints it and uses it from then on |
| `-phone` | Links with a pairing code for this phone number, with its country code |

## Use it from another computer

WazzapClients can open an account that is linked on another computer, or on a headless server.
WhatsApp sees one linked device.

1. On the computer where the account is linked, turn on *Settings > Extra features > Smartwatch
   and remote* and click **Connection code** to copy it.
2. On the other computer, open the ⋮ menu, choose *Switch account > Connect to another computer*
   (or *Use an account linked on another computer* on the login screen) and paste it.

Chats, files, statuses, channels and settings work as if the account was linked there. Chats
you've read open without a connection too, and what you send waits until there is one. The first
computer has to be on, with the app running.

### Bots and accounts

[Bots](bots.md) and `/afk` run on the first computer, also while yours is off, and you make,
change, try and switch bots from yours with the same Bot builder. The files a bot sends go there
with it.

*Settings > Account* then opens the account's page, where you choose whether it stays connected on
the first computer, link more accounts there by scanning their QR code from yours, or log it out: a
headless server needs no terminal after it's started.

### Updates

*Settings > Help and feedback > Check for updates* is then about the first computer too: it
downloads the new version, checks that it's signed and that it runs there, and restarts, and the
page shows how far it has got. A headless server updates by itself only if you turn on *Automatic
updates* there.

## Use it from a smartwatch

[WazzapWatch](https://github.com/Chomosuke9/WazzapWatch), an app for Amazfit watches (Zepp OS, in
development), reads your chats and sends replies through the same server, with its address and token.
