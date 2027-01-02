# Product

<!-- impeccable:product-schema 1 -->

This is about the website in this folder and the app it presents, WazzapClients. The app's own
facts come from `../README.md`, `../docs/` and `../AGENTS.md`; when they disagree with this file, they win.

## Platform

web

## Users

Two primary audiences, both confirmed:

- **Everyday WhatsApp users** on a Windows or Linux computer, who use WhatsApp on it all day and want
  something lighter than the official desktop app. Their job here: see that it's familiar, understand the
  risk, download it and link their phone.
- **Bot makers**, who want a bot that answers from their own account. Some draw flows without code, some write
  JavaScript or bring a bot written for Baileys. Their job here: see what a bot can do, then find the exact
  block, function or limit in the documentation.

## Product Purpose

WazzapClients is an unofficial, native WhatsApp desktop client written in Go. Low memory use is the reason the
project exists. The website shows what it is, offers the downloads, and is the readable home of the
documentation. It succeeds when a visitor can decide whether to install it, knowing the risk, and when a bot
maker finds an answer without reading the repository.

## Positioning

Two claims lead, confirmed by the owner:

1. **Light and native.** It draws its own interface on the GPU, with no WebView, Electron or Chromium, and still looks
   and works like the official app.
2. **Bots without a server.** Flows are drawn, and bots written, inside the app. They run on the user's own computer, from
   their own account, with the window closed too, for as long as the app runs.

The other extras (slash commands, AFK, Interactive messages, Privacy mode, local translation and transcripts) come
right after them.

Having nearly every feature of the official app is not a selling point (the owner's correction, December 2026). The site and
the README say it once, briefly, and spend their space and pictures on what WhatsApp doesn't have.

## Operating Context

- `motion.js` moves what's there as it comes into sight, once, on the landing page only (the owner's wish, January 2027: the
  page as it was, with the motion of a video told by the clock). Each thing moves as what it stands for: the window drops in,
  the memory is drawn from left to right and its numbers roll up, the flow is put together, messages pop up, Ctrl, Shift and P
  go down and cover the chats, a message turns over into its translation, and the header takes the color under it. At rest it
  all looks as it does without the script, which is how it stays for who asked for less motion.
