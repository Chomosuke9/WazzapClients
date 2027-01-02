# Dependency patches

`typesetting.patch` patches go-text (`github.com/go-text/typesetting`, Gio's
text library) to use far less memory for fonts, and lets the app swap emoji
pictures. `gio.patch` patches Gio (`gioui.org`) so it lets go of pictures it
drew and keeps work between the frames of a scrolling list. `hypermeow.patch` patches hypermeow (`github.com/polymorfa/hypermeow`)
so it decrypts status updates, can send to some of status@broadcast, can take scheduled messages back,
sends stickers with a sound as stickers, chat themes as chat themes and Zaps as Zaps, adds options to polls, sets attributes of your own on a message's stanza,
can send a group message to some of its members (a group history bundle), reads a group's Send message history setting, reads a user's default disappearing-messages timer (`disappearing_patch.go`), and asks for missed messages in batches. `meowcaller.patch` patches meowcaller
(`github.com/purpshell/meowcaller`, calls) so a group call's offer is one WhatsApp takes. `go.mod` replaces the modules with
`third_party/typesetting`, `third_party/gio`, `third_party/hypermeow` and `third_party/meowcaller`,
which `apply.sh` builds from the Go module cache and are not checked in:

```sh
sh patches/apply.sh
```

Run it after cloning, and again when the patch or the go-text version in
`go.mod` changes. Until then the build fails with "replacement directory
./third_party/typesetting does not exist".

What `gio.patch` does (marked `WazzapClients patch`):

