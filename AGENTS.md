# AGENTS.md

Guidance for AI coding agents (and humans) working on this repository.

## Project

WazzapClients is a lightweight, native WhatsApp desktop client written in Go.

- **UI:** [Gio](https://gioui.org) (`gioui.org`), an immediate-mode GPU UI toolkit.
  Its text library `github.com/go-text/typesetting` is patched to use less memory, and
  Gio itself to let go of the pictures it drew: `patches/apply.sh` builds the patched
  copies in `third_party/typesetting` and `third_party/gio` (not checked in; run it
  after cloning). See `patches/README.md`.
- **WhatsApp protocol:** [`github.com/polymorfa/hypermeow`](https://github.com/polymorfa/hypermeow),
  branch `main`. It is a performance-focused fork of `tulir/whatsmeow` that keeps the
  upstream package names. Install it with `go get github.com/polymorfa/hypermeow@main`
  (tagged versions are retracted on purpose), then run `patches/apply.sh`: it's patched
  too (`patches/hypermeow.patch`, into `third_party/hypermeow`). Do **not** use upstream
  `go.mau.fi/whatsmeow`.
- **Goal:** look and feel as close to the official WhatsApp Desktop app as possible, while
  using a small fraction of its memory (no WebView, no Electron).
- **Calls:** [`github.com/purpshell/meowcaller`](https://github.com/purpshell/meowcaller),
  patched too (`patches/meowcaller.patch`, into `third_party/meowcaller`).

## Rule #1: read the docs before you write code

Gio is still pre-1.0. Its API changes between minor releases, and a lot of what you
remember (blog posts, old examples, training data) is **outdated or removed**. For example,
the event model moved from `gtx.Events(tag)`/`pointer.InputOp` to `gtx.Event(filters...)`/`event.Op`,
and `app.NewWindow()` became a zero-value `app.Window`.

**Every time you write or change code**, first check the current documentation for the
APIs you are about to use:

1. The version pinned in `go.mod` is the source of truth. Read the actual source when
   you're unsure: Gio is `third_party/gio` (`gioui.org@<version>` from the module cache
   plus `patches/gio.patch`) and go-text `third_party/typesetting` (upstream plus
   `patches/typesetting.patch`). Change them through the patches, not in `third_party`,
   which `apply.sh` overwrites.
2. API reference: https://pkg.go.dev/gioui.org (pick the version that matches `go.mod`).
3. Guides:
   - Learn: https://gioui.org/doc/learn/get-started, https://gioui.org/doc/learn/split-widget,
     https://gioui.org/doc/learn/common-errors
   - Architecture: https://gioui.org/doc/architecture/window, `/drawing`, `/input`,
     `/widget`, `/layout`, `/theme`, `/units`, `/text`, `/color`
4. Official examples: https://git.sr.ht/~eliasnaur/gio-example

The same applies to hypermeow: check its source, README, and the
[pkg.go.dev reference](https://pkg.go.dev/github.com/polymorfa/hypermeow) instead of assuming
upstream whatsmeow behavior. The fork adds and changes APIs (LID-first identities, and more).

Gotchas already found in the pinned version (v0.10.x):

- `layout.N`/`layout.S` clear only `Min.Y` and `layout.E`/`layout.W` only `Min.X`. Only
  `Center` and the corners clear both. Reset `Min` yourself if the child must shrink-wrap.
- Gio blends colors in linear space, so a translucent overlay looks much stronger than the
  same alpha in CSS. For subtle tints (wallpaper doodles), pre-mix an opaque sRGB color.
- The wallpaper's doodles (`wallpaper.go`) are Material Symbols in five sizes, each in
  the weight whose line is about 1 dp at that size (`icon.DoodlesBig` to
  `DoodlesMicro`, generated), packed at random on a 480 dp tile with rings and
  sparkles in the gaps, like WhatsApp's pattern; never bundle WhatsApp's own. A box
  that stands for a chat's background (the theme page's tiles, the member tag's
  preview) draws it with `wallBox`, so it shows the chat's doodles.
- `widget.Icon` caches only its last size and color. Icons come from `internal/ui/icon`
  instead, which caches a rasterized image per size and color.
- If a dependency fails to compile in a way upstream can't (e.g. an import cycle), run
  `go mod verify`. The module cache was once modified locally (probably by an IDE
  auto-import); delete that module version from `GOMODCACHE`, re-download it, and
  `go clean -cache`.
- A name in a chat (and a quote of it) takes one of 17 colors that chat gives its
  members, like WhatsApp Web's `WAWebChatParticipantColor`: each new author gets the
  first color nobody there has, then the one fewest have, so a person's color differs
  per group. The colors are the device's own, kept in the prefs (`memberColors`,
  `sendercolor.go`). WhatsApp's newer scheme, the last digit of the LID
  (`useWAWebDefaultProfileColors`, behind the `wa_web_default_profile_pics` A/B flag,
  off on the accounts we compared with), still colors initials and a group's placeholder
  (`personTint`).
- Text rendering supports bitmap color-emoji fonts (CBDT/sbix) but not COLR fonts such as
  Windows' Segoe UI Emoji, which renders monochrome. Noto Color Emoji (CBDT) isn't
  bundled (10.7 MB): `emojiset.FontPath` downloads it on first run (SHA-256 pinned),
  `LoadEmojiFont` maps it copy-on-write (`internal/mapfile`), and `refreshEmoji` loads it
  into a new shaper when it arrives. Tests, `cmd/screenshot` and `cmd/memprobe` load the
  copy in `internal/ui/testdata`.
- Where Segoe UI isn't installed text falls back to the bundled Roboto (`internal/ui/fonts`),
  as WhatsApp Web looks on Linux. `robotoLineHeight` patches its line height to Segoe UI's
  (1.33 em), which the layouts were measured with.
- Gio never tells go-text's font map the script (`SetScript`), so upstream found other
  scripts and symbols only in the families `typeface` names and their substitutes, at the
  weight asked for; the rest were boxes although installed. `resolveAnywhere`
  (`patches/typesetting.patch`) then searches every font by coverage,
  private use characters aside (opening an icon font for one took 37 MB).
- The shaper never switches fonts for a space, so a space after an emoji takes the emoji
  font's (very wide) advance. `narrowEmojiSpaces` in `internal/ui/fonts.go` patches the
  emoji font's space glyphs at load time.
- `layout.Flex` passes its cross-axis minimum to every child. Giving a row a minimum
  height stretches its labels and pins their text to the top. Use `vcenter`
  (`internal/ui/draw.go`) to make a row taller.
- A `Flexed` child must return the full width it was given. If it returns less, the
  `Rigid` children after it move left (see how `layoutListItem` applies `padRight`).
- `layout.Center` doesn't center a child that is larger than the box; it places it at
  0,0. Record the child and position it yourself.
- `LineHeightScale` defaults to 1.2 and multiplies `LineHeight`. Set it to 1 when you
  want an exact line height.
- `widget.Clickable` clips what it draws to its own size, so a badge or ring that sticks
  out past a button gets cut: draw it after the Clickable (see `railButton`).
- `widget.Clickable` registers its input area after drawing its content, so a Clickable
  wrapping a widget hides any Clickable inside it. Draw nested buttons afterwards, on
  top (see `layoutChatRow`), and use `hoverArea`/`rightClick`, which pass events through.
- Popups that must draw above later siblings (the emoji picker) use `op.Defer`, which
  keeps the local transform. Context menus instead open at `u.mouse`, the last pointer
  position in content coordinates. Inside a popup drawn under a transform (the emoji
  picker over the composer) `u.mouse` is in the wrong coordinates: track the pointer
  there yourself, as the picker's `panelMouse` does for its tone menu.
- `widget.Editor` paints all its text, and its caret, in one color and one font. When the
  composer's text has formatting or @mentions, the editor paints it transparent and
  `paintComposerText` (`composertext.go`) draws the text and caret itself (other boxes
  that take formatting, the status reply's and an announcement's reply's, go through
  `layoutRichEditor`, with a `richEdit` of their own). Bold and italic
  are faked (outline drawn twice, slant) so glyphs keep the advances the editor's caret
  and selection use. Color-emoji bitmaps ignore the text color, so the editor still
  paints them. `Editor.Regions` reuses the slice you pass it, so don't use it to append.
- Gio makes only its window thread DPI aware on Windows. While a drag holds the mouse
  capture, Windows then reports the pointer in DPI-unaware coordinates (divided by the
  display scale), so every dragged thing lagged the pointer. `dpi_windows.go` makes the
  whole process per-monitor aware at init.
- On Wayland a compositor composes soon after it sends the frame callbacks (niri
  about 3 ms after, at 165 Hz). Upstream Gio drew a frame only once the callback
  came, so any frame over ~3 ms waited a refresh and scrolling juddered between 6
  and 12 ms frames. `patches/gio.patch` draws an animating window's next frame
  ahead and has its present wait for the callback (`waitFrame`). The iGPU is shared
  (niri's compositing and other apps took ~75% of it while measuring): read each
  process's GPU time from `/proc/<pid>/fdinfo` (`drm-engine-render`).
- On Wayland Gio's patch scrolls a wheel notch 120 px (as on Windows) and a
  touchpad's deltas in pixels: `wheelNotch` eases notches only. A touchpad's events
  (about 125 Hz) are resampled at each frame's time, one interval behind
  (`padScroll`, `internal/ui/scroll.go`), from their timestamps
  (`scrollEventTime`, CLOCK_MONOTONIC); moved as they came, some frames got two and
  others none. Linux used to ease every delta as a notch, which lagged the fingers
  by ~200 ms at half their speed.
- Upstream Gio drew Wayland windows at the outputs' integer scale, rounded up (2
  on niri's 1.5), and the compositor scaled them down: 78% more pixels, blurrier
  text. `patches/gio.patch` draws at the compositor's preferred scale
  (`wp_fractional_scale_v1` with `wp_viewporter`); `bufScale` is what positions,
  scrolling and the metric go by, the pointer's enter position included: left
  in surface units, a tap before the pointer moved (niri scrolling the window
  under it) clicked at 1/1.5 of where it was, which opened "Invite a friend"'s
  mailto: again and again. Windows already drew at its fractional DPI.
- A page of the open chat took up to 22 ms to read. Backends that allow it
  (`PagesAsync`, `wa`'s) load the next page on a goroutine, `asyncAhead` rows ahead
  (`pageMessages`, `paging.go`); the demo's mock loads in place.
  A page drops messages from the other end only as far as that end won't load them
  again at once (`spare`): with 200 kept, or 400 in few rows (albums), a jump to an old
  message had both ends loading in turn without end, and the scrollbar wiggled.
  Once as many as may stay are loaded, a page loads by the messages past the screen, not
  the rows (`nearEnd`): a day of photos is one row, and thousands loaded for 80 of them.
- `material.List`'s scrollbar turns thumb drags into "scroll by N items" against a length
  re-estimated from the visible rows, so the thumb drifts from the pointer. Use
  `u.scrollList` (`internal/ui/scrollbar.go`) for every list. The open chat has a bar of
  its own (`messageList`, `convscroll.go`) over the loaded messages. Don't load a page
  while its thumb is dragged: the thumb's place is then on older messages, and a thumb
  near the top read page after page. Nor make it stand for the whole chat: in one of
  10k messages a pixel skipped too many to find any.
- Gio's shaper keeps up to 1000 color-emoji bitmaps decoded at the font's full 136x128
  (70 KB each) for good. The emoji picker draws its emojis as pictures from
  `u.emojiImgs` instead (`emojiimg.go`); scrolling it through Labels pinned ~70 MB.
  Message text does the same through styledtext's `Bitmap` hook (`textEmoji`), and
  labels through `hookLabel` (`label.go`, Gio's `widget.Label` with that hook;
  `labelEmoji`).
- Gio's renderer kept pointing at the pictures of its busiest frame (a truncated
  slice), so they stayed in the heap after they were gone from the screen.
  `patches/gio.patch` clears it. Each MB of animated emoji frames costs about 1 MB
  besides (its GPU copy, in system memory with integrated graphics), so
  `emojiAnims.endFrame` trims memory after letting go of many.
- Live heap raises the GC's target: at a GC percent of 200 every MB kept in the heap
  lets 2 MB more of garbage pile up before a collection. Animated emoji sheets
  (64 MB at most) took the app past 600 MB that way. Big pixel buffers kept a while
  go outside the heap (`offheap.NewRGBA`, freed by a cleanup once the picture is
  unreachable); never keep their `Pix` without the picture. Decoding an emoji
  makes about 1.5 MB of garbage a frame inside `x/image/webp` (90 MB an emoji),
  so each decoded sheet is kept on disk, compressed, in `<data>/emoji/sheets`
  (`emojiset.WriteSheet`, at most 256 MB, the sheets read longest ago going first)
  and read from there the next time (`ReadSheet`, offheap).
- Gio gives every `paint.ImageOp` a GPU texture of its own (mipmapped) and frees it
  after a frame without it. Don't play precomputed frames as an ImageOp each: every
  frame change made and freed a texture, thousands a second for a message of
  animated emojis, and the graphics driver's memory grew by gigabytes. An animated
  emoji's frames are cells of one sheet, drawn a cell at a time (`drawEmojiAnim`).
- Gio's shaper kept its last 1000 paragraphs laid out, whatever their size, and
  typing makes a new one of the whole paragraph with every key: 1200 keys in a
  message of 3,000 characters kept 270 MB until the window closed, and in one of
  12,000 900 MB. `patches/gio.patch` bounds the layouts and the outlines by bytes
  (`text/lru.go`). Bound a cache of what people write by bytes, never by entries.
- An editor as tall as its text, in a list's row, paints all of it every frame,
  and past 1000 runs of 32 glyphs its outlines no longer fit Gio's cache and are
  made anew: 30 KB of code in the flow editor took 100 ms and 200 MB of garbage a
  frame. `u.row.part` (`shownRow`, `scrollbar.go`) says which part of the row
  being laid out can show; give it to the editor as `Shown` (Gio's patch), as
  `codeEditor` does. Outside a list (`u.row.on` unset) leave `Shown` nil.
- `x/image/draw`'s `CatmullRom` allocates dst width x src height x 32 bytes (157 MB to fit
  a 12 MP photo to a screen). Downscale with `photo.Shrink` (`internal/photo`). Go's JPEG decoder
  keeps all of a progressive JPEG's coefficients (~7.5 bytes/pixel), so big pictures
  decode one at a time (`acquireDecode`).
- Animated stickers (`/sticker` of a video, GIF or animated WebP) are encoded by the
  system's ffmpeg, found on PATH and never bundled: lossy VP8, all that fits an
  animation in WhatsApp's 500 KB, needs libwebp (cgo). ffmpeg decodes videos and GIFs
  as PAM frames, which carry their size (ffmpeg turns phone videos upright); animated
  WebP is decoded here, since ffmpeg before 8.0 can't. Text is drawn on every frame in
  Go. The first 6 seconds get 90 frames, at most 30 a second, composed once into a
  temporary file that ffmpeg encodes at the best quality under 1 MB (`search`). Its
  `-compression_level 6` took 14 times as long as 4 for 2% less.
- `golang.org/x/image/webp` can't read animated WebP. Animated stickers go through
  `internal/webpanim`; `stickerFrame` (`player.go`) plays the ones on screen.
  GIFs are MP4s: `gifFrame` (`gifplayer.go`) plays the ones on screen in their bubbles,
  muted and looping (`Player.SetLoop`), at most `maxGIFs` at once.
- Lottie stickers (`isLottie`, mimetype `application/was`) are a zip holding
  `animation/animation.json`; WhatsApp Web plays them with lottie-web 5.12.2's SVG
  renderer. `internal/lottie` draws them in Go, a frame at a time at the size shown
  (`runLottie`, at most 30 a second unless Settings > Performance > Advanced > Stickers says otherwise, `lottieFPS`), with no allocations per frame. Match lottie-web,
  not rlottie: rlottie applies a masked solid's opacity twice, among others. Keyframe
  times are the composition's (not less the layer's `st`); a precomp's layers play
  at its time less its `st`, stretched. `TestGolden` compares frames with references
  rendered by either (see its comment). A premium one's effect is
  `animation/animation_secondary.json`, played once at 387% of the sticker, centered
  (`stickerfx.go`): on its first play (`sticker_fx_seen` pref) and on each click.
  Clicking any animated sticker plays it past the players' cap; `makeRoom` stops
  others (benched while on screen) until it fits `playerBudget`. The picker's
  stickers and GIFs play in a budget of their own (`previewBudget`, `maxPreviews`):
  sharing the chats' 24 MB, only ~7 of a picker's 512 px stickers played. A player
  that finds no room in its budget sets `noRoom`, and `animFrame` stops it and starts
  it again once what it needs fits (`players.waiting`); it used to keep its slot and
  stay still until it left the screen.
- Media links expire: the CDN signs a direct path until its `oe` (hex unix time) and
  answers 403 after it. A favourite sticker keeps the link it had when it was
  favourited, so most old ones are dead. Only the phone brings media back: a media
  retry receipt (`SendMediaRetryReceipt`, sent to your own phone whoever sent the
  message) asks it to upload a message's media again, and `events.MediaRetry` brings
  the new path. A synced sticker asks through a chat message with its file, yours
  first (`internal/wa/reupload.go`). Its `.gone` marker names the link that failed,
  so a sync or send that brings another link lets it download again. In practice
  the phone answers most requests with a file under a key it doesn't send (the
  answer holds the path alone, and no stored copy's key opens it), though some keep
  theirs, so a sticker asks once and is marked gone when the file fails its hash check.
  Some stickers of WhatsApp's own packs (Chomp, Flump) come with a link to a
  file under other keys than the message's, which nothing can read; phones
  show them from the pack they have. A chat sticker is given the file kept
  here under its SHA-256 (an added pack's, a synced one) instead of being
  downloaded, and one marked failed looks there again whenever such a file
  comes (`keptSticker`, `keptGen`, `internal/wa/media.go`), only for a
  sticker this account knows; a wipe of the account's data (logging out)
  removes its media files, which the next account linked here never had.
  Work that began before a wipe and ends after it (a send's recent
  sticker, a media retry's answer) writes through `sameAccount`. A media retry's new path is tried by the next
  download and stored only once it works (`keepAnswer`): stored with a key
  that couldn't open its file, it went on to whoever the sticker was sent
  to. It stays in memory until a download works with it or shows its file
  unreadable (a timeout tries it again), and a synced sticker that asked
  through a chat copy under other keys opens it, and keeps it, with the
  copy's keys. A sticker whose link expires within a day (`staleMargin`) is
  uploaded again from its file as it's sent (`stickerUpload`).
- A sticker app's pack is a `stickerPackMessage`: a zip ("WhatsApp Sticker Pack Keys",
  mms type `sticker-pack`) of its stickers, named in the message, and the tray icon,
  plus a picture ("WhatsApp Sticker Pack Thumbnail Keys", `thumbnail-sticker-pack`).
  WhatsApp's own packs are `wa.me/stickerpack/<id>` links; their stickers, with media
  keys, come from `static.whatsapp.net/sticker?cat=sticker_pack_data&id=<id>`, which
  leaves the Lottie packs (Flump, Chomp...) out unless asked with `lottie=1`. No app
  state action syncs installed packs between devices (`internal/wa/packs.go`). A
  zip's stickers have no link: the first send uploads them.
- An album's `albumMessage` is no message here, but phones reply to it, pin it and react
  to it by its ID. `Quote.Album` marks such a reply (its text is made from the counts the
  quoted albumMessage carries), `AlbumMessage` finds the album's first stored picture for
  a jump, and `albumTarget` moves what's done to the album's ID to that picture. A reply of
  yours to one is to its first picture with `Message.Whole` set, which `quote` turns into
  the album's ID and an albumMessage of its counts. Only
  payloads hold an album's ID, so both search them. A grid takes every picture of its
  album, whatever came in between, with the captions under it. The album is one message to
  act on, as on phones: its menu (any tile, caption or the bubble; `albumMenuItems`), the
  reaction bar (`reactTarget`) and the buttons beside it react to and pin the album's ID
  (`Message.Whole` in `React` and `PinMessage`), and forward, star, keep, download
  (`SaveMedia` takes them all) and delete every picture. One picture alone is acted on from
  the viewer.
- A chat keeps its latest `model.PinsMax` pins, each until it ends (`pin_until`, from
  `messageAddOnDurationInSecs`; none means never): `setPin` drops the rest, as WhatsApp's
  clients do, since no unpin is sent for a replaced one. Pinning asks for how long
  (`pinChoices`, `internal/ui/pins.go`). History sync has a message's pin
  in its `pinInChat` or `messageAddOns`.
- Reactions in a community's announcements come, and must go, as `encReactionMessage`s,
  encrypted with the message's secret and the reactor's LID (`decryptReaction`,
  `internal/wa/reactions.go`). So are replies to one (`encCommentMessage`, text only,
  `internal/wa/comments.go`), kept in `wz_comments` and not as messages; their stanza's
  `<meta thread_msg_id thread_msg_sender_jid>` names the announcement, and one that can't
  be decrypted shows nothing. Both are sent with `SendRequestExtra.Meta`: with it
  hypermeow sends to announcements as your LID. They notify no one, as on WhatsApp, and
  WhatsApp syncs none from before linking.
- Someone else's Lottie sticker, and its effect, is mirrored in the chat (`drawSticker`),
  so it faces the middle from either side. Flip inside `paintCoverFlip`'s clip: a clip
  under a mirroring is a path, and the effect's would be a screen-sized one.
- One picture of `imageCache` serves every place that shows it (a bubble, a quote, a
  gallery tile): `get` decodes one again when a bigger place asks. Photos decode to fit
  330 dp, so a tall one is scaled up in its bubble unless Settings > Performance >
  Full-resolution previews is on (`getWide`).
- A video note is a `ptvMessage`, the same protobuf as a `videoMessage`, so its stored
  blob doesn't say which it was. It keeps `media` = `MediaVideo`, `Message.Round` is read
  from the payload, and `asVideoNote` turns the blob back when it's forwarded or quoted.
- A video you send goes with a JPEG of its first frame and its size (`videoStill`,
  `internal/wa/files.go`, through `video.Still`, on the upload's goroutine): without them
  phones that haven't downloaded it showed a gray box of any size. GStreamer's first
  (prerolled) frame comes at the video's own size, so `Still` waits for a scaled one.
- Videos use the OS's decoder, never a bundled codec (`internal/video`). The Windows
  backend calls COM through `syscall.SyscallN` without cgo: convert pointers to
  `uintptr` inside the `SyscallN` argument list, and read `double` results from `r2`
  (Go returns XMM0 there). Media Foundation's memory goes back only with `MFShutdown`,
  so each player starts and shuts it down. The Linux backend (`video_linux.go`, cgo,
  which Gio needs on Linux anyway) runs GStreamer's playbin into an appsink, opened
  with `dlopen` so the app starts without GStreamer (then ErrUnsupported); its
  preamble declares the few GStreamer types it reads (GstMessage's type, GstMapInfo)
  instead of needing headers. It decodes in software: loading the VA plugin opens
  every GPU, which woke a laptop's sleeping NVIDIA GPU (2.6 s before the first video,
  and ~70 MB of drivers), so hardware decoders get rank 0 unless `WAZZAP_HWDEC=1`.
  libav's decoders get 2 threads (`max-threads`; by default one per core, ~90 MB more
  for a 1080p video), and a closed player hands the C heap back (`malloc_trim`).
  Never set playbin's own `mute` or `volume`: they set the sound server's stream, and
  PulseAudio and WirePlumber remember that by application name, so one muted GIF left
  every later voice message and sticker silent, restarts included. A `volume` element
  right before the sink does it (`wz_audio`; in `audio-filter` it lags by playbin's
  1 s queue).
  Its tests make media with ffmpeg and skip without GStreamer's plugins. The viewer's video UI is `videoview.go`;
  `WAZZAP_DEMO_VIDEO=<file.mp4>` makes `-demo` play that file.
- Upstream's `widget.Editor` ignores Ctrl+Backspace and Ctrl+Delete wherever
  `key.ModShortcut` and `key.ModShortcutAlt` are both Ctrl (everywhere but macOS): its
  shortcut branch returns before the word delete. `patches/gio.patch` lets them through.
- Privacy mode hides what is drawn between `u.hiding` and its restore: every kind of row
  in a chat (album, sticker run, scheduled, system...) and banner calls it itself. What's
  hidden takes the room it takes shown: size a picture by `clearImage`, never by the
  blurred one, which is 12 px across.
- What privacy mode hides is of four parts, each with a switch (`privacyParts`): profile
  pictures, names, the chat list's previews and messages. `u.hiding` takes the part of
  what it wraps; a name, picture or preview inside something of another part says so with
  `u.as` or `u.labelOf` (a label takes what hides it as it's made, not as it's laid out).
  Text that names someone (a system message, a preview with a mention) is of both parts,
  and hidden with either. Never set `u.secret` yourself: `u.unhidden` shows something.
- A list in the composer: a line's leading "- " or "* " is drawn as a bullet
  (`bulletAt`, `composertext.go`), and `listKeys` reads Shift+Enter (Enter too, when
  it adds a line) before the editor: it starts the next item, or ends the list on an
  empty one (`composerNewLine`).
- Gio stenciled every path again every frame, and every visible row was laid
  out and encoded again while a list scrolled. `patches/gio.patch` keeps a
  path's coverage (the coverage cache) and draws a call added with
  `CallOp.AddRaster` from a picture of it, and `internal/ui/rowcache.go`
  replays the rows of the open chat and the chat list that didn't change,
  while a list is being scrolled (the wheel, the touchpad or its thumb). A
  replayed row's layout doesn't run, so anything a row reads that can
  change without input, a backend event or the notify function must be in
  `rowKey`, and a row that animates must ask for its frames with
  `gtx.Execute(op.InvalidateCmd{})` (rows that do are laid out live).
  Stickers, GIFs and animated emojis ask for frames from their players'
  goroutines and stop after a frame that didn't draw them: drawing one
  counts in `u.liveDraws`, which keeps its row live too. A row whose
  layout hands something to what's drawn after the list (a day chip, which
  `layoutFloats` draws) is never reused.
  Caches that evict what wasn't drawn in a frame (`imageCache.endFrame`)
  never hear of a replayed row's pictures: the keys a row asks `u.images`
  and `u.emojiImgs` for are recorded with it and marked drawn when it's
  replayed (`imageCache.touch`). Without that, avatars and emojis of rows
  on screen were evicted, and flickered to a placeholder the next time
  their row was laid out. A new cache like them needs the same.
  Settings > Performance > Reuse rows while scrolling turns it off.
- `Backend.Pref` (`internal/wa`) keeps the preferences it read in memory:
  the UI reads some every frame, and each read was a query. Write them with
  `SetPref`, or call `forgetPrefs` after changing `pref:` keys another way.
- `f32.Rectangle` no longer exists. `image.Rect` normalizes swapped corners, so build an
  `image.Rectangle{Min: ..., Max: ...}` literal when `Max` is computed from `Min`.
- `gtx.Disabled()` blocks `gtx.Execute` too, so a disabled context can't ask for the
  next frame. Step animations with the enabled context before disabling it.
- A disabled context still registers its input areas, and Gio hit-tests them: they
  read no events but block every handler underneath. Draw anything fading away with
  `fadeOut` (`anim.go`), which also pushes a `pointer.PassOp`.
- A `ScrollToEnd` list drops a trailing child of height 0 when it trims to the
  viewport, then stops following the end. Rows that grow in start at 1px.
- `paint.PushOpacity` draws into an offscreen texture that Gio keeps, at the largest
  size ever needed, until the window closes. A fade of the whole window would pin
  ~16 MB. Keep opacity layers small (see Animations).
- Gio stencils every path over its whole bounding box, every frame, into a coverage
  texture that, like the opacity one, never shrinks. A rounded clip around big content,
  or a big `clip.RRect` fill, costs a screen-sized texture. Fill rounded rectangles with
  `fillRRect`/`paintRRect`, which only stencil the corners, and round a big panel's
  corner with a mask (`roundCorner`) instead of clipping it.
- Gio blends every pixel of every draw, even one an opaque draw covers later. On a
  2560x1600 window at 165 Hz with integrated graphics a full-window fill takes about
  0.2 ms of every frame, and frames used to fill each pixel almost four times. Don't
  paint a background under something opaque: the card around the panes has none,
  the wallpaper's tile has its background in it, and list rows on the panel paint
  nothing at rest (`rowBg`).
- Task Manager's GPU % follows the GPU's clock, which drops with the load, so it
  barely moves when a frame gets cheaper. Measure the GPU time per frame with the
  `\GPU Engine(pid_<pid>_*engtype_3D)\Running Time` counter (100 ns units) during a
  `memprobe -scroll` run. Gio presents through a blt-model swap chain, so DWM copies
  and composes every frame (about as much GPU time again).
- Gio's window thread waits for the UI goroutine while it delivers an event. Never
  `SendMessage` to the window from the UI goroutine (it hangs both); post instead,
  as `desktop.SetWindowIcon` does. `Window.Perform` and `Window.Option` wait for the
  window thread too: outside a frame (a tray or notification request), call them on
  a goroutine of their own, as `host.show` raises the window.
- The window's size and whether it's maximized are the app preference `window`
  (`internal/ui/windowsize.go`), read as the host starts and written when the
  window loses focus or closes, not while it's dragged. Gio says a minimized
  window on Windows is Windowed at the size it had, maximized or not: ask
  `desktop.Minimized`.
- WinRT interfaces are called through vtables (`internal/notify`). Don't trust
  remembered IIDs: one wrong digit is E_NOINTERFACE. Windows PowerShell 5.1 reads the
  real ones and the method order from the system metadata, e.g.
  `[Windows.UI.Notifications.ToastNotification].GetInterfaces() | % { $_.FullName + " " + $_.GUID }`
  after loading the type with `, Windows.UI.Notifications, ContentType = WindowsRuntime`.
- Gio keys a path's GPU data by where the path was recorded, so a `clip.RRect`,
  `clip.Ellipse` or `clip.Path` built into the frame's ops is tessellated and uploaded
  to a new GPU buffer every frame. Shapes from `roundShape` (`memo.go`) are recorded
  once per size and drawn anywhere; `fillCircle` and `paintRRect` use them.
- Don't set a Go memory limit (`SetMemoryLimit`/`GOMEMLIMIT`). Once a long session's
  live heap nears it, the GC runs back to back on several cores, and scrolling the
  chat list went from ~5 to ~100 s of CPU (`memprobe -scroll 1200 -ballast 60`).
- A rectangle clip under a transform that isn't a whole-pixel offset becomes a path
  too, and text outlines are rebuilt. `moveBy` rounds to whole pixels; `pushFx` counts
  real scales in `fxDepth`, under which `paintRRect` draws one path (no seams).
- Gio's shaper caches every bitmap glyph's decoded picture, and the drawing of whole lines
  of them, for good. The 3D emoji style swaps the emoji font's pictures through
  `Font.BitmapHook` (a go-text patch) and gives the UI a new shaper when the style
  changes or pictures arrive (`refreshEmoji`, `emojistyle.go`). Emojis in message
  text and labels are drawn by bitmap hooks (`styledtext`'s `TextStyle.Bitmap`,
  `hookLabel`'s) instead of the font, animated or still; a glyph's face is the top 16 bits of its `text.GlyphID`.
- Gio clips a color-emoji bitmap to the bitmap's own size (about 136x128) before
  scaling it to the font size, so above ~109 px only its top left corner shows. The
  photo editor lays text and emoji out at most `markTextPx` tall and scales them up.
- A pointer area also gets the presses on whatever is drawn inside its clip, buttons
  included: a click on the flow editor's Fit went to the canvas under it too, which
  let go of the selected block. Pop the area's clip before drawing what lies over it
  (`flowCanvas`).
- `math.Round` rounds a half away from zero, so tiles at -0.5 and 255.5 land 257 px
  apart, with a line of what's underneath between them. `nearest` (`flowcanvas.go`)
  rounds a half up on either side of 0.
- Key events go to whoever asks for them first in a frame. `updatePaste` reads Ctrl+V
  before the composer does: files or a picture on the clipboard (`internal/osclip`)
  open the send view, and anything else is handed back with `clipboard.ReadCmd`.
- On Linux `osclip` runs wl-paste or xclip, which asks the clipboard's owner for the
  data. When that's this app (text copied from a chat), Gio's window thread has to answer, so
  calling it from the UI goroutine deadlocked until Hyprland dropped the app. Ctrl+V reads
  it on a goroutine (`pasteFiles`, then `takePaste`); never read the clipboard on the UI goroutine.
- Upstream Gio never answers a `clipboard.ReadCmd` when the clipboard is empty, and then
  ignored every later read from the same tag: one Ctrl+V with nothing copied broke pasting
  until a restart. `patches/gio.patch` fixes the router and the Wayland driver. On Hyprland,
  test the real window with `hyprctl dispatch "hl.dsp.send_shortcut({mods='CTRL', key='V',
  window='address:0x…'})"` (the Lua config's syntax) and `grim`.
- The slash command picker reads Up, Down, Tab and (when it picks) Enter before the
  composer does, in `slashKeys`, and only while it offers rows; otherwise the editor
  moves its caret with them as usual. In a command's text that takes @mentions
  (`Option.Mentions`, /whisper's text) the mention picker shows instead, and it
  takes Enter first (`slashTakesMentions`).
- `@admin` and custom mentions are the group mentioning itself: the text holds
  `@<group JID>`, a `GroupMention` in `ContextInfo` gives that its name, `MentionedJID` says
  who's notified, and the message goes in a `GroupMentionedMessage`. All of a message's
  `@<group JID>` show the same name (WhatsApp Web maps names by JID), so further names
  go under JIDs made up from the group's: its digits with `<n>` after them
  (`model.GroupNameJID`, `Draft.GroupNames`). Phones show a group mention only for a
  JID WhatsApp takes (`WAWebWidValidator`: up to 20 digits, no leading zero; a dash only
  before a 10-digit timestamp). The name and the group a tap opens both come from the
  JID, so tapping a made-up one says you aren't in that group; no spelling of the
  group's own JID gets a second name.
- Calls go through [`github.com/purpshell/meowcaller`](https://github.com/purpshell/meowcaller)
  (`internal/wa/livecall.go`; `calls.go` beside it makes the cards in the chats): pure Go, WhatsApp's call signaling and media (its MLow
  codec) on the hypermeow client. It reaches into the client's `nodeHandlers` by
  reflection for `<call>` and `<ack>`, so `setupCalls` runs before the client connects
  and `TestCallsInstall` fails if a hypermeow bump breaks that. It carries 16 kHz mono
  frames of 60 ms and H.264 access units (Annex B) and has no devices or codecs for
  pictures: `internal/callio` has them. Its callbacks come from its own goroutines;
  call back into it from another (`videoState`). One call at a time; a background
  account lets the phone ring. Calling a group calls all its members
  (`GroupCallByIDWithOptions`, experimental in meowcaller; 2 to 31 others): the roster
  comes through `OnGroupState`, and every video frame with its sender
  (`OnParticipantVideoFrame`, which fires beside the one `ReceiveVideo` sink, so the
  sink stands back once a sender came), each sender getting a decoder. Nothing says
  when a group member's camera goes off, so a video without frames for 4 s is taken
  down (`watch`). WhatsApp refused meowcaller's group offer with error 427 on the
  caller's own entry until it carried the capability blob WhatsApp Web sends there
  (`patches/meowcaller.patch`; an `<ack class="call" error=…>` in `wazzap.log` under
  `-debug` shows a refusal). The camera is any the system lists (`callio.Cameras`:
  Video4Linux's, DirectShow's on Windows), chosen on Settings > Video & voice or by
  the arrow of the call's camera button (`model.PrefCamera`,
  `SetCallCameraSource`): OBS's virtual camera is one, where there is one (on Linux
  it needs the v4l2loopback module). The last source, `callio.StreamSource`, needs
  nothing: the camera's ffmpeg listens as an RTMP server on this computer
  (`callio.StreamURL`) for OBS, or anything, to stream to. The sound's echo cancellation and noise suppression are the sound
  server's (`callio.OpenEffects`: module-echo-cancel, loaded for the call), none on
  Windows yet. This first version was made to work, not
  to be cheap: each video direction, and your own preview (your camera's H.264 decoded
  again), is an ffmpeg process, and every picture is a new `image.RGBA`.
- A call's stanzas don't say that this computer took part in it, so `onCall` would store
  one answered here as missed: a call started, answered or declined here is taken out of
  `b.calls` and stored by `callSession.record` as it ends. `model.LiveCall` is the call
  going on, `model.Call` its card.
- Calls stay on the computer the account is on: `CallEvent` doesn't go over the wire, and
  `remote/client`'s `StartCall` only says so.
- ffmpeg decoding H.264 from a pipe stays 16 frames behind with `-fflags nobuffer`
  (it never learns there's no reordering). `-flags low_delay -threads 1 -probesize 32`
  hands each picture out a frame later (`callio.NewDecoder`). The camera's ffmpeg
  can't be asked for a keyframe, so it makes one a second, and x264's `aud=1` marks
  where each access unit ends (`splitUnits`).
- hypermeow doesn't parse a group's `<general_chat/>` (a community's General chat).
  `markGeneralChats` (`internal/wa/communities.go`) asks for the joined groups again
  through `DangerousInternals().SendGroupIQ` on connect and reads it from the raw nodes.
  Run the app with `-debug` to see raw nodes in `wazzap.log` when something is missing.
- Since November 2026 WhatsApp delivers status updates as `<status from="status@broadcast">`
  stanzas, encrypted like a `<message>` (some phones still send `<message>`). hypermeow
  acked and dropped them without a log line: `patches/hypermeow.patch` decrypts them.
  When statuses stop arriving, run with `-debug` and grep `wazzap.log` for
  `status@broadcast` to see whether stanzas come at all.
- WhatsApp now sends most message edits as a `secretEncryptedMessage` (MESSAGE_EDIT),
  decrypted with `DecryptSecretEncryptedMessage`, not as a `protocolMessage`. History
  sync (`ParseWebMessage`) hands an edit out as the new content under the original's
  ID with `IsEdit` set. `parse` turns all three into an edit; `putMessage` never lets
  the original coming again overwrite an edited text.
- SQLite uses a partial index only when the query's WHERE repeats its condition: it
  can't tell that `media IN (?, ?)` or `media = ?` means `media != 0`, and read every
  message for the Media panel until `galleryWhere` said so. A sort also reads every
  column it returns of every row it sorts, so the gallery sorts rowids alone and reads
  the page's rows after (each one's payload is decoded).
- modernc's SQLite binds every statement of a multi-statement `Exec` from the first
  argument, so positional `?` in a second statement gets the wrong values. Use
  numbered `?1`, `?2` (as `deleteChat` does) or separate `Exec` calls.
- History sync sends system messages ("Alice added Bob") as stubs: a `WebMessageInfo`
  with `MessageStubType` and `MessageStubParameters` and no message, which
  `ParseWebMessage` drops. `onHistory` reads them first (`historyStub`), and live group
  notifications, pins, timers and security code changes become the same stubs
  (`internal/wa/system.go`). `WebMessageInfo.key` is a required proto2 field, so a stub
  stored alone needs `AllowPartial` both ways, or it marshals to nothing.
- Poll votes and event answers are encrypted with the poll's or event's message
  secret, which hypermeow stores as messages arrive. It decrypts votes
  (`DecryptPollVote`) but not event answers; `decryptEventResponse` (`internal/wa/polls.go`)
  does those the same way. hypermeow can't send an event answer (it has no stanza
  type for it), so the app shows answers but doesn't send them. Your own votes are
  stored under `meVoter`, since they come from your phone number or your LID.
- A group's delivery receipts mostly come grouped: a `<receipt>` without a participant,
  holding `<participants message_id="…">` with a `<user jid t type="delivery|read|inactive"/>`
  each. hypermeow hands each user out as an event of its own (before November 2026 it
  missed their ID and type too). `groupedReceipts`
  (`internal/wa/receipts.go`), the client's `RawNodeHandler`, reads them itself, storing
  them at once, and passes the node on without its users, which hypermeow still acks.
- WhatsApp sends view once media only to the phone. Linked devices get a stanza with
  `<unavailable type="view_once"/>` and no ciphertext, which hypermeow hands out as an
  `events.UndecryptableMessage`; `onUndecryptable` stores it as a `KindViewOnce`
  placeholder (`OnPhone`). A reply quoting it often carries its media key, and
  `fillViewOnce` gives the placeholder that media. While one is shown the window is kept
  out of screenshots (`desktop.BlockCapture`, `SetWindowDisplayAffinity` posted to the
  window's thread through the drop target's subclass). View once text is an
  `extendedTextMessage` with `viewOnce` set, which linked devices get the same way;
  one that comes with its text (or that you send: the send button's menu) opens in a
  dialog.
- Scheduled messages are WhatsApp's own (`internal/wa/schedule.go`): a
  `conditionalRevealMessage` goes to everyone when scheduled, the real message
  AES-256-GCM-sealed under a random 32-byte reveal key, and the stanza carries
  `<meta type="scheduled_message" st="<unix s>"><key rkid="…">key</key></meta>`
  (`SendRequestExtra.AdditionalNodes`), which the server keeps and hands out then.
  Cancelling is a `MESSAGE_UNSCHEDULE` protocol message with no meta, sent with
  `edit="7"` like a delete for everyone (hypermeow's patch); a meta with an empty
  key, as Baileys sends, makes the server close the connection.
  WhatsApp takes 10 minutes (to the minute) to 14 days ahead, 30 per chat (error 419).
  Your phone's linked devices get its stanza with that same meta, key included
  (and history sync has it, `scheduledMessageMetadata`). Recipients get nothing but the
  sealed message until its time; then the server sends each of their devices a
  `<notification type="mex">` from the sender whose `NotificationScheduledMessageReveal`
  JSON holds `rk` (the key, base64), `rkid` and `st`, and the sender's devices get
  `NotificationScheduledMessagePost` (`status` SUCCESS, or an `error_code`). Both are
  read in the `RawNodeHandler` (`noteScheduledMex`). Until a key opens it, a scheduled
  message is kept in `wz_scheduled` and shows nothing; `runScheduled` reveals each at
  its time through `parse`. A file (`ScheduleFile`) is uploaded when it's scheduled
  and sealed as its media message; each goes alone, never in an album, and is kept
  locally (`keepSent`) under its ID so it shows without a download. The send button's
  menu (right click, a 450 ms hold or Shift+F10; the send view's too) and
  Ctrl+Shift+Enter open Schedule message (`internal/ui/scheduled.go`). The /schedule jobs of earlier versions go to
  WhatsApp once online (`auto.migrate`), or from here when too soon for it.
- Zaps (WhatsApp first called them Instants) are camera photos and videos that open once,
  like view once, but come to linked devices with their media: an `instantImageMessage`
  (field 135) or an `instantVideoMessage` (field 140, missing from hypermeow's protobufs, so
  `instantVideo` reads it from the unknown fields). They're stored as `KindViewOnce` with
  `Message.Zap` (`internal/wa/zaps.go`), open for a day after they're sent
  (`model.ZapLifetime`, WhatsApp Web's `WAWebInstantsExpiry`), and their sender can open
  their own again. Opening one sends a played receipt; one played on another of your
  devices (your played or played-self receipt) is opened here too (`openedElsewhere`).
  The send view's bolt (hidden while `zapSending` is false: phones without Zaps dropped
  them silently, no delivery receipt) sends a photo or video as one (`Attachment.Zap`): it goes with
  `mediatype="instant_image"` or `"instant_video"` (hypermeow's patch), and a video's copy
  in the unknown fields is set again after the upload (`setInstantVideo`). WhatsApp takes
  them from its camera only; the app sends any photo or video.
- Any other `events.UndecryptableMessage` (unless its sender marked it `decrypt-fail="hide"`)
  is stored as a `KindWaiting` placeholder, "Waiting for this message". hypermeow sends a
  retry receipt, and the decrypted copy that comes back under the same ID replaces it in
  `putMessage` (and counts as new then); one that shows nothing drops it (`dropWaiting`).
- While a chat's Restricted chat (Advanced chat privacy) is on, members' phones leave linked
  devices out: their messages come as `<unavailable type="sender_drop"/>`, hypermeow's
  request to your phone for them is answered empty ("Missing response in item #1"), and
  the server refuses anything a linked device sends there (deletes too) with error 421.
  For a group it comes as a `NotificationGroupLimitSharingPropertyUpdate` mex
  (`noteGroupLimitSharing`). Such a message is a `KindWaiting` with `Message.Restricted`
  (kept in `wz_messages.restricted`), drawn as not available while restricted chat is on.
  Nothing asks again once it's off, so `setLimitSharing` asks your phone again for the
  chat's waiting messages then, and a waiting message's menu has Request again
  (`internal/wa/waiting.go`), every page of 200, one message a request as every client asks (hypermeow,
  Baileys, whatsapp-rust), a second apart, none older than 14 days (WhatsApp Web's limit);
  your phone sends them then. Turning it on or off is noted in
  the chat (`CHANGE_LIMIT_SHARING` stubs, `limitSharingSystem`, `NoticeRestricted`). A
  message deleted while it's on comes as a delete (`edit="7"`, or `"8"` from an admin)
  encrypted with a sender key never shared with this device, which doesn't say what it
  deletes, and the phone then has no copy to send: the delete is kept (`wz_lost_revokes`),
  and a waiting message that came while it was on (not one that just failed to decrypt)
  and that the phone answers empty for once it's off is marked deleted by
  one of them (`phoneLacks`), its sender's own first, but only for a request made while
  it was off and still off since (`askedMsg`'s epoch, a count of the chat's changes: their
  times are in seconds, and on and off within one went unseen). Asking again offline waits for the next
  connection, and after a start every chat where it's off is looked through
  (`resumeWaiting`; also every waiting message of the chats older versions left unmarked,
  until each chat's pass gets through: `legacyChats`, kept in `wz_meta`). `Message.Restricted` says how a message came, not that it's still on.
- A contact's security code changing is a system message (`E2E_IDENTITY_CHANGED`) that
  WhatsApp shows in the chat without making it the chat's activity. It's stored with
  `wz_messages.quiet` set (`quietStub`): it never bumps `last_ts`, is never the list's last
  message (`chatQuery`) and doesn't list a chat (`listed`); the UI skips it the same way
  (`quietMessage`). History sync brings one for nearly every contact: counted, they
  listed ~2000 empty chats.
- Status privacy's Allow sharing (whether those who see your updates may share
  them to their own status) is **not synced to linked devices**: no app state
  action holds it, and the `<privacy>` categories have none either. Each update
  a status carries says what its poster chose in
  `ContextInfo.featureEligibilities.canBeReshared`, and an update your phone
  posts sets the account's setting here from it, the newest winning
  (`noteStatusSharing`, `internal/wa/statusreshare.go`); off until one does. A
  status may be reshared when that says so, or when it mentioned you privately
  (`RESHARED_FROM_MENTION`), never a group's, an audio one or a channel's post.
  A reshare is the same media under the same keys, its song's attribution kept,
  posted as yours without the poster's name, with
  `statusAttributionType` RESHARED_FROM_POST (RESHARED_FROM_POST_MANY_TIMES once
  it's a reshare already) and a RESHARE `statusAttribution`, as phones send it.
  Text statuses' payloads aren't kept, so an old one's allows can't be read.
- Status privacy is the `status_privacy` app state action (regular_high, index
  `["status_privacy"]`): a mode, the people of that mode's list only, and every
  audience of your own (`customLists`, the chosen one `isSelected`). The other
  modes' people are kept in `wz_meta` from the actions that named them, and a
  change is sent as a whole new action built on the last one
  (`internal/wa/statusprivacy.go`). A phone that never changed it syncs none:
  once app state synced in full, the server's list (`GetStatusPrivacy`) stands
  for it. Hiding a contact's statuses is `userStatusMute` (`["userStatusMute",
  jid]`). WhatsApp Web takes a mutation of any version up to the newest it
  knows, so the versions sent stay low.
- hypermeow sends to status@broadcast's list as WhatsApp's server keeps it
  (`GetStatusPrivacy`), which knows only My contacts, except and Only share with:
  with close friends or an audience of your own chosen, it's whichever of those
  was chosen last, and a status once reached the one person on an old Only share
  with list. `statusAudience` works the recipients out from the synced setting
  and passes them as `SendRequestExtra.StatusRecipients` (the patch); before the
  setting syncs, the server's list stands. It labels close friends and custom
  audiences (`ContextInfo.statusAudienceMetadata`, which viewers show as a chip on
  the picture): a custom audience as type CUSTOM_LIST (2, missing from hypermeow's
  enum), without which phones ignore its name, and each update with a random
  `posterStatusID`, as phones send. WhatsApp shows the statuses of
  saved contacts only (`savedContact`).
- Who saw your status is their read receipts of it (`from="status@broadcast"`, the
  viewer as participant), kept in `wz_receipts` under `status@broadcast`
  (`onStatusView`); a reply is a message in the replier's chat whose quote's
  `remoteJid` is `status@broadcast`, pointed at from `wz_status_replies` as it arrives
  (`noteStatusReply`; replies from history sync aren't). Both go when the status expires.
- A status that mentions you or a group doesn't say so itself: the poster's phone sends
  a `statusMentionMessage` (to your chat with them) or `groupStatusMentionMessage` (to the
  group), a `STATUS_MENTION_MESSAGE` protocol message whose key names the status
  (`internal/wa/statusmention.go`). It's stored as a text message with
  `Message.StatusMention` (a card, `internal/ui/statusmention.go`) and pointed at from
  `wz_status_mentions`, which gives the viewer its "Mentioned privately" link. The
  poster often isn't a saved contact, whose statuses `Statuses` leaves out: the ones
  that mention come in a thread marked `Unlisted`, which only the card opens (the
  Status list, the rail's dot and avatar rings skip it).
- Liking a status (the viewer's heart) sends a `reactionMessage` to `status@broadcast`
  whose key names the status and its poster, to the poster alone: hypermeow sent to
  status@broadcast's whole audience, so its patch adds `SendRequestExtra.StatusRecipients`
  (`internal/wa/statuslike.go`). The server answers a status send whose recipients mix
  phone numbers and LIDs with error 400, so the patch's `statusLIDs` turns them all,
  your own account too, into LIDs. Reactions to statuses (your likes from the phone, others'
  likes of yours, shown in Viewed by) are kept in `wz_reactions` under status@broadcast.
  Status messages the app doesn't show are logged with their fields.
- A member adding people can share the group's recent messages with them: their phone
  uploads a file and sends the group a `messageHistoryBundle` naming who it's for
  (`historyReceivers`), and the others a `messageHistoryNotice`. The file (mms type
  `group-history`, "WhatsApp Document Keys") is a zlib or gzip compressed
  `waGroupHistory.GroupHistory` of history sync's WebMessageInfos, whose keys are written
  from the sharer's side: fromMe is the sharer (`localizeKeys`, every key in them).
  `onHistoryBundle` (`internal/wa/grouphistory.go`) downloads one for you once and stores
  its messages as history; a bundle's chip shows to those it's for, a notice's to the rest.
  Adding people can share the group's newest 100 messages from the last 14 days with them
  (Add member's Share recent messages, `GroupRequest.ShareHistory`, `grouphistorysend.go`):
  the bundle goes to the group with `SendRequestExtra.GroupRecipients` (hypermeow's patch),
  encrypted to their devices and yours alone, as WhatsApp Web does. Like Zaps, phones
  without the feature may drop it silently.
- Chat lock: a chat locked on the phone is a `lockChatAction` (regular_low, `["lock", jid]`;
  history sync's `Conversation.locked`), kept in `wz_chats.locked`; the settings are one
  `chatLockSettings` action (`["setting_chatLock"]`): whether the Locked chats row is
  hidden, and the secret code as a PBKDF2-HMAC-SHA512 hash with its salt and iterations,
  kept in `wz_meta` (`internal/wa/chatlock.go`, `WAWebChatLockCrypto`). Locked chats leave
  the chat list, its search, the Media panel, the chips' and rail's counts, the forward
  picker and the watch's API, and notify as "New message" alone; they show in Locked chats
  (`internal/ui/chatlock.go`), which opens with the secret code (checked on a goroutine:
  the key derivation is slow) and locks again when left. When the phone hides the row,
  typing the code in the chat list's search opens them. Without a secret code they don't
  open here, as on WhatsApp Web.
- Polls: a quiz (`pollType` QUIZ, its `correctAnswer`), an end time, hidden voters and
  `allowAddOption` are read from any poll version (`pollContent`). A quiz's counts and
  right answer show once you answered (an answer is final), an ended poll takes no votes,
  and hidden voters show only counts. An option added later is a `secretEncryptedMessage`
  (`POLL_ADD_OPTION`, the "Poll Add Option" use case) holding a `pollAddOptionMessage`, or
  that message itself in history sync; kept in `wz_poll_options` and appended when the poll
  is read (`internal/wa/polladd.go`): by its sender, or anyone if it allows, before it ends,
  at most 12 options, no duplicates. The card's Add option sends one.
- A location request (`requestLocationMessage`) is a message with `Message.LocationRequest`;
  only phones answer one. Its sender's `requestLocationUpdateMessage` (CANCEL) marks it
  cancelled in its `opened` column (`internal/wa/locrequest.go`).
- A status's song is an interactive annotation of its picture or video
  (`embeddedContent.embeddedMusic`), or a text status's `musicMetadata`: its artist and title
  are kept in `wz_status.music` and shown under the viewer's time (`statusmusic.go`). The
  song plays from Meta's music service, which linked devices don't reach.
- After sleep the connection is dead, but the kernel keeps the socket for minutes and
  hypermeow's keepalive runs on the monotonic clock, which stood still: it took three
  minutes awake to reconnect. `watchSleep` (`internal/wa/backend.go`) sees the wall
  clock jump and calls `ResetConnection`; `KeepAliveMaxFailTime` is 15 s, so one
  unanswered ping reconnects; `InitialAutoReconnect` retries a first connect that
  failed; and `AutoReconnectHook` caps hypermeow's wait between tries (2 s more
  each time, without end) at 10 s.
- A chat's theme set for everyone is a `CHAT_THEME_SETTING` protocol message (34,
  `chatThemeSetting`), in groups and private chats, that goes as `type="media"` with
  `mediatype="chat_theme"` (hypermeow's patch), or Android drops it. It names a color scheme
  (`colorSchemeID`), a wallpaper, both, or `clearTheme`; what it leaves out stays, so
  `mergeTheme` (`internal/wa/chattheme.go`) merges it into the chat's state in `wz_meta`, in
  the order of the stanzas' times (`settingTimestampMS` is the sender's word). A photo is
  uploaded as `chat-wallpaper-image` under `WhatsApp Chat Wallpaper Keys`; WhatsApp's own
  (`stockImageID`) come from `static.whatsapp.net/downloadable`. The UI lays it over the
  chat's look (`sharedLook`) and drops it when the user picks or resets one: whichever came
  last shows. A photo goes cut to a phone's shape with the point picked halfway across
  (`sharedCrop`): a wider one showed off to the right on a phone. In a group any member may set it, unless only admins edit its settings (`Locked`).
  Other clients send scheme IDs WhatsApp Web lacks (`Red@Minimal`). With `-debug`
  each is logged whole, a photo's media key included.
- Member tags (a group member's label beside their name, "Tech lead") are a
  `GROUP_MEMBER_LABEL_CHANGE` protocol message (30) to the group holding a `memberLabel`
  (`label`, at most 30 characters, "" removes it; `labelTimestamp`, unix seconds, though
  some come in ms), sent with `<meta tag_reason="user_update" appdata="member_tag"/>` as
  Baileys' `updateMemberLabel` does (`sendMemberLabel`, `internal/wa/labels.go`; Save in
  the Add member tag dialog, `membertag.go`, opened from your row of the member list).
  History sync's `GroupParticipant.memberLabel` and messages' `ContextInfo.memberLabel`
  bring them too; there's no query, so a tag set before linking shows only once it
  changes. The newest is kept per member in `wz_member_labels` and given to the member
  list by `fillLabels`. The amber Admin pill beside an admin's name shows only once
  that admin turned it on (off by default, as on phones), and comes from the
  group's member list (`senderAdmin`, matching `Member.AltID` too, since messages may
  carry the phone JID of a LID member). Its "Show admin tag in chat" switch (admins only) is `MemberLabel.showAdminBadge`, field 3,
  missing from hypermeow's protobufs: `showAdminBadge` and `setShowAdminBadge` read and write
  it in the unknown fields, it goes with every tag sent, and a label without it keeps the last
  choice (`Member.ShowAdmin`; kept in `wz_member_labels` as `hide_admin` 0 with `hide_ts`
  set, so a choice never said reads as off). Sending a tag is untested against
  a phone.
- A group's custom default reactions (the reaction bar's six, set with WhatsApp Plus) aren't
  in its `w:g2` node: they come only as a `<notification type="mex">` from the group,
  `NotificationGroupCustomReactionsPropertyUpdate`, whose JSON holds
  `xwa2_notify_group_on_prop_change.properties.group_custom_reactions.default_reactions`.
  `noteGroupReactions` (`internal/wa/groupreactions.go`) keeps them in `wz_chats.reactions`
  (`Chat.Reactions`); `barReactions` shows them, and so does the info panel's Group reactions
  page (`groupReactionRows`, overlays `groupreactions` and `groupreactionpick`), where a click on
  one picks another for its place (`pickGroupReaction`). WhatsApp Web also reads them as a
  `<group_reaction_settings>` of up to six `<default_reaction>`s, in a group's node and in a w:gp2
  notification, and both are read here too. Save and Reset send WhatsApp Web's group
  property mutation (`xwa2_group_update_property`, query 9418211574894172, `setGroupReactions`)
  with `update: {group_custom_reactions: {default_reactions: [...]}}`; a w:g2 set of the stanza
  went unanswered. Like the theme set for everyone, they're one of a group's settings: any
  member may change them unless only admins edit its info (`editsGroup`, `ChatInfo.Locked`).
- A group's Send message history (Group permissions: may members share its recent
  messages with the people they add) is `<member_share_group_history_mode>` in its
  `w:g2` node, `all_member_share` or `admin_share`. hypermeow didn't parse it; its patch
  reads it into `GroupInfo.MemberShareHistoryMode` (`ChatInfo.AdminsShare`, `ShareKnown`).
  It's set like `member_add_mode`, a w:g2 set IQ to the group holding the element
  (`setShareHistoryMode`, `internal/wa/sharemode.go`); a change from elsewhere comes as
  an unknown change of a group notification, which refetches the info. When it's
  `admin_share`, Add member offers Share recent messages to admins only.
- The group info panel follows WhatsApp Web's (December 2026): the group, its
  community's card, the description, the members, a Media section (Media, links and
  docs, Starred messages), a Settings section (Group permissions, Notification
  settings, Chat theme, then the app's own rows), the chat's privacy (Disappearing
  messages, Advanced chat privacy while on and Restricted chat while off, Encryption),
  Add group to community, Create a similar group, the chat's actions (Export chat only
  without Advanced chat privacy) and leaving. Under the name WhatsApp Web has only
  Share (the invite link) and Search; the app adds Status (a group status update).
- Keep in chat is a `KeepInChatMessage` (kept in `wz_messages.kept`; history sync says it
  in `WebMessageInfo.keepInChat`). WhatsApp reports go only from the phone: hypermeow has
  no call for them, so Report asks and offers to block (`confirmReport`).
- WhatsApp sends a picture or video in HD twice: the message, in standard quality, then a
  copy under an ID of its own whose `messageContextInfo` points back to it
  (`HD_IMAGE_DUAL_UPLOAD`, `HD_VIDEO_DUAL_UPLOAD`; a video can also get a copy in HEVC or
  AV1, and a motion photo's clip comes the same way). They're one message: reactions and
  replies go to the first, and the copy can come much later or, in history sync, before it.
  `parse` files a copy under the message's ID, in `copy_payload`, and `mediaBlob` downloads
  the HD file from it (`internal/wa/copies.go`).
- hypermeow says nothing of how far a file has got. Its media requests carry the context
  they're asked for with, so one made with a transfer's (`beginTransfer`,
  `internal/wa/transfer.go`) has its body counted by the HTTP client
  (`progressTransport`), and canceling it cancels that context. A transfer ends after
  its `MediaEvent`, or the pill would offer the download again for a frame. A message
  whose upload is canceled is removed. A picture that downloads by itself shows its
  ring only after `transferGrace`.
- Meta AI's answers are `richResponseMessage`s; a forwarded one comes in a
  `botForwardedMessage`, which `unwrapOnce` opens like any envelope. What's drawn is
  `unifiedResponse.data`, JSON of sections: markdown in WhatsApp's markup (*bold*,
  _italic_) with markdown's blocks, code split into highlighted tokens, tables and
  formulas; `submessages` (plain markdown, **bold**) only when it's missing. A formula
  is a black PNG on the CDN, encrypted as a picture ("WhatsApp Image Keys"): its keys
  are in the outer `messageContextInfo.botMetadata.unifiedResponseMutation`, under the
  SHA-256 (hex) of its URL. It downloads through `MediaData` under a `model.RichMedia`
  ID, is tinted to the text's color, and shows as text until then (`richresponse.go`
  in `internal/wa` and `internal/ui`).
- A sticker reaction is a `stickerMessage` of its own whose `messageContextInfo` points to the
  message it reacts to (a `STICKER_ANNOTATION` association, 11); taking it back is deleting
  that sticker message for everyone. It's no message here: `parse` files it under the message,
  in `wz_sticker_reacts` (`internal/wa/stickerreact.go`), its file downloads under the chat and
  its own ID (`mediaBlob`), and `msgColumns` reads a message's with a subquery
  (`Message.Stickers`). Each person keeps their newest 20 (`model.StickerReactsMax`): a
  21st of yours takes your oldest back, and the who-reacted list takes yours back one by one
  (`TakeBackSticker`). Phones show them along the bubble's bottom edge, from its edge or from
  the emoji pill, the newest first and in front, about two lines of text tall (36 dp); past
  what fits in that row they go on around the bubble, up its other side and back along its
  top to above the row's start (over the message above). The ring is as wide as the bubble
  (after the pill, when there is one). The rows squeeze together down to 80% of a sticker
  apart (the side keeps its spacing), and the oldest that still don't fit don't show
  (`stickerRing`: 12 of 18 around a two-line bubble, 6 around "Tes", 4 after its pill). From
  a phone's screen recordings: a new one fades in at full size within two frames while the
  others glide one place along the ring in about 200 ms, easing out; one that no longer fits
  goes at once, and a pill coming or going moves them all at once (`stickerReactions`,
  `internal/ui/stickerreact.go`). Every other one leans the other way, and their corners are
  rounded.
  WhatsApp shows none in a channel, in a community's announcements or on a sticker message
  (`takesStickers`). WhatsApp's beta gives them from phones too, so the reaction picker's
  Sticker tab is always there (it was an extra feature with a switch).
- A sticker with a sound (`Message.Sound`) is a `stickerMessage` whose `audio` is an
  `audioMessage` (Opus in OGG, with a file, key and link of its own), inside an
  `audioStickerMessage` envelope; phones send it as `type="media"`, `mediatype="sticker"`,
  which hypermeow's patch does. A stored sticker's blob is the `stickerMessage` with its
  audio, so the recent and favourite ones keep theirs: whatever sends or quotes one puts it
  back in the envelope (`wrapSound`, `internal/wa/audiosticker.go`). A sticker reaction goes
  with its sound too, the association outside the envelope (phones show it as one), and
  plays none here; channels take it without the sound. In the picker and on reactions a
  badge with bars marks one (`soundMark`), as on phones. No sync names a sticker's sound (a favourite of your
  own comes back as an app state action without it), so `putSticker` keeps the one it
  knows, and `soundsFromChats` finds a phone-made favourite's in its message. It shows a speaker in its corner and plays through
  the voice messages' player, once per click, the animation starting over with it
  (`internal/ui/audiosticker.go`). `/sticker include-audio` makes one
  (`internal/sticker/sound.go`).
- Websites send WhatsApp links (wa.me, api.whatsapp.com) on to `whatsapp://send?phone=…`
  and invites to `whatsapp://chat?code=…`; Windows starts the scheme's handler with the
  link as the last argument. Apps can't make themselves the default: Windows keeps the
  choice in a hash-protected `UserChoice` (24H2: `UserChoiceLatest`) key. Settings >
  General, or the bar above the chat list that asks like a browser that isn't the
  default (`layoutLinkBar`), registers the app (`desktop.RegisterLinks`) and, when another app has the
  scheme, opens `ms-settings:defaultapps?registeredAppUser=WazzapClients`. The link waits
  in `host.link` until the account is online, since it needs a lookup.
- Files dropped on the window come through an OLE drop target (`desktop.EnableDrop`).
  OLE wants it registered on the window's own thread, so the window is subclassed and
  the registration posted to it; the callbacks run on that thread and only queue.
  On Linux Gio's patch takes them (`app.SetDropHandler`): Wayland's data device, whose
  offer is finished on the window's thread after its URIs are read off it, and X11's
  XDND (`os_x11_dnd.go`).
- A Wayland window can't raise itself: the compositor wants the activation token of
  the user's action (xdg-activation). A notification click brings one
  (`ActivationToken`), KDE's tray a `ProvideXdgActivationToken`, and a second launch
  its `XDG_ACTIVATION_TOKEN`, sent over the instance's socket; each goes to
  `app.SetActivationToken` (Gio's patch) before `host.show` raises. Without one the
  window asks for a token itself, which Hyprland takes and others may only show as
  a call for attention.
- Linux has no tray without a StatusNotifierWatcher (GNOME without the AppIndicator
  extension): `TrayStart` fails, and closing the window quits. Started at login the
  app can be there before the panel, so `Tray.Wait` waits for it. A window can't be
  kept out of screenshots there (`BlockCapture`), so that setting stays Windows'.
- The attach menu's Interactive message (an extra feature, off until turned on:
  `prefInteractive`) sends every kind Baileys documents
  (https://baileys.wiki/messaging/interactive-messages, `/forms` and `/payment-buttons`):
  native flow buttons, a list, a carousel, an offer, a form, a payment. (Types 4 and 5, a
  location request and a template, aren't made any more: a flow saved with one says so.)
  WhatsApp's apps each show other ones,
  and say nothing about those they don't, so `InteractiveDraft.Reach`
  (`internal/model/interactivereach.go`) holds that page's table and the builder shows it:
  a new kind needs its entry. WhatsApp Web refuses a message that mixes quick replies with
  other buttons, or has more than 3 of those. A copy-code button has no form every app
  shows: in a private chat phones get it as a `limited_time_offer` (with a picture, inside a
  `documentWithCaptionMessage`) and linked devices as a plain `cta_copy` (`forDevice`,
  `internal/wa/interactivepatch.go`), which WhatsApp for Mac hides; `CopyForMac` sends the
  phones' form to all. A raw `buttonsMessage` is refused (400), so it isn't offered. A
  carousel's cards are messages under `model.CardID`; an offer is `Message.Offer`, a card between
  the header and the text as phones draw it (`offercard.go`). The cards'
  row (`carousel.go`) has WhatsApp Web's sizes: every picture is cropped to one height and every
  card is as tall as the tallest (`recordBubble` lays out once and draws at any height). What the
  viewer does to a card goes to its message (`actedOn`): a card's ID isn't one WhatsApp knows. How it's built: `docs/interactive-builder.md`.
- A form (`IxForm`, `internal/model/interactiveform.go`) is a `form_message` button, its
  steps written as components in the message's `messageParamsJson` (`internal/wa/interactiveform.go`).
  Its answers come back as one `nativeFlowResponseMessage` whose JSON WhatsApp Web sends as
  it is, and phones as it is or inside a `response`. In a group a phone sends them to the
  form's sender in private, quoting the group's message, and WhatsApp Web to the group,
  quoting nothing (`Backend.answered`, `internal/bot/flowrun.go`; `formBody`). Each goes by a
  name made from its question (`form_<name>` where a flow has that value already), and a
  flow keeps it as `{name}` (`Block.Keeps`). A payment (`IxPayment`, `interactivepay.go`)
  is an order, a button that opens or copies something, a Pix key, an order's update or a
  reminder; hypermeow's patch names its flow in the `<biz>` node. The server may refuse one
  from an account without payments (error 473), and nothing says whether anyone paid, so a
  flow goes straight on. Amounts are read by `ParseAmount`, in hundredths.
- The server refuses native flow button answers (`InteractiveResponseMessage`) in groups
  with error 479. `PressButton` falls back to the older answer (`TemplateButtonReplyMessage`
  or `ListResponseMessage`), which still carries the button's or row's ID that bots read,
  and only then to a quoted text reply. A `single_select` button, or a `ListMessage`'s,
  is a `model.ButtonList` whose rows open in a dialog (`internal/ui/listpick.go`).
- Keyboard use is `internal/ui/keyboard.go`, on the Gio patch's `Source.Focus`,
  `key.FocusTrap`, `key.MoveFocusCmd` and `input.SyntheticCmd`. Every
  `widget.Clickable` is a Tab stop: give a scrim or an area that only swallows
  clicks `noFocus(c)` everywhere it's used, `Clicked` included (the first call
  of a frame makes it focusable). A modal overlay draws `focusTrap(gtx)` before
  its scrim while it's open. Something focusable that isn't a Clickable (a
  message's bubble) uses `focusArea`. Shift+F10 right-clicks the focused
  element, so whatever opens on a right click opens from the keyboard too.
  Gio's `app.Window` moves the focus on Tab only when nothing asked for Tab:
  tests do the same (`slashTest.tab`).
- Transcripts of voice messages are made on this computer, as phones make theirs: WhatsApp
  syncs none, and WhatsApp Web's `wa_web_voice_note_transcript_enabled` was off
  (November 2026). `internal/transcribe` runs whisper.cpp's own build (there's none to run
  for macOS), once per message, so its hundreds of MB go as it exits. It, the models and
  Silero's voice detector, without which Whisper makes words up for silence, are pinned by
  SHA-256: a new release means new sizes and hashes in `models.go`. whisper-cli reads no
  Opus, so ffmpeg makes a WAV. Its paths are relative to its own folder (a Windows profile's
  accents), and `-of -` sends its JSON to stdout, which escapes only quotes and backslashes.
  A long one is cut to three lines by the shaper (`cutTranscript`), as on phones, not by "Read more".
- Translations are made on this computer too (`internal/translate`), with Firefox's models
  (Mozilla's Remote Settings, pinned by SHA-256 in the generated `models_gen.go`:
  `go generate ./internal/translate` for newer ones) run by Bergamot compiled to WASM
  (KSpaceer/gobergamot's build, downloaded and pinned; its Go bindings are copied into
  `internal/translate/bergamot`) in wazero: no cgo, no program. Every pair has English on one
  side, and others go through it (`TranslateViaPivoting`). wazero's own allocator keeps WASM
  memory in a Go slice it copies at every growth (a model's 433 MB peaked at 1.5 GB), so it's
  mapped outside the heap (`mem_*.go`, `experimental.WithMemoryAllocator`), where untouched
  pages cost nothing (~250 MB resident), and the runtime closes after a minute idle, with the code it was compiled to
  (34 MB more, read back from disk in under 50 ms). fastText's
  `lid.176.ftz` (Firefox's, through slavabobik/fasttext) tells a message's language; casual
  Indonesian reads as Malay or Javanese as often, so a language's score counts its kin's. A
  message goes line by line as HTML: formatting as tags, and mentions, links and code as
  numbered spans holding an X, whose original takes their place after (`toHTML`, `fromHTML`).
  Bergamot moved words into or out of spans that held them, and around empty ones it dropped
  words and spaces. A chat translating automatically does so only once its languages are
  downloaded: nothing downloads unasked. Detect language (`translate.Auto`, the dialog's
  default) finds each message's language (`sourceLang`): the likeliest when it's at least
  half likely, or else the likeliest of the languages downloaded, as a chat's own are, when
  it beats the language translated into. One in a language that isn't here shows as it is,
  unstored, until the chat opens again. Asked from a message's menu, one too short or unclear
  to tell (`clearGuess`) goes by the chat's other messages. Marian's `max-length-break` is 64,
  not Firefox's 128: a sentence of about 90 tokens trapped with "invalid table access".
- `widget.Clickable.Layout` reads and drops the clicks nobody has asked about yet.
  Check `Clicked` before laying the button out (the title bar's privacy button).
- Many buttons act on their click while they're laid out, after parts of the window
  that show the change were drawn. `updateMouse` asks for one more frame after every
  press and release, or those parts waited for the pointer to move;
  `TestClickRedraws` clicks all over the demo window to check.
- A new link's app state sync (pins, mutes, archives) comes before the chats'
  history. `setField` creates a chat it doesn't have yet (unlisted until it has
  messages) and marks the setting in `wz_chats.settled`, so the history's older
  copy (`setMeta`) doesn't undo it. Reading on the phone with read receipts on comes
  as a plain read receipt from your own device, not `read-self`.
- On connecting, `<ib><offline_preview message="…"/>` says how many messages were missed,
  each missed stanza has an `offline` attribute, and `<ib><offline/>` ends them
  (`internal/wa/catchup.go`). hypermeow queues stanzas and handles them in order, so the
  count goes by the messages handled, not those that arrived. The stanzas are read in the
  `RawNodeHandler`, in the order they came: hypermeow's `OfflineSyncPreview` waits in the queue.
  The client has to ask for them, a batch at a time (`<ib><offline_batch count="200"/></ib>`,
  `offline_patch.go` in hypermeow's patch): unasked, the server sent about 20 messages a second.
  How long it took is in `wazzap.log` ("Caught up with"). Thousands of stanzas come within
  seconds, so what handles one mustn't start a goroutine that uses the database: they opened
  connections by the hundreds (the pool keeps two) and fought over writing.
- History sync's chunks say how far their kind has got (`internal/wa/syncprogress.go`):
  INITIAL_BOOTSTRAP brings the chats, RECENT and FULL their older messages, each from 0%.
  The phone doesn't reliably send 100% and can stop for minutes, so older messages are
  waited for (`SyncEvent.Waiting`), across restarts too (`history_progress` in `wz_meta`).
- The phone's Linked devices list shows the name in `DeviceProps.Os`, sent only as
  the device links: "WazzapClients (<host name>)" (`linkedName`,
  `internal/wa/paircode.go`). A device linked before keeps its name until it links again.
  `store.DeviceProps` is shared by every account, so each link sends a copy of its own
  (`linkProps`, `useLinkProps`).
- A pairing code (`PairPhone`, `internal/wa/paircode.go`) is asked for on a client that is
  linking already, after its first QR code, or after 3 s connected without one: a server may
  link by code alone. Linking that starts over (Retry, another history choice) makes the
  code on screen worthless, so the login screen drops it.
- `server.json` in an account's data directory has it connect to another server that
  speaks WhatsApp's protocol (a private one, for tests) instead of WhatsApp
  (`internal/wa/server.go`): `url` (ws or wss), `ca` (the public key that signs its Noise
  certificate, 64 hex digits; PrivWa gives it as `ca_root_public` at `/api/noise`),
  `media` (host:port that stands for every `*.whatsapp.net` and `*.whatsapp.com` host,
  `url`'s by default) and `cert` (a PEM file of TLS certificates to trust). It's a file
  and not a flag or a setting because an account belongs to its server: on another it
  counts as logged out, which deletes its data. So `sameServer` keeps an account from
  opening with another server's file, or without its own, and a wrong file is an error,
  never WhatsApp instead. Whatever reaches WhatsApp over HTTP goes through `b.httpGet` or
  the client's media client, or a test's account would ask WhatsApp. (A link's preview
  reads the page that was pasted, whoever's it is.)
- A connected client that sends presence "available" shows you online and stops the
  phone from notifying. The open account sends it as it connects (`sendPresence`); a
  background account sends "unavailable" (`SetBackground`).
- What a backend runs after it connects (group names, the app state resync, channels)
  reads the database. Started with `goWork`, it's what `Close` cancels and waits for:
  a `meta` read from a closed database reads as "", which started the once-only app
  state resync over. A check closes its backend seconds after connecting.
- A channel (newsletter) is nothing like a chat on the wire (`internal/wa/channelposts.go`).
  Its posts come unencrypted, as `<message>` stanzas while you follow it and in pages from
  `GetNewsletterMessages`, and are named by a server ID (kept in `wz_channel_posts`) for
  reactions, view receipts and paging. Nobody sees who reacted: the server sends counts per
  emoji (with fetched posts, and in `NewsletterLiveUpdate`s, granted 90 s at a time, so
  `liveUpdates` renews them while the channel is open), and the message's reaction column
  is made from them plus your own reaction (`postSummary`), never by `putReaction`. An edit
  comes as the new content under the post's ID with `NewsletterMeta.EditTS`, a delete as
  `edit="8"` with an empty body (`onChannelMessage`). The server keeps about a month of
  updates and answers an older page with nothing; your own channels' older posts are only
  what arrived live. Files are uploaded as they are (`UploadNewsletter`, its handle sent as
  `MediaHandle`), so a forward between a channel and a chat uploads the file again
  (`reupload`). A post names its file as phones do (`channelUploaded`, `channelmedia.go`):
  no key, `https://mmg.whatsapp.net` and the direct path as its URL (the upload answers
  with a bare host), `mediaDomainInfo` NON_E2EE, and a sticker its size, without which
  phones showed it blank. Only photos and videos are attached, dropped or pasted into your
  own channel (`closedChannel`, `channelFiles`), one post each: no albums. The list of followed channels has no follower counts: `refreshChannel`
  asks for each. A forward of a post (and of a forward of one) carries the channel in
  `ContextInfo.forwardedNewsletterMessageInfo`: its JID, the post's server ID and the
  channel's name, with `forwardOrigin` UNKNOWN, as phones send it (`forwardedFrom`); it
  reads as `Message.FromChannel`, whose name heads the bubble and whose View channel
  button opens it (`viewChannel`, which asks the server by JID for one you don't know).
  Phones share a post to status (WhatsApp Web can't) as a picture they draw of its card,
  a 1080x1920 JPEG (a video post's: a 720x1280 MP4 of the video playing in it), sent as
  an ordinary status with that forward info (content type `UPDATE_CARD`, the post's text
  as `accessibilityText`), a RESHARE `statusAttributions` and an annotation naming the
  channel whose polygon is the card's corners, which viewers make a link to the channel
  (`wz_status.channel` keeps both, `cardArea`). The forward picker's My status does the
  same: `renderShareCard` (`statuscard.go`) draws the card offscreen, at the quality picked
  in the forward bar, and `shareStatus` (`statusforward.go`) lays a video post's video
  over it with the system's ffmpeg (without it, the still goes). A photo or sticker not
  downloaded yet waits for its download (`statusShares`, `shareDownloaded`): its card
  came out blank. An animated sticker's post (WebP or Lottie) goes as a 720x1280 video too:
  the UI draws the card a second time without it (`StatusShare.Base`), and
  `stickerCardVideo` (`stickercard.go`) draws its frames (straight alpha; Go's RGBA is
  premultiplied), pipes them into ffmpeg over that card and loops them to 5-15 s. A premium
  Lottie sticker's effect plays once from the start, 387% of it and centered, cut to the
  video (each frame then covers the effect's square). Raw quality makes these videos, and a
  video post's, 60 frames a second (`cardEncoding`); the others are 30, as phones'. They're BT.709 in TV range
  (`cardOutFormat`): from the card's JPEG ffmpeg kept full range, which phones clipped, the
  doodles going white. Without
  ffmpeg the card with its first frame goes. In the UI `channelByID` also finds suggested channels (they open as a
  preview with a Follow bar); use `followedChannel` where it must be one you follow.
- GIF search follows KLIPY's integration requirements (docs.klipy.com): requests and
  media loads go from the app straight to KLIPY with the app key in the URL (it isn't
  a secret, but release builds get it from the `KLIPY_KEY` secret through
  `-X main.klipyKey`), never through a proxy or cache of ours; results show in the
  order they come; the search box says "Search KLIPY" and the tab shows "Powered by
  KLIPY". Ads aren't shown, so keys must have them off. WhatsApp's GIFs are MP4 videos
  with `gifPlayback`, and `gifAttribution` KLIPY credits it (`model.Attachment.Klipy`).
  `Pref` reads the database, so the tab's preferences are read once (`loadGIFPrefs`).
  KLIPY allows keeping slugs but not media without its approval: favourites are slugs
  loaded through Items, and Recent is KLIPY's own list (Share adds to it). Search
  results' slugs end in "--…", which Recent and Items leave off: compare with
  `klipy.BaseSlug`, and send KLIPY the slug as it came.

- Calls are messages of their caller's whose payload is a `callLogMesssage` (WhatsApp's
  spelling), under the call's ID, drawn as a card in the bubble (`Message.Call`,
  `internal/wa/calls.go`, `internal/ui/callcard.go`). Linked devices get the `<call>`
  stanzas: an `offer` (a `<video>` child for video) then a `terminate`, with
  `reason="accepted_elsewhere"` when the phone answered; a group call is an
  `offer_notice` alone, without the group's JID. They never say how long a call lasted
  or that the phone silenced it (Do Not Disturb): only call log records
  (`CallLogRecord`, in history sync's `callLogRecords` and the `call_log` app state
  action) do, and one replaces what the stanzas made of its call. History sync's
  `CALL_MISSED_*` stubs become calls too (older databases' read as calls in `fill`).
  The arrow in a video call's icon is cut out of the camera (`icon.Cut`).
- GitHub's API gives 60 requests an hour to an address without a login, shared by
  everyone behind it (a carrier's NAT used them all within 20 minutes of each reset).
  When it answers 403 or 429, `update.Check` reads the latest release from github.com's
  redirects (`checkWeb`: `releases/latest` goes to `releases/tag/<tag>`) and HEADs the
  files by name, which don't count. Downloads never used the API.

If a doc and the source disagree, trust the source for the pinned version. If you bump a
dependency, re-read the changelog and fix any deprecations in the same change.

## Layout

```
cmd/wazzap/        desktop app entry point (-demo for fake data, -debug for protocol logs,
                   -headless for the watch's server without a window: see Window lifecycle)
cmd/screenshot/    headless renderer that writes UI previews to PNG (for docs and review)
cmd/memprobe/      memory benchmark (Windows and Linux): clicks through stored or demo chats, prints memory;
                   -scroll scrolls instead and prints frame times and the frame rate
cmd/crowdbench/    what a busy account costs (CPU, memory, catching up, flows' answers): runs the executable on a private
                   server (PrivWa, built by privwa/Dockerfile) where made-up people write to it and to a group of 128:
                   words, photos, stickers, interactive messages, and commands for its flows (flows/). In the
                   background (-headless) or, with -window, with its window on an X server, where xdotool opens the
                   group and scrolls it; there the drawing takes all the processor it gets, so compare what a frame
                   costs, never the CPU over a while. The last -app is the one tested: what the others lose is only told.
                   .github/workflows/benchmark.yml runs both against the base's build: by hand,
                   for a pull request labeled "benchmark", for benchmark/** branches, and for each release as
                   it's published, against the one before it: release.sh keeps that in the branch "benchmarks", and the
                   website is built again. Linux only
cmd/winres/        draws the app icon (icon.App) into the .exe's resources, installer/wazzap.ico
                   and installer/linux/icons; run `go generate ./cmd/wazzap` after changing the
                   icon, and commit them all
cmd/signrelease/   signs a release's SHA256SUMS with the update key (CI), or makes a new key
cmd/mkpatch/       makes a release's update patches (bsdiff) from older releases' executables
                   (CI); a module of its own, so the app doesn't link its bsdiff
cmd/notices/       writes THIRD_PARTY_NOTICES.md from the licenses of what cmd/wazzap links
                   and bundles; CI runs it with -check
installer/         the Windows installer (Inno Setup), per user in %LocalAppData%\Programs;
                   installer/linux: the Linux tarball's install.sh, uninstall.sh and .desktop
                   file, per user in ~/.local/share/WazzapClients (packaged in CI). The
                   executable's name, wazzapclients, is the window's app ID (Gio's app.ID),
                   which the .desktop file's name and StartupWMClass match
internal/model/    Chat/Message/Event types and the Backend interface the UI talks to
internal/ui/       Gio UI: login/QR, nav rail, pages (chats, status, channels, communities,
                   settings), linking with a phone number instead of the QR code
                   (loginphone.go), conversation and composer (an album's pictures as one grid in
                   album.go), contact/group info panel (a person's
                   or business's sections in contactinfo.go), and the
                   overlays: context menus (popup.go), dialogs and toasts (dialog.go), emoji
                   picker (emoji.go, data in the generated emojidata.go; skin tones, a tone button and
                   a right click's menu, in skintone.go, the emojis that take one in emojitones.go; its GIF tab, which
                   searches KLIPY, in gifs.go: an extra feature, but on by default, with a key of the user's own
                   or the build's; Trending, Recent (KLIPY keeps it by customer ID) and
                   Favourites, kept as slugs; its animated WebP previews play through
                   the stickers' players, `previewFrame`, with a cap of their own), media viewer
                   (viewer.go) and the volume slider of videos, statuses and voice
                   messages (volume.go, an app preference); the send view for picked, pasted and dropped files
                   (sendview.go), its photo editor (mediaedit.go) and the rendering of
                   edits and the send queue (editrender.go); replies, @mentions and
                   select mode live in compose.go; editing your messages (in the composer)
                   and the Edit history dialog in edit.go; Message info (who got and read
                   one of your messages, and when; it takes the info panel's place) in
                   msginfo.go; profile pictures and their placeholders (a person's initial
                   on a color from their ID, a General chat's speech bubble) in avatar.go; link previews, in bubbles and
                   over the composer, in linkpreview.go; drafts (what a chat's composer
                   and send view held when another chat opened, and the list's "Draft:")
                   in draft.go;
                   document cards and the voice/audio player in files.go; voice messages' transcripts
                   (the Transcribe link under the player, why there may be none, a chat's language, their
                   page in Settings > Chats; on unless turned off, but nothing downloads unasked) in transcripts.go;
                   messages' translations (a message's menu's Translate and Show original, "Translated"
                   by the time, a chat's languages and Translate automatically in a dialog from its menu
                   and info, Settings > Chats > Translations) in translations.go; recording a voice
                   message (the composer's mic: the recording bar, pause and play back, send)
                   in voicerec.go; polls (voting by
                   clicking an option), maps, shared contacts and events as cards in bubbles
                   in cards.go, and a poll's votes or an event's answers (the Message info
                   panel's other mode) in votes.go; selecting message
                   text in textsel.go; searching a chat's messages (the panel that takes the info
                   panel's place) and a group's members in chatsearch.go; the chat list's
                   search (chats, archived ones too, contacts and every chat's messages) in
                   listsearch.go; custom lists as filter chips and the Create new list page in lists.go, the chip row,
                   with unread counts and a ▾ for those that don't fit and New list, in chips.go; Select chats (the ⋮ menu: checkboxes
                   and a bar whose ⋮ has the bulk actions) in selectchats.go; App lock (a salted PBKDF2
                   hash in the prefs, the lock screen, auto-lock; shared by the host's UIs)
                   in applock.go; the composer's
                   formatting toolbar in formatbar.go; the attach
                   menu (Camera through internal/camera, New sticker as /sticker), file tray (its photo
                   quality, Standard, HD or Raw, is the one picked last: `prefPhotoQuality`) and poll
                   dialog in attach.go, its Create event dialog in eventnew.go, and its Interactive message builder (each
                   type's form, the preview, and which WhatsApp apps show it) in interactivenew.go, with a form's
                   questions and the form as it opens on a phone (`formSheet`, the flow editor's Try it's too) in ixform.go,
                   and a payment's rows in ixpay.go, its card in the bubble in paycard.go; slash commands (their
                   picker over the composer and the notes only you see) in slash.go; emoji
                   shortcodes (":mo" offers matching emojis over the composer, a typed
                   ":moai:" becomes 🗿, Discord style) in shortcode.go; scheduled
                   messages ("You scheduled a message. View" where each was scheduled, and
                   the Scheduled messages panel View opens, Message info's panel in its
                   `sched` mode: send now, edit, copy, delete) and
                   the AFK bar above the chat list, the send button's menu (Schedule message,
                   View once) and the Schedule message dialog in scheduled.go; saved messages (Settings > Extra features >
                   Snippets, the snippets /snippet send offers in the slash picker, their {variables}
                   and /catch's payload dialog) in snippets.go;
                   the Bot builder (its page in bots.go; its dialog, a rule's form beside a chat to try it in, where nothing is
                   sent, or code beside its console, in botbuilder.go; closed unsaved, a form is kept in `botDrafts`);
                   the flow editor (its New flow, and its flows: blocks dragged onto a canvas and wired up; what isn't
                   saved stays, in the host's `flows`, while the app is open): its window, saving, the list of blocks and the
                   chat to try a flow in, which follows the wires, in flowpanel.go, the canvas (dragging, wires, zoom, undo,
                   Tidy up) in flowcanvas.go, the kinds of blocks, their cards and forms in flowblocks.go, and the Interactive
                   message block, whose message is written in the Interactive message builder drawn over the editor
                   (`dialogState.ix` with `flow` set: Done instead of Send), in flowmessage.go; and
                   the Extra features settings page in extras.go (a short list of pages, each with the switches of
                   one kind and how many are on: put a new switch on one of those, never on the list; the app's own features,
                   such as slash commands, Extended mentions (one switch for @admin, custom mentions, @Tim frontend: people you
                   pick in a group, named and mentioned like @admin, in custommention.go, and mentions in private chats and your own chat, of the other person and yourself), the Privacy mode toggle, Block screen
                   recording, the Interactive message builder and Raw photos: each off until turned on), and
                   its Ethically gray features page (Edit history, Keep deleted messages, Replay view
                   once, and commands marked Gray, like /ghost, each with a switch of its own);
                   rows of the open chat and the chat list reused while they scroll in rowcache.go;
                   the FPS counter (WAZZAP_FPS=1, no switch in Settings: the frame rate, its lows, the
                   app's time a frame; while it's on the window draws continuously and uncapped,
                   app.SetUncapped) in fps.go;
                   Smartwatch access (an extra feature: the host runs internal/remote's server
                   for the watch app and other computers, its token, address and connection code on the Extra
                   features' Smartwatch and remote page) in remote.go, what other computers do with the accounts
                   here in control.go, and using another computer's account here (Connect to another computer, in the
                   switcher and on the login screen), and that computer's accounts on the account's page, in elsewhere.go;
                   the Performance settings (switches for animations, smooth scrolling and
                   GIF/sticker autoplay, full-resolution photo previews, and an Advanced page of memory and CPU knobs with
                   live memory numbers; app prefs kept in the package's `perf`) in perf.go;
                   view once messages and Zaps (opened once, screenshots blocked) in viewonce.go;
                   Locked chats (Chat lock: the page, its row, the secret code's dialog) in chatlock.go;
                   a poll's Add option dialog in polladd.go; posting your own status
                   (its menus, the text composer, photos through the send view) in statuspost.go;
                   Status privacy (the audiences, one chosen; an audience's people; an audience of
                   your own's name and emoji, sliding in over the Status list like New chat) and
                   a contact's Hide/Unhide menu in statusprivacy.go; the Status list's Hidden
                   section (contacts you hid) in status.go;
                   status mentions (a status's poster mentioning you or the group: a card in
                   the chat that opens the status, and the viewer's "Mentioned privately") in
                   statusmention.go;
                   who saw one of your own status updates and the replies to it (the eye under
                   it in the viewer, and its "Viewed by" sheet) in statusviews.go;
                   the rail's buttons' names, shown beside the hovered one, in railtip.go (the rail itself, with its
                   Archived button, Settings > Chats > Archived in the sidebar, in rail.go);
                   animation helpers in anim.go; the missed messages' count over the chat list's bottom
                   (100 or more of them) in catchup.go; the banner above the chat list and the history
                   sync's dialog in syncprogress.go; the "N unread messages" divider a chat
                   opens at in unread.go; sticker reactions (a row of stickers along
                   the bubble's bottom edge, the reaction picker's Sticker tab, and their rows in who reacted)
                   in stickerreact.go; stickers with a sound (their speaker button) in audiosticker.go;
                   files uploading and downloading (the pill in a picture's corner, "⬇ HD" and then
                   "71% (4s left)" beside a ring around an X, the ring alone on documents, audio and
                   in the viewers; the HD badge) in transfer.go;
                   the Forward and React icons beside a message (Forward stays beside media,
                   the rest wait for the hover; React opens the reaction bar alone) in sidebuttons.go; the menus'
                   submenus (Mute notifications, Add to list) in submenu.go;
                   the ⌄ button that goes back to the newest message
                   (with the unread count; after a click on a quote, to the reply first), the @
                   button that goes through a group's unread messages for you, and the day pinned
                   at the top while a chat scrolls in scrolldown.go; system messages ("Alice added Bob", missed
                   calls: grey chips down the middle) in system.go; group invite links (the dialog that joins
                   one) in invite.go; WhatsApp's links (wa.me, api.whatsapp.com/send,
                   whatsapp://send and whatsapp://chat: a number's chat with the link's
                   text in the composer, or the invite dialog; and those the server
                   resolves, `Backend.ResolveLink`: a channel, shown in the invite dialog
                   to follow, a business's wa.me/message link and a contact's wa.me/qr
                   link), clicked in a message or handed over by Windows, in applink.go; a community's announcements (cards down the
                   middle headed by their sender, a forward button beside them, and
                   "Only community admins can send messages" for members) in announce.go; the replies
                   to one (a pill on its card's bottom edge, after the reactions, and the small
                   chat it opens, floating over the conversation) in replies.go; the pinned banner and how long a pin
                   lasts in pins.go;
                   chat actions shared by menus and info panels (mute choices, lists,
                   clear/exit/delete confirms) in chatactions.go; the open chat's ⋮ menu and
                   the settings it shares with the info panel (chat
                   theme, encryption code, Add member, invite link) in chatmenu.go; chat
                   themes (WhatsApp's color schemes, vibrant, tonal and minimal, and the
                   wallpaper: a theme's, a plain color or a photo of yours; per chat or for
                   every chat; a chat's opens as a panel in the info panel's place, like
                   WhatsApp's, with a reset button, every chat's as a dialog of the same
                   pages; the doodles are one app-wide preference,
                   `prefDoodles`, which a chat's own theme can override) in chattheme.go, a photo
                   wallpaper (cropped around a point you pick on its Photo position page,
                   only the part that shows decoded) in wallphoto.go, one set for everyone in a chat (theirs
                   over yours, and the panel's Everyone rows) in sharedtheme.go, their tables
                   read from WhatsApp Web's modules in chatthemes.go, and the App theme color
                   (Settings > Appearance, the accent across the app) in apptheme.go; palettes
                   (the same page's Palette: Catppuccin, Tokyo Night, Gruvbox, Everforest, Solarized or Ayu
                   instead of WhatsApp's colors,
                   a flavor each for the light and the dark theme, the Color grid then offering the
                   flavor's hues; `schemePalette` works a whole Palette out of a flavor's ~20 colors)
                   in scheme.go, their colors in schemes.go. Under a palette a chat's theme is that
                   palette with the theme's hue as the accent (`UI.themed`, `themeHues`), never
                   WhatsApp's colors; the
                   info panel's own pages (starred messages, group permissions, member
                   changes, disappearing messages, Restricted chat, Edit group admins) in infopages.go, a chat's
                   Media, links and docs in infomedia.go; editing a group's name and description in
                   place and its picture's menu (view, change, remove) in groupedit.go;
                   texts cut to a number of lines with "Read more" (a group's description, a status's
                   text and caption) in readmore.go;
                   a profile picture shown big, full size (`Backend.ProfilePhoto`, not
                   kept on disk), in photoview.go; the Media panel (the rail's Media button:
                   media, docs and links from every chat, under headings by date) in gallery.go; the list column's
                   draggable edge and hiding it (the open page's rail button, Ctrl+Shift+L) in split.go; keyboard use
                   (the focus ring, menus and dialogs trapping the focus, arrows along the chat list,
                   messages and menus, Shift+F10, F6 and the shortcuts of the Settings > Keyboard shortcuts dialog;
                   Esc itself is `escape` in app.go: the topmost overlay, then the chat list's
                   search, then the open chat)
                   in keyboard.go; a sender's run of stickers, side by side as many to a
                   line as fit, in stickerrow.go; a voice or video call's card (its icon in a circle, "Silenced voice call",
                   "While in "Do Not Disturb"" or how long it lasted) in callcard.go; sticker packs (a shared pack's card, the
                   "View sticker pack" dialog, which sends its stickers and adds the pack to
                   the picker, and the picker's tabs of added packs, with the diamond of the Premium stickers extra
                   feature: while it's on, `markPremium` (internal/wa/premium.go) gives each sticker sent
                   `premium: 1`: phones show it as premium and people without premium can't save it, but
                   it has no effect, that being in the file) in stickerpack.go, and Your stickers (the
                   picker's last tab: the added packs, removed or dragged by a handle into
                   the order of their tabs) in stickermanage.go, and Settings > Performance > Advanced > Stickers (Your stickers, the
                   picker's animation and keeping it open, stickers playing at once, the Lottie
                   frame rate; app prefs read into `perf`) in stickers.go; video notes (a circle like a sticker, without a bubble,
                   muted and looping through `gifFrame` once the file is here, a click plays them
                   with sound and a progress ring) in roundvideo.go; an emoji sent alone, drawn big
                   without a bubble like a sticker (a reply's quote in a bubble above it), and two or
                   three alone, bigger in their bubble, in jumbo.go; an AI's answer
                   (Meta AI's rich responses: headings, lists, code blocks with a copy button,
                   tables and formulas) in richresponse.go; the Emoji style
                   (Settings > Chats: 2D, built in; 2D animated, with an Animated emojis page of
                   switches for where they play: message text, big emojis, quotes, reactions, the
                   chat list, the picker and everywhere else, the parts that draw them marking
                   themselves with `u.emojiIn`; 3D: the others downloaded one emoji at a time as
                   they show; Custom: a pack of the user's own. Never add an address, script or preset
                   for getting a pack whose art isn't openly licensed, WhatsApp's above all) in emojistyle.go; the New chat panel and the
                   New group flow (also "Create a similar group") in newchat.go; the settings
                   pages (profile, account, privacy, chats, shortcuts, help) in
                   settingsdetail.go (the home's search finds settings on every page, in
                   settings.go); Video & voice (device choices kept as prefs) and Chats' Media upload quality
                   and Media auto-download (`model.AutoDownload`) in settingsmedia.go; the window's zoom (Settings > General > Font size,
                   Ctrl with +, - and 0, and the bubble that shows it) in scale.go; privacy
                   mode (names and messages drawn as bars, pictures blurred, shown under
                   the pointer; the title bar's eye and Ctrl+Shift+P, once the Privacy mode
                   toggle on the Extra features' Screen privacy page is on) in privacy.go: `u.hiding` sets `u.secret`, which
                   `u.label`, `layoutSpans`, `drawAvatar` and `messageImage` read;
                   channels (channels.go: the list, suggestions that open as a preview,
                   Discover more) and what you do with one (channelinfo.go: its menus, info
                   panel, the header's Follow or Copy link, a preview's privacy bar, Create
                   channel; mute, unfollow, delete, reacting to updates, posting in your own);
                   its updates as WhatsApp Web draws them (channelposts.go: cards down the
                   middle, their Forward pill with the forwards, and the views its admins see,
                   kept in `wz_post_stats`);
                   the accounts that run in the background (connected, or checked every
                   few minutes) in background.go, and the account switcher, its background
                   mode menu and the accounts' settings pages (Settings > Account) in
                   accounts.go; voice and video calls, measured on WhatsApp's web calling
                   window (the header's call button's card with Voice and Video, the info
                   panel's buttons, and the call over the window in colors of its own,
                   `callPal`: a rounded tile a person with their video or picture and name,
                   one person's filling it with your camera small in its corner, a group's
                   in a grid with you last; and a bar with camera and microphone on the
                   left, hang up on the right, Decline and Accept while it rings) in call.go
internal/ui/icon/  Material Symbols from SVG path data (symbols.go is generated) and the
                   wallpaper doodles
internal/ui/styledtext/  gio-x styledtext, vendored with a fix for bitmap emoji
internal/daytime/  times of day as the user reads them, on the clock of Settings > Chats > Time format:
                   12-hour, 24-hour or the system's (desktop.TwelveHour, read as the window opens and
                   when it gets focus: UI.readClock).
                   Write a shown time with daytime.Format, never Format("15:04"); what's sent to others or
                   parsed again (snippets' {time}, the AFK reply, exported chats) stays on 24 hours
internal/command/  slash commands, like Discord's: the list (commands.go), parsing their options,
                   and running them through a Host the UI implements. No Gio here
internal/usercmd/  slash commands the user adds from JavaScript files (docs/commands.md), run by goja: a template or
                   a run function, which runs on a goroutine of its own and asks the UI for
                   everything through `Host.Do` (run.go's `pump`). There are no permissions, on
                   purpose: adding one says it can do anything (ui/usercommands.go). ctx.sock
                   (sock.go) is the whole account with Baileys' names: any message of any kind
                   (wa/rawsend.go), chats and groups, but not logging out or the preferences,
                   which hold the added commands. docs/commands.md lists what differs from Baileys,
                   and docs/commands/wazzap.d.ts types it all: change both with the functions.
                   docs/bots.md lists every function of sock and every module, which TestBotDocs checks.
                   TestCommandDocs runs the recipes of docs/commands.md and checks it names each command of the app's own
                   What scripts have besides is JavaScript in node/, compiled once, on pieces Go gives (env.go, free.go,
                   programs.go): core, streams, intl and baileys.js for commands too; node.js, modules.js (stand-ins for the npm
                   packages bots load, which one in node_modules replaces) and bot.js for bots. baileys.js makes sendMessage's
                   content into messages, and leaves to Go what the app sends its own way. Its proto is internal/protojs over
                   hypermeow's descriptors: Object.keys(message)[0] must be the message's type. What only WhatsApp answers is a
                   name in model.ScriptCalls, done in wa/script.go; events are model.ScriptEvents, made in wa/scriptevents.go
                   only while a script listens. A send answers once it went or failed, as Baileys' does (`Backend.WhenSent`): whatever sends on a
                   goroutine in wa tells it (`b.doing`, or `b.out.going`; wa/outgoing.go), or a script would think it went. sendMessage and relayMessage go through
                   the same JavaScript for commands and bots. makeWASocket's socket names people by phone number (bots compare those), the
                   global sock and ctx by LID (flows keep those). testdata/baileys.txt has a bot for each thing people do: add one
                   with whatever you add
                   A bot (bot.go, docs/bots.md) is a script that goes on, on the same engine and sock but with no limits:
                   free.go gives it files, fetch, programs and media, node/node.js Node's modules, node/bot.js the bot
                   helper. Commands get none of that
internal/bot/      the Bot builder's bots: rules (rule.go: when, where, who, steps), flows and JavaScript bots, run by a
                   wrapper of the Backend over auto's (`withAuto`), so they go on without a window and in the
                   background. Kept in the backend's prefs (`bots`, `bots_on`; a logout keeps the first), each with
                   a folder in <data>/bots. Their sends don't end /afk (`Quietly`). Events wait for a script until its
                   file has run (`Bot.Wants`), or a message that came as it started was lost.
                   A flow (flow.go) is blocks and links; what a block still needs, its ways on (`Paths`) and what it
                   decides (`Decide`) are here, and the editor and its Try it ask for them: a new kind of block needs its
                   entry in the editor's `flowSpecs`, its form, and its step in flowrun.go. A block's ports are numbered by
                   its paths, so what adds or takes out one moves the wires (`flowForm.rewire`, `dropLine`, `addLine`).
                   Flows go to and from files in file.go (.flow.json, or a zip of them): chats, paths and snippets are left out
                   both ways, so someone's file can't name yours, and a new kind of block needs its place in `blockKinds` and,
                   if it can do harm, in `Powers`. The flows in docs/flows (a few examples) are written here, in
                   English, never copied from other bots; flows_test.go plays each from its file, and all-flows.zip has to
                   hold the same ones
                   docs/drawing-flows.md is for people who draw one, by the editor's labels.
                   docs/flows.md says all a flow's file may hold, for people and AIs that write one by hand: a new field, kind or
                   value of a block goes there too, which TestFlowDocs checks, with every example of the page
                   Try it runs code and opens pages for real, through a `Trial` (trial.go): the code's Backend is a stand-in
                   around a nil one, and `usercmd`'s `trials` has the functions of sock that may use it, so a function added
                   there needs its methods here. A value nothing gave is emptied and noted (`Blanks`), never sent as {name}.
                   Nothing limits flows, bots or commands, on purpose (the user's choice: limits that hold them back unseen
                   made them seem broken): don't add one. `flowRun.follow` only gives the app a turn every `breath` blocks,
                   and what still stops a script (memory, a regular expression) says so.
                   Runs that wait are kept in the prefs, each under a number of its own (`bot_wait:<n>`, listed in `bot_waits`),
                   so only those that changed are written; times are in `bot_clocks`, and values to remember in the bot's
                   folder. An answer is known by its button's ID (`InteractiveDraft.Answers`), which the message keeps
internal/auto/     AFK replies (/afk), and the /schedule jobs earlier versions queued: wraps the
                   Backend (`withAuto`; the host's, so they go on without a window), sees its events
                   and your sends, and keeps its state in the backend's prefs. In ghost mode
                   (/ghost) it refuses your own sends and schedules, but not its own
internal/sticker/  turns a picture into a 512x512 sticker, with meme text in the embedded Anton
                   font (OFL), and its own lossless WebP (VP8L) encoder: x/image only decodes
                   WebP, and libwebp needs cgo or, translated to Go, adds megabytes. Videos,
                   GIFs and animated WebP become animated stickers through the system's
                   ffmpeg (anim.go), when there is one, and so does a sticker's sound (sound.go)
internal/wa/       hypermeow backend: pairing, events, SQLite message store, name resolution;
                   server.json, which connects an account to another server than WhatsApp's, in server.go;
                   what a stored message shows, read from its payload (raw_payload, which
                   /catch shows, and edit_payload), in payload.go;
                   what's on its way and whether it went, for scripts, in outgoing.go; what their messages need encrypted
                   (events' answers and edits) and sticker packs made of pictures in scriptsend.go;
                   counting the messages missed while offline as they come in catchup.go, the history
                   sync's progress in syncprogress.go;
                   albums (an albumMessage, then each picture pointing back to it) in album.go;
                   the copies WhatsApp sends of a message in HD (filed under it) in copies.go;
                   how far uploads and downloads have got, and canceling them, in transfer.go;
                   sticker reactions (sticker messages filed under the message they react
                   to, wz_sticker_reacts) in stickerreact.go; stickers with a sound
                   (audioStickerMessage) in audiosticker.go; replies to announcements
                   (wz_comments) in comments.go;
                   Meta AI's answers (richResponseMessage, forwarded ones too) and the keys
                   of their formulas' pictures in richresponse.go;
                   polls, locations, contact cards and events (cards in bubbles) and the
                   votes and event answers they get (wz_votes) in polls.go;
                   WhatsApp's scheduled messages (conditionalRevealMessage, their reveal
                   keys, wz_scheduled and wz_reveal_keys) in schedule.go;
                   system messages (model.KindSystem), stored with a waWeb stub as their
                   payload and worded when read, in system.go;
                   each person's receipts of your messages (wz_receipts, for Message info;
                   a group message's ticks wait for every member) in receipts.go;
                   contacts' abouts (cached in wz_meta for the forward picker, with when
                   each was set from a raw usync) and a chat's Restricted chat
                   (LIMIT_SHARING, kept with its info; it can't be set) in about.go;
                   a chat's disappearing-messages timer (wz_chats.ephemeral, for the
                   avatars' timer badge) in timer.go; chats' themes set for everyone
                   (CHAT_THEME_SETTING, their photos in <data>/chat-themes) in chattheme.go;
                   voice messages' transcripts (wz_transcripts) in transcripts.go;
                   messages' translations (wz_translations) in translations.go;
                   channels' details and suggestions (wz_channels) in channels.go, their posts,
                   reaction counts, live updates and actions in channelposts.go;
                   the links only the server resolves (channels, business messages,
                   contact QR codes; `ResolveLink`) in links.go;
                   status privacy and your audiences (the status_privacy app state action),
                   the messages that say a status mentioned you or a group (wz_status_mentions)
                   in statusmention.go;
                   hidden statuses (userStatusMute) and the check that a status reaches only
                   the chosen audience in statusprivacy.go;
                   snippets (wz_snippets, their media copied to snippet-media/) in snippets.go
                   and snippetmedia.go; sticker packs (wz_sticker_packs, their stickers in
                   wz_pack_stickers) in packs.go; media retry requests (the phone uploading
                   expired stickers again) in reupload.go;
                   a group's messages shared with people added to it (group history
                   bundles) in grouphistory.go, and sharing them yourself in grouphistorysend.go;
                   Chat lock (locked chats and the secret code) in chatlock.go; options added
                   to polls in polladd.go; location requests in locrequest.go; statuses'
                   songs in statusmusic.go;
                   Zaps (instant photos and videos) in zaps.go; calls (the <call> stanzas
                   and call log records, stored as callLogMesssages) in calls.go;
                   voice and video calls themselves (meowcaller, wired to internal/callio) in livecall.go
internal/mock/     demo Backend with fake chats (used by -demo and cmd/screenshot); in
                   background.go, what tests of background accounts need (messages kept
                   for the next Start, counted starts and closes)
internal/photo/    scales and compresses photos to send (Standard, HD, Raw) and Shrink
internal/webpanim/ animated WebP (animated stickers), decoded one frame at a time
internal/lottie/   Lottie animations (WhatsApp's Lottie stickers, .was): parsed from JSON,
                   keyframes evaluated (prop.go), filled and stroked by a rasterizer of
                   its own (raster.go, stroke.go) with masks, mattes, trim paths,
                   repeaters, gradients, blend modes and embedded pictures (render.go)
internal/emojiset/ downloads the emojis into <data>/emoji: Noto Color Emoji, the 2D font, once;
                   Noto's 3D emojis (googlefonts/noto-emoji, 3dpng branch) and animated ones
                   (Google Fonts) one at a time, the first time each shows. A 404 is remembered
                   (an empty .none file). Also keeps the animations' decoded sheets (sheets.go), and the Custom style's
                   pack (custom.go: a zip or folder of PNGs the user chose, copied into "custom", never downloaded)
internal/mapfile/  maps a file into memory copy-on-write (the downloaded emoji font)
internal/offheap/  pictures whose pixels live outside the Go heap (animated emoji sheets)
internal/video/    plays videos with the OS's own player (Media Foundation on Windows,
                   GStreamer on Linux); other systems, and Linux without GStreamer, return
                   ErrUnsupported and open the system's player app.
                   OpenAudio plays voice messages and audio files the same way
internal/record/   records voice messages: the microphone (winmm's waveIn through syscall on
                   Windows; parec or arecord elsewhere) streams 16 kHz PCM into a temporary
                   WAV, keeping only its loudness in memory; the system's ffmpeg (on PATH)
                   encodes it to OGG Opus to send. -demo records a made-up voice (Demo)
internal/transcribe/ turns voice messages into text with whisper.cpp, which downloads (with the
                   model chosen) once the first Transcribe is agreed to, into <data>/transcripts
internal/translate/ translates messages on this computer: Firefox's models in Bergamot's WASM, run
                   by wazero (bergamot/), and fastText's language identification (detect.go). A
                   language downloads, once a translation of it is agreed to, into <data>/translations
internal/callio/   a call's devices: the microphone (internal/record's capture) and speaker
                   (pacat or aplay; winmm's waveOut on Windows) as 16 kHz frames, the camera
                   as H.264 and H.264 back into pictures, both through the system's ffmpeg
internal/klipy/    searches KLIPY's GIFs (trending, search, the share count) and downloads
                   their media, for the picker's GIF tab
internal/linkpreview/ reads a page's Open Graph tags (or title) for the preview of a link you
                   send; Settings > Privacy > Disable link previews turns it off
internal/osclip/   files and pictures on the system clipboard (Gio's carries only text)
internal/protojs/  WhatsApp's protobufs as Baileys' JavaScript has them: by the names of its proto object, their
                   fields in its spelling, read from and written to JSON and scripts' values
internal/remote/   the HTTP API the watch app (github.com/Chomosuke9/WazzapWatch, Amazfit, Zepp OS)
                   reads the open account through: chats, messages, sending, reactions, read, search,
                   and a long-polled list of changes, and pictures (profile pictures and a
                   message's photo or sticker, as small PNGs of 256 colors on black, in
                   images.go; requests that wait for the backend's events register in
                   `listen`). Search shares the backend's search of every chat with the
                   window's, so one cancels the other. Its shared/convert.js reads this JSON: change both.
                   It listens on this computer and its Tailscale addresses (port 8642), or
                   `Options.Hosts` (`ListenAddrs`), and asks for a bearer token; every request
                   runs on the UI goroutine (Options.Do). login.go links the account for the
                   headless mode: /login, a page asking for the token, and /v1/login's QR code
                   (SVG, internal/termqr) and pairing codes (`model.PhonePairer`). WazzapClients on other
                   computers use the same address and token for all of an account (control.go: `/v1/accounts`,
                   `/v1/rpc/<Backend method>`, `/v1/stream`, `/v1/files`), with hub.go keeping each account's
                   latest events so a client that lost the connection goes on where it was. wire/ is what both
                   ends say (JSON of the model's types; scripts' values are tagged in any.go), client/ the other
                   end: a `model.Backend` whose account is on another computer (see Remote accounts)
internal/download/ saves files and exported chats to the Downloads folder, for wa and remote/client
internal/camera/   the attach menu's Camera: opens the system's camera app and waits for the
                   photo it saves (no capture of our own; that would need each OS's capture API)
internal/filepick/ the system's "Open" dialog (comdlg32 on Windows; osascript on macOS;
                   elsewhere the XDG desktop portal's FileChooser over D-Bus, or else zenity
                   or kdialog), run on its own goroutine
internal/memtrim/  gives memory back to the OS after 10 s without a frame (see ui.Run)
internal/notify/   system notifications: WinRT toasts on Windows (replaced per chat, removed
                   when read, Reply and Mark as read through a COM activator); on Linux the
                   desktop's notification server over D-Bus (notify_linux.go: replaced and
                   removed by the server's number, Mark as read as an action, Reply where the
                   server has a reply box, as KDE's does); osascript on macOS
internal/desktop/  tray icon, one instance per data directory, start at login, window icon
                   (Windows and Linux; stubs elsewhere), whatsapp: links (links_windows.go: a ProgID
                   and Capabilities, so Settings > Default apps offers the app; a second
                   launch hands its link to the running one with WM_COPYDATA), and the system's light or dark theme (Settings >
                   Chats > Theme > System default, read again when the window gets focus),
                   and the names of microphones and speakers. On Linux (desktop_linux.go,
                   tray_linux.go): the tray icon is a StatusNotifierItem with a dbusmenu, over
                   D-Bus; the instance holds a flock and listens on a socket in
                   XDG_RUNTIME_DIR; start at login is ~/.config/autostart; links are a hidden
                   desktop entry made the default of x-scheme-handler/whatsapp (xdg-mime);
                   idle time comes from the compositor (ext-idle-notify-v1, on a small
                   Wayland connection of its own, idle_linux.go) or GNOME's or KDE's session;
                   devices from pactl; dropped files and raising the window from Gio's patch
internal/update/   updates from GitHub releases (Settings > Help and feedback; automatic updates, on by
                   default, check every few hours and install without restarting, ui/update.go):
                   downloads a patch from the running version when the update-patches
                   prerelease has one (bspatch.go, on the standard library's bzip2; kept off
                   the release's page; from the last ten releases), or else the executable
                   compressed with bzip2, kept there too, or else the whole one, checks
                   the signed SHA256SUMS, swaps the executable (the running one moves to
                   .old on Windows) and the UI restarts it with -wait-pid (ui/update.go).
                   Only tag builds (-X main.version=v1.2.3) update
internal/accounts/ the WhatsApp accounts linked on this computer (accounts.json), each with
                   a data directory of its own: the first is the data directory itself,
                   the ones added later are accounts/<n>; and how each runs while another
                   is open (Mode: off, a check every 5 to 60 minutes, or always connected)
                   and when it last checked
website/           the website (https://chomosuke9.github.io/WazzapClients/), a Go module of its own: `cd website &&
                   go run .` builds it into website/public (gitignored) from page.html, the docs and the README, with the
                   benchmarks on a page of their own (benchmarks.html, releases.go), and .github/workflows/pages.yml puts it
                   on GitHub Pages on a push to main, with the latest releases' numbers from the branch "benchmarks" in
                   website/releases (gitignored; without them that page says so). website/PRODUCT.md says what it's for and
                   what its numbers come from; flow.js follows internal/bot's rules, so change both
patches/           go-text, Gio, hypermeow and meowcaller patches and apply.sh, which builds third_party/
                   (gitignored)
```

## Window lifecycle and notifications

`-headless` (`Options.Headless`, `internal/ui/headless.go`) runs the same host and loop
without a window, tray icon, notifications or the emoji font (and automatic updates only
once turned on: `prefAutoUpdate` "on"): Smartwatch access
is on, where `-host`/`-port` say, with `-token` (or `$WAZZAP_TOKEN`) kept as the token, or
else the one made before (made once, an app preference that outlives logouts). `show`
does nothing; ConnEvents go to `headlessHost.conn`, which draws QR codes in text
(`internal/termqr`, redrawn in place on a terminal) and asks for `-phone`'s pairing code
(`wa.Backend.PairPhone`: WhatsApp wants it on a client that is linking, after its first
QR code). Lines typed in a terminal come as `reqConsole`; Ctrl+C or SIGTERM quits. No
`app.Main` runs, but on Linux Gio's libraries must still be there to start. A Windows
release is a GUI program, so `headlessConsole` attaches to the console it started from.

`ui.Run` (`internal/ui/host.go`) owns the process. Its goroutine is the UI goroutine
for good, with or without a window: a helper goroutine waits for each window event and
hands it over, so requests (tray, notification clicks, a second launch) are served even
while the window is minimized and Gio draws no frames.

- With the tray icon up and the user logged in, closing the window destroys it, which
  frees its GPU textures, and drops the window's `UI` and the package caches
  (`dropCaches`; add new package-level drawing caches there). The backend keeps running;
  the next window gets a fresh `UI` built from the stored chats plus the latest
  `ConnEvent`. `-background` starts without a window (start at login).
- Every backend event goes through `host.poll`: the notifier (`notifications.go`) sees
  them all, and the window's `UI` gets them through `hostBackend.Poll`. Only
  `MessageEvent`s with `New` set notify; backends set it for messages that just arrived
  (not history, edits, reactions or repeats).
- Several accounts can be linked; one is open (in the window) at a time. Switching
  (`internal/ui/accounts.go`: the ⋮ menu's "Switch account" and the login screen)
  opens the other one through `Options.Open`, or takes its backend from the
  background, and gives the window a new `UI`. The theme and other `appPrefs` carry
  over. Logging out with another account linked opens that one and takes the
  logged-out account off the list; so does switching away from an account that isn't
  linked.
- The others run as their `accounts.Mode` says (`internal/ui/background.go`, set in
  the switcher and on Settings > Account): not at all (the default, to keep memory
  low), always connected, or checked every 5 to 60 minutes: opened, connected until
  the backend's `CaughtUpEvent` (WhatsApp sent what it kept) and a few seconds more,
  then closed. Each has a backend of its own, wrapped with `withAuto` so AFK goes on
  (a check also runs when the next /schedule job of an earlier version is due, since
  `auto` drops late ones; WhatsApp's own scheduled messages need nothing here), and a notifier, which outlives a checked account's
  backend. Their backends open and close on goroutines and come back through
  `bgOpen`; everything else, polling them included, stays on the UI goroutine.
  Switching away from an always-connected account moves its backend and notifier to
  the background (`toBackground`) instead of closing it. One logged out, on the phone
  or from its settings page, leaves the list (`bgLoggedOut`). An idle connected
  background account costs about 2 MB (a big one's database about 10 more) and
  almost no CPU.
- An account can be another computer's (`accounts.Account.Remote`): see Remote accounts.
- Notification rules follow WhatsApp: one per chat, nothing while the window has focus,
  muted and archived chats only for mentions and replies to you, removed once the chat
  is read (here or on another device). Preferences are `Backend.Pref` keys, on unless
  "off" (`prefNotify*`, `prefBackground`; `notify_group_sound` follows the messages' sound
  until it's set). Each account's notifier follows its own
  account's preferences; its notifications' IDs are `<account Dir>|<chat>`, and a
  background account's name the account ("Alice · Work") and show while the window
  has focus. Clicking one, or its Reply or Mark as read, switches to its account
  first (`host.route`); Reply and Mark as read wait until it's online (`host.later`).
  The tray tooltip counts every account's unread chats, and so does the badge on
  the window's taskbar button (Windows; `internal/ui/badge.go`): an overlay icon,
  `desktop.SetBadge`, set on the window's thread and again whenever Explorer
  makes the button anew (`TaskbarButtonCreated`).

## Remote accounts

An account linked on computer A opens on computer B through A's Smartwatch access:
`ui.OpenAccount` gives `remote/client`'s Backend instead of `wa`'s, and the UI doesn't know.
The token gives full access, on purpose (the user's choice): no scopes, nothing refused.

- **A new method of `model.Backend` works over it by itself** (`control.go` calls it by
  reflection, on A's UI goroutine), but `remote/client` needs its own (`methods.go`):
  `ask` for what's read (cached, waits briefly, and `lateEvent` has the window read again
  when the answer comes after), `do` for what's done (queued in order, kept in `queue.json`,
  sent once by its ID), or a wait of its own. A read whose changes an event tells goes in
  `watched` and `announced`. One that blocks goes in `control.go`'s `anywhere` or `whenAsync`.
- A new `model.Event` needs its entry in `wire`'s `events`; `TestEveryEvent` and `TestEveryMethod` say so.
- Paths mean nothing on the other computer: a method given a file uploads it first
  (`post`, kept over a restart in `posts.json`; `withFiles` only where someone waits for
  the answer; `/v1/files`), and one that saves a file saves it on B.
- A connection dies without a word (sleep, another Wi-Fi): what waits for the network
  takes its context from `living`, which ends with the stream, and is done again. A client
  says it's there every 15 s (`/v1/here`), or A drops its stream after 45 (`silentMax`).
- A repeated call isn't done twice, by its ID, over A's restart too (`remote-calls`); one
  that sends must be in `control.go`'s `sends`, which also holds it while the account
  connects.
- An account is told by its `Hello.ID`, not its Dir alone: another may be linked in its place.
- On B an account's directory is its own, never the root (`List.AddApart`): deleting it is what
  forgets the account. One disconnected while its backend opens stays on the list until that's
  done (`host.forget`), or a new account would get its directory, and its backend.
- In `remote/client`, never take `b.mu` and then the media's `x.mu`: they're taken the other way
  round, and the window hung for good.
- Several windows can have one account: act on an event that answers a request (a joined
  group) only if this window asked.
- Preferences are B's own (theme, zoom, notifications...), except `wire.SharedPrefs`,
  which are the account's: a new one that changes what the account does goes there.
  A `PrefsEvent` has the window read them again (`loadShared`).
- Bots, /afk's replies and schedules of earlier versions run on A alone: on B `withAuto`
  gives `auto.Follow`, which only shows and sets the last two. B controls everything of the bots,
  on purpose (the user's choice: a headless A has no window): `u.bots` is a `bot.Control`, which is
  A's `bot.Backend` or, on B, `client.Bots`. What the Bot builder needs of the bots goes in that
  interface, with a call in `internal/remote/bots.go`. B has a copy (`bots.json`), read by a long
  poll only while the window reads it (`BotState`, `bot.Report`: what changed since). A change shows
  at once and goes through the queue; while one waits, A's list is ignored, or it would undo it.
  One with files goes through `posts`, and those after it too, to keep their order. A's paths are
  known by being in A's list (`theirs`); any other that exists here is B's and uploaded, and `Take`
  moves it into the bot's folder. Name such a path with `bot.Base`: A may be Windows. Try it's code
  runs on A (`BotTry`).
- B manages A's accounts on the account's page (`farSection`, `/v1/accounts/{mode,logout,add}`): how
  it runs there (`Account.Background`: a bot of one that's Off stops a minute after B leaves), logging
  it out, and linking another, which A opens for B to show its QR code.
- Help's update button updates A's app while an account of A is open (`farupdate.go`, `/v1/update`,
  `remoteControl.Update`; this computer's rows show under it only when they're needed). A does it all by
  itself, and is asked where it stands every second, also while it restarts: `wire.Update.Run` tells a
  new run from the old one. `updateRowsOf` draws the rows of both. A headless one runs the new
  executable in its own place, with the same process ID (`update.Restart`), so systemd sees nothing
  end. Before a release takes the old one's place it's started with `-h` (`update.Apply`, not on
  Windows): one that lacks a library there would leave the server off, its bots with it.
- An account in use from B stays connected on A whatever its mode (`host.inUse`), and is
  online while B's window shows it (`host.inFront`). B's own modes for it are Off and Always:
  a check would need a list of what came since. A doesn't offer accounts that are themselves
  another computer's.
- Reads run on B's UI goroutine and wait for the network: what the window asks for together
  is started together (`ahead`). Opening a chat takes one trip.
  Never page through a chat on the UI goroutine to find something: looking for the first unread
  message a hundred at a time was 20 trips, one after another, and froze the window for seconds.
  Have the other computer look (`FirstUnread`), off the UI goroutine (`unreadLoad`, `unread.go`),
  and read only the messages around what it found.
- `TestSameView` (`internal/ui/sameview_test.go`) draws the demo's pages from the demo and
  through a real server and client, and compares the pixels: add a view there with a new page.
  `WAZZAP_SAMEVIEW=<folder>` keeps the ones that differ. By hand, with two processes:
  `wazzap -demo -headless -port 8701 -token t`, then Connect to another computer with
  `http://127.0.0.1:8701/#t`.

## Conventions

- Keep the UI immediate-mode: state lives in plain structs, and every frame is rebuilt
  from that state. Don't cache widget trees.
- Keep UI code free of protocol types. The UI only sees `internal/model`; `internal/wa`
  converts hypermeow events into model events. The UI drains them with `Backend.Poll` on
  the window goroutine, so UI state never needs locks.
- hypermeow stores keys and sessions, not messages. `internal/wa/store.go` keeps chats and
  messages in `wz_*` tables of the same SQLite file (`%AppData%\WazzapClients\wazzap.db`).
- A message is stored as its payload, the waE2E protobuf it came or went as
  (`raw_payload`), plus its latest edit's (`edit_payload`). Everything it shows (media,
  thumbnail, file, link preview, quote, mentions, cards, buttons...) is read from them by
  `rawMsg.fill` (`internal/wa/payload.go`), the way `parse` reads a message that arrives;
  don't add a column for something the payload holds. The columns are only the envelope
  (sender, time), what happens to a message later (receipt, reaction, star, pin, edit,
  revoke, opened) and `kind`, `media` and `text`, copies kept for queries. Your own
  messages get a payload before they go (a file's, before its upload) and
  `setRawPayload` replaces it as they're sent. `dropOldMessages` drops the messages of a
  database from older versions, which kept them in columns of their own, once.
- Never call into hypermeow's device store inside a `wz_*` write transaction. It writes
  to the same SQLite file and would block until the busy timeout (see `onHistory`).
- Don't drop messages the app can't show: `parse` stores them as `KindUnsupported` ("This
  message couldn't load"). Add harmless protocol fields to `noContentFields`
  (`internal/wa/interactive.go`) instead. Business message buttons live there too.
- `u.msgs` is a window of the open chat, not all of it: pages of 100 load as the list
  nears either end, and at most 400 stay loaded (`internal/ui/paging.go`). Don't assume a
  message is in `u.msgs`; `jumpTo` loads the messages around one that isn't.
- One-to-one chats are keyed by LID when a mapping is known (`canonical`), because
  hypermeow treats the LID as the stable identity.
- Channels (newsletters) are stored like chats in `wz_chats`/`wz_messages`, plus their
  metadata in `wz_channels`, and are left out of the chat list. Status updates live in
  `wz_status`. Community structure is in the `parent`, `community` and `announce_sub`
  columns of `wz_chats`, filled from `GetJoinedGroups` on connect.
- Measure against real WhatsApp Desktop screenshots instead of guessing sizes. Use
  `cmd/screenshot -compare`, which renders the same view at the screenshot's scale next to
  it (see Commands). Full-window screenshots at 2000px wide are 1.22 px/dp; native
  2560x1600 crops are 1.5616 px/dp.
- Sizes are in `unit.Dp` / `unit.Sp`, never raw pixels. Convert with `gtx.Dp` / `gtx.Sp`.
- Colors live in `internal/ui/theme.go` (light and dark palettes). Don't hard-code colors
  in widgets.
- Watch memory use. Low RAM is the reason this project exists. Measure with
  `cmd/memprobe` before and after a change; the private working set is what Task Manager
  shows. Keep caches bounded by bytes, not just entries (see `imageCache`).
- UI tests run on a clock of their own (`internal/ui/main_test.go`): 15:00 UTC on a fixed
  day, moving on in real time, read by the mock (`mock.Clock`) and the UI. The demo chats
  are dated "today at 09:02" by it, so on the real clock tests passed in one time zone or
  hour and failed on CI, which runs in UTC. Use `testNow()` in tests, never `time.Now()`,
  and backend code should read its clock (`b.now()`), not `time.Now()`.
- UI tests click real buttons, so `TestMain` replaces `startTarget` (`open.go`), which
  opens links in the browser or email app. Open links through `openURL` or `openTarget`,
  and give anything else that starts a program a variable tests can replace (`openFiles`).

## Animations

The helpers are in `internal/ui/anim.go`. Each frame computes an animation's progress
from `gtx.Now`; a moving one asks for the next frame, and nothing asks at rest
(`TestIdleAtRest` checks this).

- Settings > Performance > Animations (`perf.animations`) makes `tween` and `follower`
  jump to their end. New animations built on them obey it for free; anything that
  steps itself from `gtx.Now` (the typing dots, the jump-to-message glide) checks it.
- Once the user hasn't touched the keyboard or mouse for `idleAfter` (a minute), GIFs,
  video notes, animated stickers and animated emojis show a still picture until the
  next input (`u.rest`, `resting.go`): `animFrame`, `gifFrame` and `drawEmojiAnim`
  refuse, so new things that play on their own should go through them or check
  `u.rest.on`. A video note playing with sound goes on.
- `tween` is an on/off progress (a popup opening, a panel sliding) that turns around
  midway without jumping. `follower` glides a number to a new target (tab underlines),
  and `switcher` moves a highlight between items (the open chat, the active rail
  button). Hovers and other per-widget fades go through `u.hover` and `u.anims`.
- A closing overlay keeps its state with a `closing` flag (or a "ghost" copy of what
  it showed) and draws with `fadeOut(gtx)` while it fades, so clicks go through.
  Check `isOpen()` or `shown()` rather than the raw fields.
- Don't animate icon or `cachedGlyph` colors: both are cached per color. Cross-fade
  two colors with `withOpacity`.
- Keep opacity layers small (menus, pickers, rows). For big areas, fade a backdrop's
  color and the parts on it one by one, or cover content on a plain background with a
  `veil` of that background.
- Lay out vertical lists with `u.scrollList`, not `List.Layout`: besides the scrollbar,
  it takes the mouse wheel before the list and glides each notch in and out the way
  Chrome scrolls WhatsApp Web (CSS ease-in-out, 100 to 200 ms); a notch that comes
  mid-glide starts a new curve from the speed the list has, so a spinning wheel cruises
  instead of surging at each notch (`wheelList`, `internal/ui/scroll.go`). On Windows,
  touchpad deltas (not multiples of 120) move the list at once.
- Frames go out one per display refresh, but start unevenly (4.5 to 7.5 ms apart at
  165 Hz), and steps worked out from those times judder. The window's `gtx.Now` comes
  from `frameClock` (`anim.go`), which moves by whole refresh intervals while frames
  follow each other. Tests and `cmd/memprobe` draw with the real (or test) time.
- Film an animation with `cmd/screenshot -film` (see Commands) to check its frames.
- Run `gofmt`, `go vet ./...` and `go build ./...` before you finish.
- The app is MPL-2.0 (`LICENSE`); the executables are GPL-3.0 as a whole, since
  hypermeow links libsignal-protocol-go. After changing a dependency, or bundling a
  font, icon set or data from elsewhere (add its license file beside it and to `bundled`
  in `cmd/notices`), run `go run ./cmd/notices` and commit `THIRD_PARTY_NOTICES.md`.
  Don't add WhatsApp's or KLIPY's logos: the names only say what the app works with.

## Commands

```sh
sh patches/apply.sh            # once after cloning: builds the patched go-text, Gio, hypermeow
go run ./cmd/wazzap            # run the app (links to WhatsApp via QR code)
go run ./cmd/wazzap -demo      # run with fake chats, no network
go run ./cmd/wazzap -background  # start in the tray, without a window
# Headless: no window, tray or notifications, only the watch's server. Links from the
# terminal (QR code in text, or a number typed for a pairing code), -phone, or /login:
go run ./cmd/wazzap -headless -host localhost,tailscale -port 8642 -token <token>
# A busy account, two builds compared (the server as in cmd/crowdbench/privwa/Dockerfile):
WA_API_PASSWORD=... go run ./cmd/crowdbench -app main=./wazzap-main -app new=./wazzap-new
# The same with their windows (Xvfb, xdotool and ImageMagick); -shots keeps screenshots:
WA_API_PASSWORD=... xvfb-run -s "-screen 0 1200x780x24" go run ./cmd/crowdbench -window -shots shots -rate 5 -live 200 \
    -missed 500 -app main=./wazzap-main -app new=./wazzap-new
# On a private server, for tests: a folder with its server.json (internal/wa/server.go):
go run ./cmd/wazzap -headless -data <folder> -phone 628123456789
go run ./cmd/screenshot        # render preview PNGs into ./docs/
# Every screenshot in docs/screenshots, the README's too (the list is readmeShots in cmd/screenshot/readme.go):
go run ./cmd/screenshot -readme -w 1600 -h 1000 -scale 1 -out docs/screenshots
go run ./cmd/memprobe -demo    # memory benchmark (Windows); -data <copy of the data dir>
# Scroll the chat list for 1200 frames and print frame times, CPU, GCs, the frame
# rate and late frames; -ballast adds live heap like a long session's, -cpuprofile
# writes a profile. -chat scrolls the first chat's messages instead, and -size sets
# the window in dp (1706x1040 is about a maximized 2560x1600 window at 150%):
go run ./cmd/memprobe -data <copy> -scroll 1200 -ballast 60 -cpuprofile cpu.pprof
go run ./cmd/memprobe -demo -scroll 2000 -size 1706x1040 -chat
# Animated emojis from the downloaded ones: -emoji scrolls the emoji picker (or, with
# -chat, the chat -open names); -pref sets app preferences as Settings would:
go run ./cmd/memprobe -demo -emoji "$APPDATA/WazzapClients/emoji" -scroll 1500 -size 1706x1040     -pref emoji_anims=64 -pref gc_percent=200 -pref zoom=200
go vet ./... && go build ./...

# Side by side with a WhatsApp screenshot (writes compare.png and ours.png).
# -view: chats, archived, status, channels, communities, settings, general, profile,
# account, accounts (Settings > Account with demo accounts), accountmode and
# accountcheck (the pages of an account always connected and of one checked),
# privacy, lastseen, blocked, chatsettings, theme, uploadquality, appearance, apptheme, notifications, notifygroups, shortcuts, extras (and its pages
# extraslash, extramessages, extramedia, extrascreen, extrawatch, gray, commands, snippets, bots), help,
# videovoice, microphone, storage, stickers, info, chatdocs and chatlinks (the info panel's Docs and Links tabs), statusviewer, contact (a group member's contact info:
# -contact <id>, default the demo business nova@lid)
go run ./cmd/screenshot -compare shot.webp -crop 0,0,2000,1250 -scale 1.22 -view status
# A crop of the right edge of a 2560x1600 window, with the info panel scrolled:
go run ./cmd/screenshot -compare info.png -crop 0,0,795,1597 -win 2560,1600 -right \
    -scale 1.5616 -view info -infoscroll 7 -infooffset 40
# Render one overlay with demo data (menu, albummenu (-ochat family), accounts, connect, connectwrong and connectaccounts (Connect to another computer), loginaccounts, loginphone, loginphonewrong, logincode and logincodegone (linking with a phone number: the form, a wrong number, the code, and it run out), acctmode (an account's background modes, over the switcher: -at 1170,455), slash, slashkick, slashcalc, slashrun, scheduled (scheduled messages' notes and the AFK bar), schedpanel (the Scheduled messages panel), formatting (the composer drawing formatting), catchup (missed messages being counted), syncbar (the history sync's banner), syncing, syncwaiting, syncdone and syncstopped (its dialog), sendmenu (the send button's menu: -at 1858,1078 with -ochat work), schedule (Schedule message), interactive and interactivedemo, interactivelist, interactiveoffer, interactiveflow, interactiveform, interactivesteps, interactivepayment, interactiveways, interactivepix, interactiverequest, interactiveupdate, interactivereminder, interactivecarousel (the Interactive message builder, for each type), bots, botnew, botrule, botsteps and botcode (the Bot builder: its page, a new rule, a rule, its steps, a script), flow, flowempty, flowtodo, flowtry, flowimport (what importing a zip asks), flowmany, flowmenu, flowmessage, flowform, flowbuilder and flow-<kind> (the flow editor: its example, an empty canvas, blocks that need something, its chat, 100 blocks, the menu of blocks, an Interactive message block, a form being filled in its chat, its message in the builder, and the form of a kind of block, such as flow-choose), interactivesent (a carousel in the chat), interactiveemoji (the emoji picker over it), ghost (/ghost; open a
# group: -ochat work), membertag, membertagtyped and membertaginfo (your member tag's dialog, empty
# and with one typed, and the member list with tags: -ochat work), statusviews (your status's Viewed by sheet), statusshared and statussharedphoto (a channel's post shared to your status: its card), statusmention and statusmentioned (a status mention's card, and the status it opens: -ochat work), chatmenu, mute, lists, msgmenu, stickermenu, emoji, sticker, gifs (the GIF tab with demo results), viewer, forward, forwardpick (two chats picked), reply, replyphoto, linkpreview, linkloading (its card while it loads), invite,
# delete, select, edit, edits, recording, recordingpaused (a voice message being recorded, paused), reactions (who reacted: -ochat work), replies (an announcement's: -ochat work-ann), stickerreact (sticker reactions on the chat's last messages), stickerring (20 of them around a bubble), stickerreactors (who gave them), stickersound (stickers with a sound, and reactions: -ochat work), soundpicker (the picker with some), reactpicker (the reaction picker under the reaction bar, with its Sticker tab), reactstickers (its Sticker tab), transfers (files uploading and downloading: -ochat mom -h 2400), mention, mentioned, shortcode (the :emoji: picker), votes (a poll's or event's votes: -ochat design or family), search (WAZZAP_DEMO_SEARCH=<query>), membersearch, listsearch (the chat list's search, the same variable), listchip, newlist, selectchats, applock, applockon, lockscreen, linkbar (the bar asking to open WhatsApp links here), pack and packtab (a sticker pack's dialog, and the picker with the chat's packs added: -ochat clara), mypacks and mypacksdrag (Your stickers with them, and its first pack dragged), channellink (a channel's link, to follow), sharelink (a share link's chat picker), zoombubble, zoommenu, privacy (also
# privacystatus, privacycommunities); your own commands: usercmds (their page), usercmdadd (its dialog), usercmdpick (one in the picker); the Media panel:
# gallery, gallerydocs, gallerylinks, galleryselect, starredall (the ⋮ menu's Starred messages); selectmenu, newlistchats; the open chat's convmenu, theme,
# encryption, addmember, invitelink, left (a group you left: -ochat family), and its info pages perms, starred, changes, admins, timer, restricted, chatgallery;
# the Chat theme panel's pages theme, themebubble, themewall, themecolor, and accent (the App theme color Red);
# channels: channelinfo (-ochat techdaily@newsletter, or wazzapnews@newsletter for one of your own, bola@newsletter for a
# suggestion's preview; convmenu and msgmenu work there too), channelnew (Create channel), channeladd (the ⊕ menu);
# custom mentions: mentions (a group's page), custommention, newmention (its name's error), custompick (the picker offering them), mentionpeople (a message's custom mention clicked: its people);
# privatemention (the picker in a private chat: -ochat rina); voice messages' transcripts: transcripts (in each of their states: -ochat work), transcriptwhy,
# transcriptlang (a chat's language), transcriptinfo (its row in the chat's info), transcriptsettings;
# translations: translated (messages translated, kept as they came and translating: -ochat work),
# translate and translatepick (a chat's translation dialog, and its languages), translateinfo, translatesettings;
# calls: call (a voice call you're in), callvideo, callring (a video call ringing), callmenu (the header's
# call card: -at 1050,35), callcams (the camera button's menu: -at 70,660), each -ochat rina; callgroup (a group's video call: -ochat work);
# a group's info being edited: groupname, groupdesc, groupphoto (its picture's menu); descmore (a long description cut with Read more); statusmore, statuscaption, statuswhole (a long text status and caption, and the caption shown whole); picview (the chat's picture, big); the list column listwide, listnarrow, listhidden; the send view: tray, sendedit, sendcrop, sendfilter, senddoc, sendslash (the command picker over the caption), with
# WAZZAP_DEMO_PHOTO=<a photo> to edit) into <out>/overlay-<name>.png:
go run ./cmd/screenshot -overlay msgmenu -at 700,300 -out /tmp/shots
# -light draws an overlay, or a film, in the light theme.
# Film an animation into <out>/film-<name>.png: frames -step apart, opening on top and
# closing (Esc) below. Also info, message, reorder, typing, typists (a second person
# typing in a group, then the first stopping: -ochat work), ghost (on, then off), privacy (on, then off),
# privacyhover (privacy mode on, the pointer at -at), vote (in a poll: -ochat design,
# moving the vote below), scroll (the wheel turned up at -at, then a message comes),
# hover (the pointer at -at) and flowdrag (in the flow editor: a block dragged from the
# list into a wire, then a wire pulled to nothing; at the default size):
go run ./cmd/screenshot -film msgmenu -at 700,300 -scale 1 -w 1100 -h 700 -step 40ms -out /tmp/shots
# Draw emojis in another Emoji style (2d_anim_alone, 2d_anim, 3d or custom) from the pictures the
# app downloaded (none are downloaded here; the missing ones draw 2D):
go run ./cmd/screenshot -emoji 3d -emojidir "$APPDATA/WazzapClients/emoji"
# Set app preferences as Settings would, for an overlay or a film (repeatable):
go run ./cmd/screenshot -overlay page:chats -pref archived_rail=on -out /tmp/shots
# Draw with a palette (catppuccin, catppuccin-macchiato, catppuccin-frappe, tokyonight,
# tokyonight-storm, tokyonight-moon, gruvbox, everforest, solarized, ayu), or palette:hue for another of its accents; the
# overlay palette is the Appearance page with Catppuccin chosen:
go run ./cmd/screenshot -scheme tokyonight:red -out /tmp/shots
# Render your real stored chats instead of demo data (no network):
go run ./cmd/screenshot -compare shot.webp -crop 0,0,2000,1250 -scale 1.22 \
    -data "$APPDATA/WazzapClients" -view channels
```

## Committing

- Stage files by name (`git add path/to/file.go`), never `git add -A` or `git add .`.
- Never commit `third_party/` (the patched go-text, Gio, hypermeow and meowcaller that `patches/apply.sh`
  generates, ~56k lines each) or `.idea/` (IDE settings). Both are gitignored; if either shows up as
  untracked, the `.gitignore` is missing or out of date, so sync with `origin/main`.
- Check `git diff --cached --stat` before committing. A change of tens of thousands of
  lines means something generated got staged.
- Before committing on `main`, check that it isn't behind `origin/main`
  (`git fetch && git status`), so the commit lands on the current code.