- There are two pages: `page.html` (made into `index.html`), with one benchmark, the main account next to WhatsApp Web (the
  owner's wish, January 2027), and `benchmarks.html` with all of them and how they were measured.
- The site is static. `go run .` in this folder builds `public/` from `page.html`, `benchmarks.html`,
  `check.html`, `style.css`, the scripts, `img/`,
  `bench/*.json`, `../README.md`, `../docs/*.md` and `../docs/flows/`. The build fails on a link inside the page that
  leads nowhere.
- Flows are drawn, tried and checked on the page by a copy of the app's rules in JavaScript: `flow.js` reads, checks and
  decides as `../internal/bot` does, and `flowview.js` draws. A change to a kind of block there needs the same here.
- The showcase's flow, Order bot, is in `page.html`: a made-up example that `flowview.js` draws and runs, with a camera that
  follows the block at work. It was imported and run by the app's own bot engine too, so its Download works there. It isn't
  one of `../docs/flows/`. The picture of the real editor (`img/flow.webp`) shows only without JavaScript.
- The documentation's text is edited in `../docs/` and `../README.md`, never in the site.
- Downloads are the latest GitHub release's files, linked by names that carry no version.
- It's on GitHub Pages, https://chomosuke9.github.io/WazzapClients/: `../.github/workflows/pages.yml` builds and
  puts it there on every push to `main` that changes it, the docs or the README. Links to its own files are relative.

## Capabilities and Constraints

- The site is in English only, like the app and its docs.
- Prebuilt packages are for Windows and Linux on amd64. macOS has none and isn't tested.
- The app can't make or take calls, and can't open view once media sent from official apps. The whole list is
  "Known limitations" in `../README.md`.
- Features WhatsApp doesn't have are off until enabled in Settings > Extra features. Those that show more than a sender
  meant to are called "Ethically gray features", and are described with their warning.
- Terms to keep: Bot builder, rule, flow, block, JavaScript bot, slash command, snippet, Extra features,
  Interactive message.

## Brand Commitments

- The name is WazzapClients, and the icon is the app's own (`img/icon.png`).
- WhatsApp's, Meta's and KLIPY's logos are never used. Their names only say what the app works with.
- The site says that the client is unofficial and unaffiliated, and that using one may violate WhatsApp's Terms of
  Service and get an account banned. That warning stays near the download.

## Evidence on Hand

- Screenshots rendered by the app itself with made-up chats: `img/`, `../docs/screenshots/`, and any other view through
  `go run ./cmd/screenshot` in the repository's root.
- Sizes of release v0.67.0: Windows installer 17 MB, Linux package 22 MB, single executables 60 MB.
- Documented in the repository: memory is returned after 10 idle seconds, about 2 MB for a connected idle background
  account (about 10 more for a big one's database), and transcripts in 38 languages.
- Example flows to import: `../docs/flows/`.
- Memory, CPU and processes of the developer's own app in real use, over ten minutes, watched on 25 December 2026 by `go run
  ./bench -pid`, which only reads what the system says about it: once from the moment it was opened (`bench/real.json`) and
  once from the moment its window was closed, half a minute after opening it (`bench/idle.json`). The page draws all of
  these files and isn't built without them. Three accounts were connected at the same time: a main one, a spare that isn't
  busy and a bot's that is very busy. The build was commit 9f1f90f, whose code went out as v0.68.0: the page's note on
  it says so, that the climb near the end with the window open came from using the app, and that most performance settings
  were turned up. They were: full-resolution previews, 128 MB of pictures, Least CPU, 64 MB of animated emojis and 4
  decoding at once, unlimited stickers, Lottie at 60 a second and the picker playing all. Not turned up: 200 messages loaded
  (the default is 400), animated emojis at 30 a second and memory given back after 10 seconds (both the default). Three
  accounts were never measured on the default settings. Measuring again means writing that note again.
- The same again of the main account alone (`bench/one-open.json`, `bench/one-closed.json`), with the other two offline. The
  default performance settings and emoji style came from a test build of the same commit that ignored the stored ones and
  didn't start the background accounts, so nothing of the developer's was changed.
- "<release> in a busy group", on `benchmarks.html`: what the latest release took on a private test server with made-up
  accounts, never on WhatsApp (`../cmd/crowdbench`), beside the release before it. GitHub measures each release as it's
  published, and the page reads the results from the branch `benchmarks` (`releases.go`): nothing there is typed by hand,
  and until a release was measured the page says so. The lines are the round whose highest memory is the median, and the
  other numbers are medians of three rounds. Memory is PSS with what was swapped out, as in the other charts. Times are
  rounded to two digits, and a difference from the release before is put in words only when it's 10% or more and no round of
  one reaches into the other's. GitHub's machines have no GPU, so with its window the app takes more there than on anyone's
  computer, and the page says that. Machines differ, so only memory is compared from release to release.
- The comparison's WhatsApp Web picture (`img/web-dark.webp`, `img/web-light.webp`) is the real one in Chromium, 25 December
  2026. The page's own elements were copied and filled with made-up chats; the incoming bubbles were rebuilt with WhatsApp
  Web's own colors, since the chat it was taken in has none. Three things were painted over afterwards, after what other
  captures of the real page show: a slash in the message box (now the empty box's placeholder and microphone), the
  communities' pictures (rounded squares, not circles) and the open group's last message in the list. Its background pattern
  shows, as part of the screenshot and on the owner's decision; the app itself still never bundles WhatsApp's own. The
  caption says the chats are made up.
- The comparison's pictures of the app (`img/app-*.webp`) are drawn by the app itself, with the same made-up chats: `go run
  ./cmd/screenshot -overlay listwide -ochat work -w 1650 -h 1031 -scale 1.1834`, with `-scheme` and `-light`, scaled to
  1600x1000. The build that drew them had changes the repository doesn't: those chats instead of the demo's, a list 495 dp
  wide (as wide as WhatsApp Web's), nobody with a status, names in the other picture's colors, and no encryption notice at
  the top of the chat. Everything else that looks different is the app: its rail, text sizes, unread chats' previews in
  white, and its own background pattern.
- WhatsApp Web logged in to the developer's main account, watched on 25 December 2026 by `go run ./bench -pid` from the
  moment it was opened: `bench/one-web.json`, drawn beside the app with the same account (`bench/one-open.json`,
  `bench/one-closed.json`). It was the developer's own Chromium 160.0.8184.0 and profile, in one tab, with one extension (36
  MB and 0.8 s of CPU), in a window as big as the app's (1707x1067) that wasn't in use. It had been opened a minute before,
  so it had little to catch up on, and was still using about 14% of a core after eleven minutes, for a reason nobody looked
  into: the page says it may take less later. Memory went up and down between 726 and 1,058 MB in the last five minutes, so
  the median says more than the end. Two crash handlers, 1 MB each, aren't in it.
- `bench/results.json` isn't on the page: the app with demo chats, WhatsApp Web's login page and Chromium alone, measured on
  25 December 2026 by `go run ./bench`. The owner had it taken off once there was a comparison with a real account, since
  its chart was easily taken for one. The means to play a chart back went with it.
- Absent, never to be made up: a comparison with WhatsApp's own Windows app, testimonials, user counts and press.

## Product Principles

1. Lead with lightness and bots, then the other things WhatsApp doesn't have. Parity gets a short mention.
2. Show the real app. Pictures come from the app, and numbers from a measurement or a release.
3. State the risk and the limits as plainly as the features.
4. Serve both audiences without mixing them: someone who only wants to chat never needs to understand code, and a bot maker
   reaches the reference quickly.
5. One source for the documentation: the repository's Markdown.