- `gpu/retain.go`, `gpu/gpu.go`, `gpu/path.go`: two caches for lists that
  scroll. The coverage cache keeps a path's stencil coverage in a page of
  its own (2048x2048 R16F, 8 MB) and reuses it while the path is drawn at
  the same size and sub-pixel offset, as text is while a list scrolls by
  whole pixels; upstream stenciled every path of every frame. Paths
  recorded in the frame's own ops, and ones clipped differently from frame
  to frame (the edge of a list), aren't cached. The raster cache draws a
  call added with `op.CallOp.AddRaster` (`op/op.go`, `internal/ops`'s
  `TypeRaster`) from a texture: on the second frame that replays the same
  recording (an `op.Ops` not reset since) its content is rendered into a
  texture, and from then on drawn as one quad at any whole-pixel offset,
  without decoding its ops (`ops.Reader.SkipNextCall`). A picture is of
  one call's range of its `op.Ops`, and is drawn only under the paint it
  was captured with (content may paint with the caller's color). Content
  holding opacity layers or deferred ops, that leaves the transform
  changed for the ops after it, or that is bigger than the device's
  textures (or 4096 px) is drawn as usual, from the state it was called
  in. So is content that wouldn't fit in 32 MB once the pictures not
  drawn this frame go, for 30 frames before it's tried again. Textures are
  made and released only once the frame has begun, after the backend
  saved a shared context's state; content whose texture can't be made then
  draws as it is that frame, each draw cut to what shows. Pictures go after 120 frames unused;
  recordings that can't be pictures are forgotten the same way.
  `gpu.RasterStats` counts the pictures made and drawn, and
  `gpu.FailRasterTextures` makes new textures fail, for tests. Content a capture lets go of (that, or
  content that doesn't show) takes the path cache entries its paths made
  with it (`dropPaths`, `opCache.forget` in `gpu/caches.go`): the next path
  with the same key (an avatar's circle, a label's text) otherwise drew its
  raw outline as vertices, slivers and scribbles.
- `gpu/internal/opengl/opengl.go`: vertex attributes and uniforms that hold
  the value already aren't set again. Every draw set them all, a cgo call
  each: 14% of a frame's encoding.
- `app/uncapped.go`: `app.SetUncapped`, for the FPS counter
  (`WAZZAP_FPS=1`): an animating window draws its next frame as soon as the last
  is done instead of once per display refresh. On Wayland it doesn't wait
  for the frame callback (but for one within 500 ms, so a hidden window
  stops) and asks for the next frame from the event loop, after it reads
  the compositor's events (`os_wayland.go`); vertical sync is off on
  Wayland, X11 and Windows meanwhile. Gio's `EnableVSync(false)` on
  Wayland ran with no context current and did nothing, so the swap
  interval is now set in `wlContext.Lock`: 0, since a present waits for
  the frame callback itself (below).
- `io/input/router.go`: `input.Invalidations` counts the redraws asked
  for and `input.Inputs` the events other than the pointer moving or
  scrolling; `op.Defers` counts `op.Defer`'s calls (atomically: Routers
  and Ops may be used on goroutines of their own). The app's row reuse
  (`internal/ui/rowcache.go`) reads them. `gpu/headless/raster_test.go`
  checks the raster cache.

- `gpu/gpu.go`: the renderer clears its list of the frame's image draws
  before reusing it. Truncated, the list kept pointing past its new length
  at the pictures of earlier, busier frames, which stayed reachable until a
  frame drew as many: closing the emoji picker with its animated emojis left
  ~50 MB of their frames in the heap.
- `text/lru.go`, `text/shaper.go`: the shaper's caches of laid out paragraphs
  and of text outlines are bounded by bytes too (8 and 16 MB), not only by
  1000 entries. An entry is as big as its text, and every key pressed in a
  paragraph makes a new one of all of it: 1200 keys in a message of 12,000
  characters kept over 900 MB until the window closed. What was used in the
  last 250 ms stays whatever it takes, or it would be made again every frame.
  `text/lru_test.go` checks it, and the app's `TestLongTextMemory`.
- `gpu/gpu.go`: a path that is outside the viewport or the clips it's in gets
  no vertices (`drawOps.hidden`); upstream built them for all of a long text,
  most of it scrolled away. The room a busy frame took for vertices goes once
  frames need less than a quarter of it (60 MB stayed before).
  `gpu/hidden_test.go` checks both.
- `widget/editor.go`, `widget/text.go`: `Editor.Shown` tells an editor as tall
  as its text, in a list that scrolls, which part of it can show, and only
  those lines are painted. The code editors use it (`codeEditor`).
- Keyboard use (`internal/ui/keyboard.go`). `io/key`: `key.FocusTrap`, an
  `event.Op` tag that keeps Tab, Shift-Tab and the new `key.MoveFocusCmd`
  among the focusable handlers recorded after it (a menu or dialog), and
  clears a focus outside them. `io/input`: `Source.Focus` tells the focused
  tag, its area in window coordinates (for the focus ring), whether a trap
  is up and whether the last press was a key's; `SyntheticCmd` routes
  made-up events after the frame (Shift+F10 right-clicks the focused
  element). `MoveFocus` no longer panics on a focus that's gone. `widget`:
  `Clickable.NoFocus` keeps scrims out of Tab's way.
- `widget/editor.go`: Ctrl+Backspace and Ctrl+Delete delete a word. Where
  the shortcut modifier is also the one that moves by words (Ctrl, anywhere
  but macOS) the editor took them for a shortcut and did nothing.
- Arabic and RTL text rendering and editing (`text/gotext.go`, `text/shaper.go`,
  `widget/index.go`, `widget/text.go`, `widget/editor.go`): `shaperImpl.Shape`
  adds `g.Offset.X` instead of subtracting it (matching `Bitmaps` and HarfBuzz
  GPOS anchor coordinates, so Arabic diacritics stay centered over their base
  letters); `text.Parameters.AutoDirection` and `widget.Editor.AutoDirection`
  resolve each paragraph's base direction per UAX #9 rules P2-P3 while keeping
  the caret's arrow navigation matched to the active paragraph; and
  `glyphIndex.closestToLineCol`/`closestToXY` use `line.xOff` as the visual end
  of an RTL line so multi-line RTL selection and End-of-line work accurately.
- Linux desktop integration (`app/`), for `internal/desktop`:
  `SetDropHandler` hears of files dragged from another program over a
  window and dropped on it, on Wayland (`os_wayland.go`: the data device's
  drag offers, which upstream throws away) and X11 (`os_x11_dnd.go`: XDND).
  `SetActivationToken` and `Perform(system.ActionRaise)` on Wayland bring a
  window to the front through xdg-activation, which upstream doesn't speak
  (`wayland_xdg_activation.c` and `.h` are wayland-scanner's output for
  wayland-protocols' `staging/xdg-activation/xdg-activation-v1.xml`,
  generated like the files beside them, see `os_wayland.go`'s
  `go:generate` lines).
- `app/os_wayland.go`: a window draws only after the frame callback of
  its last frame, configures included (upstream waited only while
  animating). A hidden window (on another workspace) gets no callbacks and
  its buffers aren't released, so the configures it got drew until
  `eglSwapBuffers` blocked, and with it the event loop: the compositor's
  pings went unanswered and Hyprland called the app unresponsive.
- `app/os_wayland.go`, `egl_wayland.go`, `vulkan_wayland.go`,
  `internal/egl/egl_unix.go`: frames drawn ahead. A compositor composes
  soon after it sends the frame callbacks (niri about 3 ms after, at
  165 Hz), and upstream drew a frame only once the callback came: a frame
  that took longer to lay out and render waited for the next refresh, so
  scrolling alternated between one and two refreshes a frame and
  juddered. A window that animates now draws its next frame as soon as it
  presented the last (from the event loop, after it reads the
  compositor's events), flushes it to the GPU, and its present waits for
  the last frame's callback (`waitFrame`, on a queue of the callbacks' own
  so no other event is dispatched inside a frame), then asks for this
  one's and swaps: the commit comes right after the callback and a frame
  may take a whole refresh interval. A present that waits 100 ms in vain
  (the window isn't shown) is skipped, and the window draws again once
  the callback comes. A frame that did 5 ms of work went from 92 to 164
  frames a second at 165 Hz.
- `app/os_wayland.go`, `internal/fling/animation.go`: a mouse wheel's
  notch scrolls exactly 120 px, as on Windows (upstream: the axis value,
  15, times 10), so the app tells notches from a touchpad's motion. A
  touchpad's deltas and its fling are scaled from surface coordinates to
  pixels, as positions are (upstream moved lists by half the fingers'
  distance at a buffer scale of 2); the fling isn't rounded to whole
  pixels (`TickFloat`), and its events carry their own time, not the last
  scroll's.
- `app/os_windows.go`, `app/os_wayland.go`: a size given along with
  Maximized is the one the window goes back to (upstream ignored it), so a
  window that opens maximized keeps the size it had before. On Windows a
  new size also keeps the whole window on its monitor: Windows places a new
  window before it knows its size, and a big one hung off the edge.
- `app/os_wayland.go`: fractional scaling. Where the compositor has
  `wp_fractional_scale_v1` and `wp_viewporter` (niri, KDE, Hyprland,
  GNOME), a window draws at the scale it prefers (`preferred_scale`, in
  120ths): a buffer of round(size × scale) pixels at a buffer scale of 1,
  shown at the surface's size by a viewport. Upstream drew at the outputs'
  integer scale, rounded up, and the compositor scaled it down: on a 1.5×
  output, 3412x2132 pixels for a full 2560x1600 screen, 78% more to draw,
  and text blurred by the scaling. `bufScale` is what pointer and touch
  positions, scrolling, the metric and the text input's caret go by;
  without the protocols it is the integer scale, as upstream. The cursor
  keeps its integer buffer scale. `wayland_fractional_scale.*` and
  `wayland_viewporter.*` are wayland-scanner's output (`go:generate`).
- Pasting after a paste that found nothing (`io/input/clipboard.go`,
  `app/os_wayland.go`). A read of an empty clipboard never answers: the
  router kept the editor waiting for it and never asked the driver again,
  and the Wayland driver kept its read marked as under way, so pasting
  stopped working until the app restarted. The router now asks the driver
  on every read, the driver ends a read with nothing to read, and a read
  whose owner never finishes writing gives up after 5 seconds.

What `hypermeow.patch` does (marked `WazzapClients patch`):

- `message.go`: since November 2026 WhatsApp delivers status updates as
  `<status from="status@broadcast">` stanzas with the `<enc>` nodes a
  `<message>` had. hypermeow (and upstream whatsmeow) handled `<status>` as
  a plaintext newsletter update only, and acked and dropped the rest, so no
  status arrived. One with `<enc>` now goes through `handleEncryptedMessage`;
  the node keeps its tag, so the ack is still `class="status"`.
  `status_patch_test.go` checks it. Drop the patch once hypermeow does this.
- `send.go`: `SendRequestExtra.StatusRecipients`. A message to
  `status@broadcast` went to the list the server keeps (`GetStatusPrivacy`),
  which knows only My contacts, My contacts except and Only share with; with
  it set, it goes to those people (and your own devices) alone, like
  WhatsApp's `statusJidList`. A status goes to the audience chosen on the
  phone this way (`statusAudience`), and a like, a reaction, to its poster
  alone (`internal/wa/statuslike.go`).
  Other broadcast lists take it too: the server tells linked devices nothing
  of who is in them, so a script names them (`statusJidList`).
- `send.go`: `SendRequestExtra.Attrs` are set on the message's stanza over its
  own, channel posts' too, after what the stanza holds is made by its own type:
  the `additionalAttributes` of a script's `relayMessage`, and an event's
  `type="event"`. `attrs_patch_test.go` checks it.
- `status_patch.go`, `send.go`: a message to `status@broadcast` goes to LIDs
  alone, your own account's included (`statusLIDs`). The server answers a
  list that mixes phone numbers and LIDs with error 400 (whatsmeow issue
  1293), and hypermeow added your own phone number to every list: a like,
  sent to its poster's LID, never went. LIDs come from the store, missing
  ones from the server (one usync); someone without one is left out.
- `send.go`: a `MESSAGE_UNSCHEDULE` protocol message (taking a scheduled
  message back) goes with `edit="7"`, as phones send it. hypermeow sent it
  with no edit attribute.

- `send.go`: a sticker with a sound (`audioStickerMessage`) goes as
  `type="media"` with `mediatype="sticker"`, as phones send it. hypermeow sent
  it as `type="text"`. `audiosticker_patch_test.go` checks it.
- `send.go`, `download.go`: a chat's theme for everyone (`CHAT_THEME_SETTING`)
  goes as `type="media"` with `mediatype="chat_theme"`, without which phones
  drop it, and `MediaChatWallpaper` uploads and downloads its photo.
  `chattheme_patch_test.go` checks it.
- `send.go`, `instant_patch.go`: a Zap (WhatsApp's Instants) goes as
  `type="media"` with `mediatype="instant_image"` or `"instant_video"`
  (WhatsApp Web's `WAWebBackendJobsCommon`); receivers drop one whose
  mediatype doesn't match. An `instantVideoMessage` (field 140) isn't in
  these protobufs, so `hasInstantVideo` looks for it in the unknown fields.
  `instant_patch_test.go` checks it.
- `msgsecret.go`: an option added to a poll (`secretEncryptedMessage`,
  `POLL_ADD_OPTION`) is decrypted under the "Poll Add Option" use case, as
  WhatsApp Web's `WAUseCaseSecret` does (upstream used "Poll Edit", which
  fails), and `EncryptPollAddOption` makes one.
- `send.go`: a poll of any version (V2 to V6) and an added option go as
  `type="poll"`; an added option has no `polltype` (`WAWebSendMsgMetaNode`).
- `send.go`, `upload.go`: `SendRequestExtra.GroupRecipients` sends a group
  message to those members alone (and your own devices), encrypted to each
  device without the sender key, as WhatsApp Web sends a group history
  bundle (`GROUP_MSG_TYPE.DIRECT`); `UploadGroupHistory` uploads the bundle
  under document keys to the `group-history` MMS path.
- `offline_patch.go`, `client.go`: missed stanzas are asked for in batches
  (`<ib><offline_batch count="200"/></ib>`). The login says pull mode, but
  nothing asked, and the server sent about 20 messages a second (10,000 of them
  took nine minutes). `handlerQueueLoop` counts the stanzas it has handled and
  asks again while two batches or less are left, so at most 600 are under way.
  The handler queue holds 2048 for that (256 upstream): a full one resets the
  connection. `offline_patch_test.go` checks it.
- `send.go`: the `<biz>` node of a message with buttons names its native flow
  `mixed` whatever they are, and leaves out `actual_actors`, `host_storage`,
  `privacy_mode_ts` and `<quality_control>`, which made recipients' apps say
  that a business hosted by Meta sent it. A list goes as `product_list`: the
  server doesn't deliver a `single_select` one. `messaging_test.go`,
  `business_test.go` and `business_carousel_test.go` expect that now.
- `bizflow_patch.go`, `send.go`: a form's or a payment's `<biz>` node names the
  flow of its first button (`form_message`, `payment_info`, `payment_reminder`,
  and `order_details` for `review_and_pay`), without a version: Android drops
  one that goes as `mixed`. `bizflow_patch_test.go` checks it.
- `device_patch.go`, `send.go`, `retry.go`, `client.go`:
  `Client.PatchMessageForDevice` gives each device of a private chat a form of
  the message of its own, under one stanza, resends included. Phones and
  WhatsApp Web show a copy-code button in different forms
  (`internal/wa/interactivepatch.go`). `device_patch_test.go` checks it.

After `go get github.com/polymorfa/hypermeow@main` run `apply.sh` again; if
the hunk no longer applies, regenerate the patch as below.

What `typesetting.patch` does (each change is marked `WazzapClients patch`):

- `font/opentype/tables/glyphs_glyf_src.go` and its users in `font/`: glyphs
  are parsed on demand. Upstream parses a font's whole `glyf` table when it
  loads, about ten times the table size in heap (17 MB for MS Gothic).
- `font/opentype/bytes.go`, `reader.go`: a `BytesReader` resource returns
  tables as subslices instead of copies (the bundled Go fonts and the
  memory-mapped emoji font, see `internal/ui/fonts.go`).
- `fontscan/mmap*.go`, `footprint.go`: system fonts are memory-mapped
  (copy-on-write) instead of read into the heap.
- `font/font.go`, `renderer.go`: `Font.BitmapHook` can hand out another PNG
  for a bitmap glyph. The 3D emoji style (`internal/ui/emojistyle.go`) shows
  its downloaded pictures in place of the 2D font's this way.
- `fontscan/anywhere.go`, `fontmap.go`: a character that no font of the query's
  families (or close to them) has is looked for in every font there is before
  it's drawn as a box. Upstream looks in the fonts of its script, which it
  isn't told (Gio doesn't call `SetScript`): on Linux Thai, mathematical
  letters (𝗯𝗼𝗹𝗱, 𝓼𝓬𝓻𝓲𝓹𝓽) and many symbols were boxes with Noto installed.
  Private use runes still are: icon fonts cost up to 37 MB to open.

To move to another go-text version (Gio decides which one it needs), change
`go.mod`, run `apply.sh`, fix any rejected hunks in `third_party/typesetting`,
and regenerate the patch from a clean copy of the new version:

```sh
cd "$(mktemp -d)" && cp -R "$(go env GOMODCACHE)/github.com/go-text/typesetting@<version>" ts &&
    chmod -R u+w ts && cd ts && git init -q && git add -A && git commit -qm upstream &&
    cp -R <repo>/third_party/typesetting/. . && git add -A &&
    git diff --cached > <repo>/patches/typesetting.patch
```

Gio's patch moves the same way: `gioui.org@<version>` into `third_party/gio`
and `patches/gio.patch`.

What `meowcaller.patch` does (marked `WazzapClients patch`):

- `signaling/stanza.go`, `signaling/group.go`, `engine_group_api.go`: the
  offer that starts a group call carries the capability blob WhatsApp Web
  sends there (`0105f709e0bb53`, from meowcaller's own capture; `…fa53` with
  video, which no capture shows). With meowcaller's `…bb13` the server
  refused the offer with error 427 on the caller's own entry, and nobody was
  rung. One-to-one calls keep `…13`, which works.
- `engine.go`: a refused group offer (an error `<ack>` from `<call-id>@call`,
  without an `<error>` child) ends the call. It was dropped, and the call
  went on "calling" until hung up.
