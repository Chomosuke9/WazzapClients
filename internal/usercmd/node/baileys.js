// Baileys: what require("baileys") gives, and what its sock.sendMessage
// takes besides what the app sends itself (sock.go's sendMessage). Written
// for this app from Baileys' documentation; none of its code is here.
(function ($) {
  "use strict";
  const { native, sock: base, global, define, Buffer, bytesOf, wrap, EventEmitter, wait, crypto, Readable, full } = $;
  const now = () => Math.floor(Date.now() / 1000);
  const isJid = (s) => typeof s === "string" && /@(s\.whatsapp\.net|lid|g\.us|newsletter|broadcast|c\.us|bot)$/.test(s);
  const warned = new Set();
  const warnOnce = (s) => { if (!warned.has(s)) { warned.add(s); console.warn(s); } };

  class Boom extends Error {
    constructor(m, o = {}) {
      super(m?.message ?? m);
      this.isBoom = true;
      this.isServer = (o.statusCode ?? 500) >= 500;
      this.data = o.data ?? m?.data ?? null;
      this.output = m?.output ?? { statusCode: o.statusCode ?? 500, payload: { statusCode: o.statusCode ?? 500, message: this.message }, headers: {} };
    }
    static isBoom(e) { return !!e?.isBoom; }
    static boomify(e, o) { return e?.isBoom ? e : new Boom(e, o); }
  }
  for (const [name, statusCode] of Object.entries({ badRequest: 400, unauthorized: 401, forbidden: 403, notFound: 404, conflict: 409, internal: 500, badImplementation: 500 })) Boom[name] = (m, data) => new Boom(m, { statusCode, data });
  define("@hapi/boom", Object.assign({ Boom, isBoom: Boom.isBoom, boomify: Boom.boomify, default: Boom }, Object.fromEntries(Object.getOwnPropertyNames(Boom).filter((k) => typeof Boom[k] === "function" && k !== "prototype").map((k) => [k, Boom[k]]))));
  const pino = () => {
    const l = { level: "silent", bindings: () => ({}), isLevelEnabled: () => false, flush() {} };
    l.child = () => l;
    for (const k of ["trace", "debug", "info", "silent"]) l[k] = () => {};
    for (const k of ["warn", "error", "fatal"]) l[k] = (...a) => console.error(...a);
    return l;
  };
  Object.assign(pino, { default: pino, pino, destination: () => ({}), transport: () => ({}), multistream: () => ({}), stdTimeFunctions: {}, levels: { values: {}, labels: {} } });
  define("pino", pino);
  define("pino-pretty", Object.assign(() => ({}), { default: () => ({}) }));

  // proto, from the app's own protobufs, so every type and enum is there.
  const types = new Map();
  const b64 = (_, v) => (ArrayBuffer.isView(v) ? wrap(bytesOf(v)).toString("base64") : v && v.type === "Buffer" ? Buffer.from(v).toString("base64") : typeof v === "bigint" ? String(v) : v);
  const typeOf = (path) => {
    if (types.has(path)) return types.get(path);
    let t;
    const kind = native.protoKind(path);
    if (kind === "enum") t = native.protoEnum(path);
    else if (kind === "message") {
      const T = function (o) { Object.assign(this, o); };
      const fns = {
        create: (o = {}) => o, fromObject: (o = {}) => o, toObject: (o) => o, verify: () => null,
        encode: (o) => ({ finish: () => wrap(native.protoEncode(path, JSON.stringify(o, b64))) }), encodeDelimited: (o) => fns.encode(o),
        decode: (b) => native.protoDecode(path, bytesOf(b)),
      };
      t = new Proxy(T, { get: (_, k) => (typeof k !== "string" || k === "prototype" || k === "name" ? T[k] : fns[k] ?? typeOf(path + "." + k)) });
    }
    types.set(path, t);
    return t;
  };
  const proto = new Proxy({}, { get: (_, k) => (typeof k === "string" ? typeOf(k) : undefined), has: (_, k) => typeof k === "string" && !!typeOf(k) });

  // JIDs.
  const jidDecode = (jid) => {
    if (typeof jid !== "string" || !jid.includes("@")) return undefined;
    const i = jid.indexOf("@"), server = jid.slice(i + 1), [who, device] = jid.slice(0, i).split(":"), [user, agent] = who.split("_");
    return { server, user, domainType: server === "lid" ? 1 : agent ? +agent : 0, device: device ? +device : undefined };
  };
  const jidEncode = (user, server, device) => (user ?? "") + (device ? ":" + device : "") + "@" + server;
  const jidNormalizedUser = (jid) => { const d = jidDecode(jid); return d ? jidEncode(d.user, d.server === "c.us" ? "s.whatsapp.net" : d.server) : ""; };
  const ends = (s) => (j) => !!(typeof j === "string" && j.endsWith(s));

  // Messages.
  const wrappers = ["audioStickerMessage", "ephemeralMessage", "viewOnceMessage", "viewOnceMessageV2", "viewOnceMessageV2Extension", "documentWithCaptionMessage", "editedMessage", "groupMentionedMessage", "botInvokeMessage", "lottieStickerMessage", "associatedChildMessage", "groupStatusMessage", "groupStatusMessageV2"];
  const normalize = (m) => {
    for (let i = 0; i < 5 && m; i++) {
      const k = wrappers.find((x) => m[x]?.message);
      if (!k) break;
      m = m[k].message;
    }
    return m ?? undefined;
  };
  const getContentType = (m) => m && Object.keys(m).find((k) => (k === "conversation" || k.includes("Message")) && k !== "senderKeyDistributionMessage" && k !== "messageContextInfo" && m[k] !== undefined && m[k] !== null);
  const extract = (m) => {
    m = normalize(m);
    const from = m?.buttonsMessage ?? m?.templateMessage?.hydratedFourRowTemplate ?? m?.templateMessage?.hydratedTemplate;
    if (!from) return m;
    const k = ["imageMessage", "documentMessage", "videoMessage", "locationMessage"].find((x) => from[x]);
    return k ? { [k]: from[k] } : { conversation: from.contentText ?? from.hydratedContentText ?? "" };
  };
  const partOf = (m) => { const c = normalize(m), k = getContentType(c); return k ? [c, k] : [c, undefined]; };
  // context gives a message's contextInfo, made when it has none: a plain
  // text has no place for one.
  const context = (m) => {
    const [c, k] = partOf(m);
    if (!k) return {};
    if (k === "conversation") { c.extendedTextMessage = { text: c.conversation }; delete c.conversation; return (c.extendedTextMessage.contextInfo = {}); }
    return (c[k].contextInfo ??= {});
  };
  const newID = () => "3EB0" + crypto.randomBytes(9).toString("hex").toUpperCase();
  const me = () => base.user?.lid ?? base.user?.id;
  const quote = (message, q) => {
    let said = normalize(q.message) ?? { conversation: q.text ?? "" };
    const k = getContentType(said);
    if (k && k !== "conversation" && said[k]?.contextInfo) said = { ...said, [k]: { ...said[k], contextInfo: undefined } };
    const from = q.key?.fromMe ? me() : q.participant ?? q.key?.participant ?? q.key?.remoteJid;
    Object.assign(context(message), { stanzaId: q.key?.id ?? newID(), participant: from && jidNormalizedUser(from), quotedMessage: said }, q.key?.remoteJid === "status@broadcast" && { remoteJid: "status@broadcast" });
    return message;
  };

  // Files: what Baileys calls a WAMediaUpload, read whole.
  const bytesFrom = async (src) => {
    if (src == null) throw new Error("give a Buffer, or { url: a path or an address }");
    if (typeof src !== "string" && !ArrayBuffer.isView(src) && !(src instanceof ArrayBuffer) && native.isFile(src)) return wrap(await native.readPicked(src));
    if (src.stream ?? (typeof src.pipe === "function" && src)) return $.collect(src.stream ?? src);
    if (ArrayBuffer.isView(src) || src instanceof ArrayBuffer || Array.isArray(src) || src.type === "Buffer") return wrap(bytesOf(src));
    const at = String(src.url?.href ?? src.url ?? src);
    const data = /^data:[^,]*?(;base64)?,([\s\S]*)$/.exec(at);
    if (data) return data[1] ? Buffer.from(data[2], "base64") : Buffer.from(decodeURIComponent(data[2]));
    if (!full) throw new Error("a command opens no files or addresses: give bytes, or a file from sock.pickFile()");
    if (/^https?:|^file:/i.test(at)) {
      const r = await $.request(at, "GET", [], null);
      if (r.status >= 400) throw new Error(at + " answered " + r.status + " " + r.statusText);
      return wrap(r.body);
    }
    return $.fs.readFileSync(at);
  };
  const mimes = { image: "image/jpeg", video: "video/mp4", ptv: "video/mp4", audio: "audio/mp4", document: "application/octet-stream", sticker: "image/webp" };
  const kinds = Object.keys(mimes);
  const isChannel = ends("@newsletter"), isGroup = ends("@g.us"), handles = new Map(); // by the file's directPath
  const bad = (m) => new Boom(m, { statusCode: 400 });
  const prepareWAMessageMedia = async (c, o = {}) => {
    const kind = kinds.find((k) => c[k]);
    if (!kind) throw new Boom("Invalid media type", { statusCode: 400 });
    let bytes = await bytesFrom(c[kind]);
    if (kind === "sticker") bytes = wrap(await native.sticker(bytes));
    const as = kind === "audio" && c.ptt ? "ptt" : kind === "video" && c.ptv ? "ptv" : kind;
    // A channel's files aren't encrypted, and its post names the upload.
    const { detected, handle, ...up } = await base.uploadMedia(as, bytes, isChannel(o.jid));
    if (handle) handles.set(up.directPath, handle);
    const rest = {};
    for (const k of ["caption", "fileName", "title", "jpegThumbnail", "width", "height", "seconds", "ptt", "waveform", "gifPlayback", "gifAttribution", "backgroundArgb", "isAnimated", "isAvatar", "pageCount", "annotations", "contextInfo", "viewOnce", "isLottie"]) if (c[k] !== undefined && c[k] !== null) rest[k] = c[k];
    if (typeof rest.jpegThumbnail === "string") rest.jpegThumbnail = Buffer.from(rest.jpegThumbnail, "base64");
    if (kind === "document") { rest.fileName ??= "file"; rest.title ??= rest.fileName; }
    if (kind === "audio" && c.ptt) { up.waveform ??= new Uint8Array(64).fill(30); if (o.backgroundColor) rest.backgroundArgb ??= argb(o.backgroundColor); }
    if (up.contextInfo && rest.contextInfo) rest.contextInfo = { ...up.contextInfo, ...rest.contextInfo };
    const known = kind === "document" ? undefined : detected;
    const part = { ...up, ...rest, mimetype: c.mimetype ?? known ?? mimes[kind] };
    return { [as === "ptv" ? "ptvMessage" : kind + "Message"]: part };
  };
  const mediaKind = (part, type) => type ?? (part.ptt ? "ptt" : /^image\/webp/.test(part.mimetype) ? "sticker" : /^(image|video|audio)/.exec(part.mimetype)?.[1] ?? "document");
  const readPart = async (part, type) => wrap(await base.downloadPart(mediaKind(part, type?.replace(/Message$/, "")), part));
  const downloadContentFromMessage = async (part, type) => Readable.from([await readPart(part, type)]);
  const downloadMediaMessage = async (m, type = "buffer") => {
    let b;
    const [c, k] = partOf(extract(m.message ?? m)), part = c?.[k];
    try {
      if (!m.key?.id) throw null;
      b = await base.downloadMedia(m);
    } catch (e) {
      if (!part?.directPath && !part?.url) throw e ?? new Boom("the message has no file", { statusCode: 400 });
      b = await readPart(part, k);
    }
    return type === "stream" ? Readable.from([b]) : b;
  };

  // Buttons and lists: Baileys' own, and those its forks have had, all as
  // the native flow buttons that WhatsApp shows today.
  const params = (name, p) => ({ name, buttonParamsJson: JSON.stringify(p) });
  const button = (b) => {
    if (typeof b === "string") return params("quick_reply", { display_text: b, id: b });
    if (b.name) return { name: b.name, buttonParamsJson: typeof b.buttonParamsJson === "string" ? b.buttonParamsJson : JSON.stringify(b.buttonParamsJson ?? b.params ?? {}) };
    if (b.nativeFlowInfo) return { name: b.nativeFlowInfo.name, buttonParamsJson: b.nativeFlowInfo.paramsJson };
    const t = b.quickReplyButton ?? b.urlButton ?? b.callButton ?? b;
    const text = t.text ?? t.displayText ?? t.buttonText?.displayText ?? t.buttonText ?? t.title ?? "", id = t.id ?? t.buttonId ?? text;
    if (b.sections) return params("single_select", { title: text, sections: b.sections });
    if (t.url) return params("cta_url", { display_text: text, url: t.url, merchant_url: t.merchantUrl ?? t.url });
    if (t.phoneNumber ?? t.phone) return params("cta_call", { display_text: text, phone_number: t.phoneNumber ?? t.phone });
    if (t.code ?? t.copyCode ?? t.copy) return params("cta_copy", { display_text: text, id, copy_code: String(t.code ?? t.copyCode ?? t.copy) });
    if (b.type === "send_location") return params("send_location", { display_text: text });
    return params("quick_reply", { display_text: text, id });
  };
  // everyDevice are the messages that go the same to phones and computers,
  // rather than each in the form it shows (nativeFlow.copyButtonFormat).
  const everyDevice = new WeakSet();
  const copyFormat = (c, m) => {
    const x = c.interactive ?? c.replyButtons ?? c, how = x.nativeFlow?.copyButtonFormat ?? x.copyButtonFormat ?? "auto", flow = m.interactiveMessage?.nativeFlowMessage;
    if (how === "auto" || !flow) return m;
    if (!["interactive", "offer", "wrapped"].includes(how)) throw bad("copyButtonFormat is auto, interactive, offer or wrapped");
    if (how === "wrapped") return { documentWithCaptionMessage: { message: m } };
    const i = flow.buttons.findIndex((b) => b.name === "cta_copy");
    if (how === "offer" && i >= 0) {
      const p = JSON.parse(flow.buttons[i].buttonParamsJson), extra = JSON.parse(flow.messageParamsJson);
      extra.limited_time_offer ??= { text: p.display_text || "Copy code", copy_code: p.copy_code };
      flow.buttons.splice(i, 1);
      flow.messageParamsJson = JSON.stringify(extra);
    }
    everyDevice.add(m);
    return m;
  };
  const textOf = (x) => (x && typeof x === "object" ? x.text ?? "" : x ?? "");
  const interactive = async (c, o) => {
    const h = typeof c.header === "object" && c.header ? c.header : { title: c.header };
    const kind = ["image", "video", "document"].find((k) => c[k] ?? h[k]);
    const m = { header: { title: h.title ?? c.title ?? "", subtitle: h.subtitle ?? c.subtitle ?? "", hasMediaAttachment: false }, body: { text: textOf(c.body ?? c.text ?? c.caption ?? c.contentText) } };
    if (kind) { m.header.hasMediaAttachment = true; Object.assign(m.header, await prepareWAMessageMedia({ [kind]: c[kind] ?? h[kind], mimetype: c.mimetype ?? h.mimetype, fileName: c.fileName ?? h.fileName, jpegThumbnail: c.jpegThumbnail ?? h.jpegThumbnail }, o)); }
    const l = c.location ?? h.location;
    if (l && typeof l === "object") { m.header.hasMediaAttachment = true; m.header.locationMessage = l; }
    if (c.footer ?? c.footerText) m.footer = { text: textOf(c.footer ?? c.footerText) };
    const cards = c.carousel?.cards ?? c.cards;
    if (cards) { m.carouselMessage = { cards: await Promise.all(cards.map((x) => interactive(x, o))), messageVersion: 1 }; return m; }
    const flow = c.nativeFlow && !Array.isArray(c.nativeFlow) ? c.nativeFlow : {};
    const list = flow.buttons ?? c.interactiveButtons ?? (Array.isArray(c.nativeFlow) ? c.nativeFlow : undefined) ?? c.buttons ?? c.templateButtons ?? [];
    const extra = flow.messageParamsJson ? JSON.parse(flow.messageParamsJson) : {};
    const offer = flow.limitedTimeOffer ?? c.limitedTimeOffer;
    if (offer) extra.limited_time_offer = { text: offer.text, url: offer.url, copy_code: offer.copyCode, expiration_time: offer.expirationTime && +new Date(offer.expirationTime) };
    m.nativeFlowMessage = { buttons: list.map(button), messageParamsJson: JSON.stringify(extra), messageVersion: 1 };
    return m;
  };
  const listOf = (l) => ({
    title: textOf(l.title), description: textOf(l.body ?? l.text ?? l.description), buttonText: l.buttonText ?? "Menu", footerText: textOf(l.footer ?? l.footerText), listType: 1,
    sections: l.sections.map((s) => ({ title: s.title ?? "", rows: s.rows.map((r) => ({ title: r.title, description: r.description ?? "", rowId: String(r.id ?? r.rowId ?? r.title) })) })),
  });
  // An answer of Meta AI's kind, as its clients draw it: text, code, a table.
  const richResponse = (r) => {
    const submessages = [], sections = [];
    const add = (typename, p) => sections.push({ view_model: { __typename: "GenAISingleLayoutViewModel", primitive: { __typename: typename, ...p } } });
    for (const x of Array.isArray(r) ? r : [r]) {
      if (x.text) { submessages.push({ messageType: 2, messageText: x.text }); add("GenAIMarkdownTextUXPrimitive", { text: x.text }); }
      if (x.code) {
        const parts = Array.isArray(x.code) ? x.code : [{ highlightType: 0, codeContent: String(x.code) }];
        submessages.push({ messageType: 5, codeMetadata: { codeLanguage: x.language ?? "", codeBlocks: parts } });
        add("GenAICodeUXPrimitive", { language: x.language ?? "", code_blocks: parts.map((p) => ({ content: p.codeContent, type: "DEFAULT" })) });
      }
      if (x.table) {
        const rows = x.table.map((items, i) => ({ items: items.map(String), isHeading: i === 0 }));
        submessages.push({ messageType: 4, tableMetadata: { title: x.title ?? "", rows } });
        add("GenATableUXPrimitive", { rows: rows.map((y) => ({ cells: y.items, is_header: y.isHeading })) });
      }
    }
    const data = Buffer.from(JSON.stringify({ response_id: crypto.randomUUID(), sections })).toString("base64");
    return { richResponseMessage: { messageType: 1, submessages, unifiedResponse: { data } } };
  };
  const secret = () => wrap(native.random(32));
  const argb = (c) => (typeof c === "number" ? c >>> 0 : (0xff000000 | parseInt(String(c).replace("#", "").slice(-6), 16)) >>> 0);
  const seconds = (d) => (d instanceof Date ? Math.floor(+d / 1000) : typeof d === "string" ? Math.floor(+new Date(d) / 1000) : d > 1e11 ? Math.floor(d / 1000) : d);
  const parentKey = (p) => p.key ?? p;
  // sealed encrypts a message of type for the one key names, with its
  // secret: [the key to name it with, what's encrypted].
  const sealed = async (use, k, type, v, given) => {
    const { key, ...enc } = await native.encryptFor(use, k, native.protoEncode(type, JSON.stringify(v, b64)), given && bytesOf(given));
    return [key, enc];
  };
  const eventOf = async (e) => {
    const body = { name: e.name, description: e.description, startTime: seconds(e.startDate ?? e.startTime), extraGuestsAllowed: !!e.extraGuestsAllowed, isCanceled: !!(e.isCancelled ?? e.isCanceled) };
    if (e.endDate ?? e.endTime) body.endTime = seconds(e.endDate ?? e.endTime);
    if (e.location) body.location = e.location;
    if (e.reminderOffsetSec) Object.assign(body, { hasReminder: true, reminderOffsetSec: e.reminderOffsetSec });
    if (e.call) body.joinLink = "https://call.whatsapp.com/" + (e.call === "video" ? "video/" : "voice/") + await base.createCallLink(e.call);
    else if (e.joinLink) body.joinLink = e.joinLink;
    return body;
  };
  const answers = { going: 1, notGoing: 2, maybe: 3 };
  // A chat's theme for everyone in it: its colors, wallpaper, or both.
  const themeOf = async (t) => {
    const s = { settingTimestampMs: Date.now() };
    if (t === false || t === null) return { ...s, clearTheme: true };
    if (t.colorScheme) s.colorSchemeId = t.colorScheme;
    const w = t.wallpaper;
    if (!w && !t.colorScheme) throw bad("chatTheme needs a colorScheme or a wallpaper");
    const color = (v, clear) => {
      const h = /^#([0-9a-f]{6})([0-9a-f]{2})?$/i.exec(v);
      if (!h || h[2] && !clear) throw bad(v + " isn't a color, as #RRGGBB");
      return parseInt((h[2] ?? "ff") + h[1], 16);
    };
    const both = (v, clear) => [color(v.light ?? v.dark ?? v, clear), color(v.dark ?? v.light ?? v, clear)];
    if (w?.dim !== undefined && !(w.dim >= 0 && w.dim <= 1)) throw bad("dim is from 0 to 1");
    const dim = w?.dim === undefined ? {} : { dimLevel: w.dim };
    switch (w?.type) {
      case undefined: if (w) throw bad("a wallpaper needs a type"); break;
      case "default": s.defaultWallpaper = { isDoodleEnabled: w.doodle ?? true }; break;
      case "solid": {
        const [backgroundLightArgb, backgroundDarkArgb] = both(w.color);
        s.solidColor = { backgroundLightArgb, backgroundDarkArgb, isDoodleEnabled: w.doodle ?? true };
        if (w.doodleColor) [s.solidColor.doodleLightArgb, s.solidColor.doodleDarkArgb] = both(w.doodleColor, true);
        break;
      }
      case "stock": s.stockImage = { stockImageId: w.id, ...dim }; break;
      case "animated": s.animatedWallpaper = { animatedWallpaperId: w.id, ...dim }; break;
      case "custom": {
        const { directPath, mediaKey, fileEncSha256, fileSha256 } = await base.uploadMedia("chat-wallpaper-image", await bytesFrom(w.image));
        s.customImage = { directPath, mediaKey, fileEncSha256, fileSha256, ...dim };
        break;
      }
      default: throw bad("a wallpaper's type is default, solid, stock, animated or custom");
    }
    return s;
  };
  const packOf = async (p) => {
    const webp = async (s) => ({ data: wrap(await native.sticker(await bytesFrom(s.data ?? s))), emojis: s.emojis ?? [], accessibilityLabel: s.accessibilityLabel ?? "" });
    if (!Array.isArray(p.stickers) || !p.stickers.length || p.stickers.length > 60) throw bad("a sticker pack has 1 to 60 stickers");
    return native.stickerPack({ name: p.name, publisher: p.publisher, description: p.description, packId: p.packId, cover: await bytesFrom(p.cover ?? p.stickers[0].data), stickers: await Promise.all(p.stickers.map(webp)) });
  };

  const forwarded = (m, force) => {
    const from = structuredClone(normalize(m.message));
    if (!from) throw new Boom("no content in message", { statusCode: 400 });
    const score = (partOf(from)[0]?.[getContentType(from)]?.contextInfo?.forwardingScore ?? 0) + (m.key?.fromMe && !force ? 0 : 1);
    const c = context(from);
    for (const k of Object.keys(c)) delete c[k];
    if (score > 0) Object.assign(c, { forwardingScore: score, isForwarded: true });
    delete from.messageContextInfo;
    return from;
  };

  // contentOf is generateWAMessageContent: sendMessage's content as the
  // message it makes.
  const contentOf = async (c, o = {}) => {
    let m, plain = false; // plain takes no context or wrapping
    const kind = kinds.find((k) => c[k]);
    if (c.edit) { const { edit, ...rest } = c; return { protocolMessage: { key: parentKey(edit), type: 14, editedMessage: await contentOf(rest, o), timestampMs: Date.now() } }; }
    if (c.interactive) m = { interactiveMessage: await interactive(c.interactive, o) };
    else if (c.replyButtons) m = { interactiveMessage: await interactive(c.replyButtons, o) };
    else if (c.list) m = { listMessage: listOf(c.list) };
    else if (c.sections && !c.interactiveButtons && !c.buttons) m = { listMessage: listOf(c) };
    else if (c.interactiveButtons || c.nativeFlow || c.cards || c.carousel || c.buttons || c.templateButtons) m = { interactiveMessage: await interactive(c, o) };
    else if (c.interactiveMessage) m = { interactiveMessage: c.interactiveMessage.body ? c.interactiveMessage : await interactive(c.interactiveMessage, o) };
    else if (c.richResponse) m = richResponse(c.richResponse);
    else if (c.delete) return { protocolMessage: { key: parentKey(c.delete), type: 0 } };
    else if (c.react) return { reactionMessage: { ...c.react, key: parentKey(c.react.key), text: c.react.text ?? "", senderTimestampMs: Date.now() } };
    else if (c.forward) m = forwarded(c.forward, c.force);
    else if (c.contacts) {
      const l = (Array.isArray(c.contacts) ? c.contacts : c.contacts.contacts).map((x) => ({ displayName: x.displayName ?? c.contacts.displayName ?? /^FN:(.*)$/m.exec(x.vcard)?.[1]?.trim(), vcard: x.vcard }));
      m = l.length === 1 ? { contactMessage: l[0] } : { contactsArrayMessage: { displayName: c.contacts.displayName ?? l.length + " contacts", contacts: l } };
    } else if (c.location) m = c.live || c.location.live ? { liveLocationMessage: c.location } : { locationMessage: c.location };
    else if (c.pin) { const p = c.pin.key ? { ...c, ...c.pin } : c; return { pinInChatMessage: { key: parentKey(c.pin.key ?? c.pin), type: p.type ?? 1, senderTimestampMs: Date.now() }, messageContextInfo: { messageAddOnDurationInSecs: (p.type ?? 1) === 1 ? p.time ?? 86400 : 0 } }; } else if (c.keep ?? c.unkeep) return { keepInChatMessage: { key: parentKey(c.keep ?? c.unkeep), keepType: c.keep ? 1 : 2, timestampMs: Date.now() } };
    else if (c.poll) {
      const p = c.poll, body = { name: p.name, selectableOptionsCount: p.selectableCount ?? (p.correctAnswer ? 1 : 0), options: p.values.map((optionName) => ({ optionName })) };
      if (p.contentType === "IMAGE") {
        if (p.optionImageHashes?.length !== p.values.length) throw bad("a poll of images needs optionImageHashes: the SHA-256 of each option's image");
        body.pollContentType = "IMAGE";
        p.optionImageHashes.forEach((h, i) => { body.options[i].optionHash = Buffer.from(h).toString("base64"); });
      }
      if (p.correctAnswer) { if (!p.values.includes(p.correctAnswer)) throw new Boom("the correct answer isn't one of the options", { statusCode: 400 }); Object.assign(body, { pollType: 1, correctAnswer: { optionName: p.correctAnswer } }); }
      if (p.endDate) body.endTime = seconds(p.endDate);
      if (p.allowAddOption) body.allowAddOption = true;
      if (p.hideParticipantName) body.hideParticipantName = true;
      m = { [p.toAnnouncementGroup ? "pollCreationMessageV2" : p.allowAddOption || p.hideParticipantName ? "pollCreationMessageV6" : body.selectableOptionsCount === 1 ? "pollCreationMessageV3" : "pollCreationMessage"]: body, messageContextInfo: { messageSecret: p.messageSecret ?? secret() } };
    } else if (c.event) {
      m = { eventMessage: await eventOf(c.event), messageContextInfo: { messageSecret: c.event.messageSecret ?? secret() } };
    } else if (c.eventResponse) {
      const e = c.eventResponse, key = parentKey(e.key), response = answers[e.response] ?? e.response;
      if (![1, 2, 3].includes(response)) throw bad("an event's response is going, notGoing or maybe");
      const [eventCreationMessageKey, enc] = await sealed("Event Response", key, "Message.EventResponseMessage", { response, timestampMs: Date.now(), extraGuestCount: e.extraGuestCount ?? 0 }, e.messageSecret);
      return { encEventResponseMessage: { eventCreationMessageKey, ...enc } };
    } else if (c.eventEdit) {
      const e = c.eventEdit, key = parentKey(e.key);
      const [targetMessageKey, enc] = await sealed("Event Edit", key, "Message", { eventMessage: await eventOf(e) }, e.messageSecret);
      return { secretEncryptedMessage: { targetMessageKey, ...enc, secretEncType: 1 } };
    } else if (c.pollVote) {
      const v = c.pollVote, key = parentKey(v.key), selectedOptions = v.selectedOptions.map((x) => (typeof x === "string" ? sha256(Buffer.from(x)) : x));
      const [pollCreationMessageKey, vote] = await sealed("Poll Vote", key, "Message.PollVoteMessage", { selectedOptions }, v.messageSecret);
      return { pollUpdateMessage: { pollCreationMessageKey, vote, senderTimestampMs: Date.now() } };
    } else if (c.chatTheme !== undefined) return { protocolMessage: { type: 34, chatThemeSetting: await themeOf(c.chatTheme) } };
    else if (c.stickerPack) { m = { stickerPackMessage: { ...await packOf(c.stickerPack), ...(c.caption && { caption: c.caption }) } }; } else if (c.album) m = { albumMessage: { expectedImageCount: c.album.expectedImageCount ?? 0, expectedVideoCount: c.album.expectedVideoCount ?? 0 } };
    else if (c.groupInvite) { const g = c.groupInvite; m = { groupInviteMessage: { groupJid: g.jid, groupName: g.subject, inviteCode: g.inviteCode, inviteExpiration: g.inviteExpiration, caption: g.text ?? "" } }; } else if (c.product) {
      const image = c.product.productImage && (await prepareWAMessageMedia({ image: c.product.productImage })).imageMessage;
      m = { productMessage: { product: { ...c.product, productImage: image }, businessOwnerJid: c.businessOwnerJid ?? base.user?.id, body: c.body, footer: c.footer } };
    } else if (c.buttonReply) {
      const b = c.buttonReply;
      m = c.type === "plain" ? { buttonsResponseMessage: { selectedButtonId: b.id, selectedDisplayText: b.displayText, type: 1 } }
        : { templateButtonReplyMessage: { selectedId: b.id, selectedDisplayText: b.displayText, selectedIndex: b.index ?? 0, ...(b.carouselCardIndex !== undefined && { selectedCarouselCardIndex: b.carouselCardIndex }) } };
    } else if (c.listReply) m = { listResponseMessage: { listType: 1, ...c.listReply } };
    else if (c.nativeFlowResponse) { const r = c.nativeFlowResponse; m = { interactiveResponseMessage: { body: { text: r.body ?? "", format: 0 }, nativeFlowResponseMessage: { name: r.name, paramsJson: typeof r.params === "string" ? r.params : JSON.stringify(r.params ?? {}), version: r.version ?? 3 } } }; } else if (c.requestPhoneNumber) { m = { requestPhoneNumberMessage: {} }; } else if (c.sharePhoneNumber) return { protocolMessage: { type: 11 } };
    else if (c.requestLocation === true && !c.text) m = { requestLocationMessage: {} };
    else if (c.requestLocation) m = { interactiveMessage: { body: { text: c.text ?? String(c.requestLocation) }, nativeFlowMessage: { buttons: [{ name: "send_location", buttonParamsJson: "{}" }], messageVersion: 1 } } };
    else if (c.disappearingMessagesInChat !== undefined) { const t = c.disappearingMessagesInChat; return { ephemeralMessage: { message: { protocolMessage: { type: 3, ephemeralExpiration: t === true ? 604800 : +t || 0 } } } }; } else if (c.limitSharing !== undefined) return { protocolMessage: { type: 27, limitSharing: { sharingLimited: !!c.limitSharing, trigger: 1, limitSharingSettingTimestamp: Date.now(), initiatedByMe: true } } };
    else if (kind) {
      m = await prepareWAMessageMedia(c, o);
      if (kind === "sticker" && c.sound) {
        const sound = await bytesFrom(c.sound);
        if (sound.toString("latin1", 0, 4) !== "OggS" || sound.length > 1 << 20) throw bad("a sticker's sound is Opus in OGG, at most 1 MB");
        m.stickerMessage.audio = (await prepareWAMessageMedia({ audio: sound, ptt: true, mimetype: "audio/ogg; codecs=opus" })).audioMessage;
        delete m.stickerMessage.audio.ptt;
        m = { audioStickerMessage: { message: m } };
      }
    } else if (c.text !== undefined) {
      const e = { text: String(c.text) }, l = c.linkPreview;
      if (l) Object.assign(e, { matchedText: l["matched-text"] ?? l.matchedText, title: l.title, description: l.description, jpegThumbnail: l.jpegThumbnail, previewType: 0 });
      if (o.backgroundColor) Object.assign(e, { backgroundArgb: argb(o.backgroundColor), textArgb: 0xffffffff });
      if (o.font !== undefined) e.font = o.font;
      m = { extendedTextMessage: e };
    } else {
      // A message as it is: { extendedTextMessage: … }.
      if (!getContentType(c)) throw new Boom("Invalid media type", { statusCode: 400 });
      ({ ...m } = c);
      plain = true;
    }
    if (plain) return m;
    m = copyFormat(c, m);
    const more = { ...c.contextInfo };
    if (c.mentions?.length) more.mentionedJid = c.mentions.map((x) => x.id ?? x);
    if (c.mentionAll) more.nonJidMentions = 1;
    if (c.externalAdReply) more.externalAdReply = c.externalAdReply;
    if (Object.keys(more).length) Object.assign(context(m), more);
    if (c.association) {
      const k = c.association.type === "HD" ? (kind === "video" ? "HD_VIDEO_DUAL_UPLOAD" : "HD_IMAGE_DUAL_UPLOAD") : c.association.type;
      m.messageContextInfo = { ...m.messageContextInfo, messageAssociation: { associationType: proto.MessageAssociation.AssociationType[k] ?? k, parentMessageKey: parentKey(c.association.parent) } };
    } else if (c.albumParentKey) m.messageContextInfo = { ...m.messageContextInfo, messageAssociation: { associationType: 1, parentMessageKey: c.albumParentKey } };
    if (c.viewOnce && (kind || c.text !== undefined) && !m.interactiveMessage && !m.listMessage) {
      const [x, k] = partOf(m);
      if (x[k] && typeof x[k] === "object") x[k].viewOnce = true;
      m = { viewOnceMessage: { message: m } };
    }
    return m;
  };

  // What the server refuses or an app shows nothing of, as they take it.
  const mend = (m) => {
    const c = normalize(m), old = c?.buttonsMessage;
    if (old) {
      const media = ["imageMessage", "videoMessage", "documentMessage", "locationMessage"].find((k) => old[k]);
      c.interactiveMessage = { header: { title: old.text ?? "", hasMediaAttachment: !!media, ...(media && { [media]: old[media] }) }, body: { text: old.contentText ?? "" }, footer: old.footerText ? { text: old.footerText } : undefined, contextInfo: old.contextInfo, nativeFlowMessage: { buttons: (old.buttons ?? []).map(button), messageParamsJson: "{}", messageVersion: 1 } };
      delete c.buttonsMessage;
    }
    const flow = c?.interactiveMessage;
    if (flow?.nativeFlowMessage) flow.nativeFlowMessage.messageVersion ??= 1;
    if (flow?.carouselMessage) { flow.carouselMessage.messageVersion ??= 1; for (const x of flow.carouselMessage.cards ?? []) if (x.nativeFlowMessage) x.nativeFlowMessage.messageVersion ??= 1; }
    return m;
  };

  const { sendMessage: simple, relayMessage: relay } = base;
  const meta = (attrs, content) => ({ tag: "meta", attrs, content });
  const more = (o, ...nodes) => ({ ...o, additionalNodes: [...(o?.additionalNodes ?? []), ...nodes] });
  const stored = (q) => { const k = q?.key ?? q; return !!(k?.id && k.remoteJid && k.remoteJid !== "status@broadcast"); };
  const notStored = (e) => /isn't stored here/.test(e?.message);
  // relayed sends a message made here, as a reply when o.quoted is one: the
  // app quotes what it has, and what a script made up goes in as it is.
  const relayed = async (jid, m, o = {}) => {
    m = mend(m);
    const opts = {};
    for (const k of ["messageId", "additionalNodes", "additionalAttributes", "statusJidList"]) if (o[k] !== undefined && o[k] !== null) opts[k] = o[k];
    if (everyDevice.has(m)) opts.sameForAll = true;
    if (isChannel(jid)) { const [c, k] = partOf(m), h = handles.get(c?.[k]?.directPath); if (h) opts.mediaHandle = h; }
    if (o.ephemeralExpiration) opts.ephemeralExpiration = +o.ephemeralExpiration;
    const sent = (r) => Object.assign(r, { message: m, messageTimestamp: now(), status: 1 });
    if (o.quoted && stored(o.quoted) && !o.asIs) {
      try { return sent(await relay(jid, m, { ...opts, quoted: o.quoted })); } catch (e) { if (!notStored(e)) throw e; }
    }
    if (o.quoted) quote(m, o.quoted);
    return sent(await relay(jid, m, opts));
  };
  // inGroupStatus is a message as a group's status has it, and what's done
  // to one: a reaction goes as it is.
  const inGroupStatus = (m, o) => {
    if (m.reactionMessage) return [m, more(o, meta({ is_group_status: "true", content_type: "add_on" }))];
    const w = m.groupStatusMessageV2 ? m : { groupStatusMessageV2: { message: m } };
    return m.protocolMessage ? [w, more(o, meta({ is_group_status: "true", origin: "group_status" }))] : [w, o]; // the app marks a new one
  };
  const statusMention = (key, to) => ({ [isGroup(to) ? "groupStatusMentionMessage" : "statusMentionMessage"]: { message: { protocolMessage: { key, type: 25 } } } });
  const statusMentionAttrs = (to) => (isGroup(to) ? { is_group_status_mention: "true" } : { is_status_mention: "true" });
  const maxMentions = 5;
  // facts are the fields of its message a file may come with.
  const facts = "mimetype fileName title pageCount seconds jpegThumbnail width height waveform backgroundArgb gifAttribution isAnimated".split(" ");
  const own = new Set("text image video audio document sticker sound react delete edit forward force poll location contacts pin type time mentions viewOnce caption gifPlayback ptt linkPreview".split(" ").concat(facts));
  const made = new Set(("interactive replyButtons list sections interactiveButtons nativeFlow cards carousel buttons templateButtons interactiveMessage richResponse event album association albumParentKey groupInvite product buttonReply listReply nativeFlowResponse requestPhoneNumber "
    + "sharePhoneNumber requestLocation limitSharing contextInfo mentionAll externalAdReply ptv live unkeep keep stickerPack chatTheme eventResponse eventEdit pollVote").split(" "));
  const beside = new Set("subtitle footer headerType buttonText header body businessOwnerJid isAvatar isLottie hasMediaAttachment contentText footerText displayName thumbnail streamingSidecar limitedTimeOffer copyButtonFormat annotations fileLength ai newsletterSubscriberOnly".split(" "));
  const inOptions = new Set("quoted messageId ephemeralExpiration scheduledTimestamp statusJidList backgroundColor font additionalNodes additionalAttributes statusMentions newsletterSubscriberOnly ai groupStatus timestamp upload userJid cachedGroupMetadata useCachedGroupMetadata mediaUploadTimeoutMs broadcast logger getUrlInfo sendEphemeral contextInfo mentions filename asSticker".split(" "));
  base.sendMessage = async (jid, c, o) => {
    if (!c || typeof c !== "object" || ArrayBuffer.isView(c)) return simple(jid, c, o);
    jid = jid?.id ?? jid;
    const keys = Object.keys(c).filter((k) => c[k] !== undefined && c[k] !== null);
    const raw = !keys.some((k) => own.has(k) || made.has(k)) && !!getContentType(c);
    const odd = raw ? [] : keys.filter((k) => !own.has(k) && !made.has(k) && !beside.has(k) && k !== "disappearingMessagesInChat" && k !== "addPollOption");
    if (odd.length) {
      if (!full) return simple(jid, c, o); // which says what's wrong
      warnOnce("sendMessage: " + odd.join(", ") + " isn't known here, and was left out");
      c = Object.fromEntries(keys.filter((k) => !odd.includes(k)).map((k) => [k, c[k]]));
    }
    const strange = Object.keys(o ?? {}).filter((k) => !inOptions.has(k) && o[k] !== undefined);
    if (strange.length) { if (!full) return simple(jid, c, o); warnOnce("sendMessage: the option " + strange.join(", ") + " isn't known here, and was left out"); }
    o = { ...o };
    const q = o.quoted;
    if (q && !(typeof q === "object" && (q.key ?? q.message ?? q.remoteJid))) {
      if (!full || typeof q !== "object") return simple(jid, c, o);
      warnOnce("sendMessage: quoted needs a message's key and message, so it went without");
      delete o.quoted;
    }
    // What the app does its own way.
    if (c.disappearingMessagesInChat !== undefined) { const t = c.disappearingMessagesInChat; return native.app("disappearing", jid, t === true ? 604800 : +t || 0); }
    if (c.keep ?? c.unkeep) return native.app("keep", c.keep ?? c.unkeep, !!c.keep);
    if (c.pollVote && !c.pollVote.messageSecret && (c.pollVote.selectedOptions ?? []).every((x) => typeof x === "string")) {
      try { return await native.app("vote", c.pollVote.key, c.pollVote.selectedOptions); } catch (e) { if (!notStored(e)) throw e; }
    }
    // What a place can't have: said before anything is sent.
    const status = jid === "status@broadcast", list = /@broadcast$/.test(jid), channel = isChannel(jid);
    if (o.newsletterSubscriberOnly ?? c.newsletterSubscriberOnly) throw new Boom("sendMessage: a post for a channel's subscribers only can't be sent from this app, and it wasn't posted for everyone instead", { statusCode: 501 });
    for (const [k, name] of [["stickerPack", "a sticker pack"], ["sound", "a sticker with a sound"], ["chatTheme", "a chat theme"]]) if (c[k] !== undefined && (channel || list && k !== "stickerPack")) throw bad("sendMessage: " + (list ? "a status or a broadcast list" : "a channel") + " can't have " + name);
    if (o.groupStatus && !isGroup(jid)) throw bad("sendMessage: groupStatus is for a group");
    const mentioned = [...new Set((o.statusMentions ?? []).map((x) => jidNormalizedUser(x.id ?? x)))];
    if (mentioned.length && !status) throw bad("sendMessage: statusMentions is for status@broadcast");
    if (mentioned.length > maxMentions) throw bad("sendMessage: a status mentions at most " + maxMentions);
    if (c.addPollOption) return native.app("option", c.addPollOption.key, c.addPollOption.optionName);
    if (Array.isArray(c.album)) {
      const l = c.album, head = await base.sendMessage(jid, { album: { expectedImageCount: l.filter((x) => x.image).length, expectedVideoCount: l.filter((x) => x.video).length } }, o);
      for (const x of l) await base.sendMessage(jid, { ...x, association: { type: "MEDIA_ALBUM", parent: head } });
      return head;
    }
    const kind = kinds.find((k) => c[k]);
    if (c.edit && c.text === undefined && c.caption !== undefined && !kind) c = { edit: c.edit, text: c.caption, ...(c.mentions && { mentions: c.mentions }) };
    if (o.scheduledTimestamp) { const at = o.scheduledTimestamp; return simple(jid, c, { quoted: o.quoted, scheduledTimestamp: +(at instanceof Date ? at : at < 1e11 ? at * 1000 : at) }); }
    if (o.ai ?? c.ai) o.additionalNodes = [...(o.additionalNodes ?? []), ...(ends("@g.us")(jid) ? [] : [{ tag: "bot", attrs: { biz_bot: "1" } }])];
    if (o.contextInfo) c = { ...c, contextInfo: { ...o.contextInfo, ...c.contextInfo } };
    if (o.mentions && !c.mentions) c = { ...c, mentions: o.mentions };
    const mine = raw || list || o.groupStatus && !c.delete || o.additionalAttributes || c.edit && (kind || c.text === undefined) || o.messageId || o.ephemeralExpiration || o.additionalNodes?.length || c.contacts && !Array.isArray(c.contacts)
      || keys.some((k) => made.has(k)) || c.linkPreview || c.poll && Object.keys(c.poll).some((k) => !["name", "values", "selectableCount", "toAnnouncementGroup"].includes(k)) || c.location && Object.keys(c).length > 1
      || o.quoted && !stored(o.quoted);
    if (!mine) {
      const s = {};
      for (const k of Object.keys(c)) if (own.has(k) && k !== "force" && k !== "linkPreview" && (kind && !c.edit || !facts.includes(k))) s[k] = c[k];
      if (s.poll) { const { name, values, selectableCount } = s.poll; s.poll = { name, values, selectableCount: selectableCount ?? 0 }; }
      try {
        const r = await simple(jid, s, o.quoted ? { quoted: o.quoted } : undefined);
        if (r && typeof r === "object") { r.message ??= c.text !== undefined && !c.edit ? { extendedTextMessage: { text: c.text } } : undefined; r.messageTimestamp ??= now(); r.status ??= 1; }
        return r;
      } catch (e) {
        // A key is enough to change a message the app doesn't have.
        if (!notStored(e) || !(c.forward?.message || o.quoted?.message || c.react || c.delete || c.edit || c.pin)) throw e;
        o.asIs = true;
      }
    }
    let m = await contentOf(c, { ...o, jid });
    if (o.groupStatus) [m, o] = inGroupStatus(m, o);
    const ev = c.event ? "creation" : c.eventResponse ? "response" : c.eventEdit ? "edit" : "";
    if (ev) o = more({ ...o, additionalAttributes: { type: "event", ...o.additionalAttributes } }, meta({ event_type: ev }));
    if (mentioned.length) o = more(o, meta({}, [{ tag: "mentioned_users", attrs: {}, content: mentioned.map((to) => ({ tag: "to", attrs: { jid: to } })) }]));
    const sent = await relayed(jid, m, o);
    // The status is up by now, whatever becomes of telling them.
    for (const to of mentioned) await relayed(to, statusMention(sent.key, to), more({}, meta(statusMentionAttrs(to)))).catch((e) => console.warn("sendMessage: " + to + " wasn't told of the status: " + e.message));
    return sent;
  };
  const relayTakes = new Set("quoted messageId additionalNodes additionalAttributes statusJidList ephemeralExpiration groupStatus participant useUserDevicesCache useCachedGroupMetadata cachedGroupMetadata timestamp userJid".split(" "));
  base.relayMessage = async (jid, m, o) => {
    if (!m || typeof m !== "object") return relay(jid, m, o);
    jid = jid?.id ?? jid;
    if (o?.participant) throw new Boom("relayMessage can't send to one device here", { statusCode: 400 });
    if (!full && Object.keys(o ?? {}).some((k) => o[k] !== undefined && !relayTakes.has(k)) || o?.quoted && !(o.quoted.key ?? o.quoted.message ?? o.quoted.remoteJid)) return relay(jid, m, o); // which says what's wrong
    if (o?.groupStatus) [m, o] = inGroupStatus(m, o);
    const r = await relayed(jid, m, o);
    return $.relayGivesID ? r.key.id : r;
  };

  // The rest of sock.
  const upload = async (file, o = {}) => { const { url, directPath } = await base.uploadMedia(o.mediaType ?? "document", await bytesFrom(file)); return { mediaUrl: url, directPath }; };
  const withPicture = (name) => { const f = base[name]; base[name] = async (jid, src) => f(jid, await bytesFrom(src)); };
  withPicture("updateProfilePicture");
  const { newsletterUpdate, newsletterCreate, newsletterReactMessage } = base;
  Object.assign(base, {
    waUploadToServer: upload,
    refreshMediaConn: async () => ({}),
    updateMediaMessage: async (m) => m,
    newsletterUpdate: async (jid, up) => newsletterUpdate(jid, up?.picture ? { ...up, picture: await bytesFrom(up.picture) } : up),
    newsletterCreate: async (name, description, o) => newsletterCreate(name, description, o?.picture ? { picture: await bytesFrom(o.picture) } : undefined),
    newsletterUpdateName: (jid, name) => newsletterUpdate(jid, { name }),
    newsletterUpdateDescription: (jid, description) => newsletterUpdate(jid, { description }),
    newsletterUpdatePicture: (jid, picture) => base.newsletterUpdate(jid, { picture }),
    newsletterRemovePicture: (jid) => newsletterUpdate(jid, { picture: "" }),
    newsletterReactMessage: (jid, id, code) => newsletterReactMessage(jid, id, code ?? ""),
    unscheduleMessage: (jid, key) => native.app("unschedule", jid, parentKey(key).id),
    groupFetchAllParticipating: async () => {
      const out = {};
      for (const c of await base.chats()) if (c.group) out[c.id] = await base.groupMetadata(c.id).catch(() => ({ id: c.id, subject: c.name, participants: [] }));
      return out;
    },
    fetchRecentConversations: async () => {}, resyncAppState: async () => {}, cleanDirtyBits: async () => {}, uploadPreKeys: async () => {}, uploadPreKeysToServerIfRequired: async () => {},
    assertSessions: async () => false, getUSyncDevices: async () => [], fetchPrivacyTokens: async () => ({}), sendPeerDataOperationMessage: async () => "",
    getMediaHost: () => "mmg.whatsapp.net", waitForMessage: async () => undefined, sendWAMBuffer: async () => {}, issuePrivacyTokens: async () => {},
    executeInitQueries: async () => {}, onUnexpectedError: (e) => native.fail(e), waitForSocketOpen: async () => {}, waitForConnectionUpdate: async () => {},
    logout: async () => { throw new Error("a script can't log this account out"); },
    requestPairingCode: async () => { throw new Error("this account is linked already"); },
    connect: async () => {}, disconnect: async () => {}, destroy: async () => {}, getStatus: () => "open", status: "open", type: "md",
    signalRepository: { lidMapping: { getLIDForPN: async (pn) => (await base.getLIDsForPNs([pn]))[0]?.lid ?? null, getLIDsForPNs: (l) => base.getLIDsForPNs(l), getPNForLID: (lid) => base.getPNForLID(lid), getPNsForLIDs: async (l) => { const out = []; for (const lid of l) { const pn = await base.getPNForLID(lid); if (pn) out.push({ lid, pn }); } return out; } }, jidToSignalProtocolAddress: (j) => j },
  });
  // A community is a group, on the wire and here.
  for (const [to, from] of Object.entries({ communityMetadata: "groupMetadata", communityUpdateSubject: "groupUpdateSubject", communityUpdateDescription: "groupUpdateDescription", communityLeave: "groupLeave", communityInviteCode: "groupInviteCode", communityRevokeInvite: "groupRevokeInvite", communityAcceptInvite: "groupAcceptInvite", communityGetInviteInfo: "groupGetInviteInfo",
    communityParticipantsUpdate: "groupParticipantsUpdate", communityRequestParticipantsList: "groupRequestParticipantsList", communityRequestParticipantsUpdate: "groupRequestParticipantsUpdate", communitySettingUpdate: "groupSettingUpdate", communityMemberAddMode: "groupMemberAddMode", communityJoinApprovalMode: "groupJoinApprovalMode", communityToggleEphemeral: "groupToggleEphemeral",
    communityFetchAllParticipating: "groupFetchAllParticipating", communityAcceptInviteV4: "groupAcceptInviteV4" })) base[to] = (...a) => base[from](...a);
  // Baileys' that this app has no way to do say so, rather than "is not a
  // function".
  for (const n of "addLabel addChatLabel removeChatLabel addMessageLabel removeMessageLabel addOrEditContact removeContact updateDisableLinkPreviewsPrivacy getUsername checkUsernameAvailability setUsername removeUsername setUsernameKey removeUsernameKey fetchUsernames groupAllowAdminReports groupReportMessageToAdmins groupFetchAdminReports sendGroupHistory importGroupHistoryBundle updateBussinesProfile updateCoverPhoto removeCoverPhoto productCreate productUpdate productDelete addOrEditQuickReply removeQuickReply getAgents getChatAssignment assignChat getAssignedChats unassignChat executeUSyncQuery fetchAccountReachoutTimelock setCallStanzaHandler offerCall updateServerSideStatus sendStatusMentions".split(" ")) {
    base[n] ??= async () => { throw new Boom("sock." + n + " isn't in this app", { statusCode: 501 }); };
  }

  // Votes and answers.
  const pollOf = (m) => { const c = normalize(m); return c && (c.pollCreationMessage ?? c.pollCreationMessageV2 ?? c.pollCreationMessageV3 ?? c.pollCreationMessageV4?.message?.pollCreationMessage ?? c.pollCreationMessageV5 ?? c.pollCreationMessageV6); };
  const sha256 = (b) => wrap(native.hash("sha256", null, bytesOf(b)));
  const voterOf = (k, id) => (k.fromMe ? jidNormalizedUser(id ?? me()) : jidNormalizedUser(k.participant ?? k.remoteJid));
  const getAggregateVotesInPollMessage = ({ message, pollUpdates }, id) => {
    const by = {};
    for (const { optionName } of pollOf(message)?.options ?? []) by[sha256(optionName).toString("hex")] = { name: optionName, voters: [] };
    for (const u of pollUpdates ?? []) for (const o of u.vote?.selectedOptions ?? []) (by[Buffer.from(o).toString("hex")] ??= { name: "Unknown", voters: [] }).voters.push(voterOf(u.pollUpdateMessageKey, id));
    return Object.values(by);
  };
  const getInteractiveResponse = (x) => {
    const m = normalize(x.message ?? x);
    const done = (type, r, more) => ({ type, quotedId: r.contextInfo?.stanzaId, ...more });
    if (m?.templateButtonReplyMessage) { const r = m.templateButtonReplyMessage; return done("template", r, { id: r.selectedId, text: r.selectedDisplayText, index: r.selectedIndex, carouselCardIndex: r.selectedCarouselCardIndex }); }
    if (m?.buttonsResponseMessage) { const r = m.buttonsResponseMessage; return done("buttons", r, { id: r.selectedButtonId, text: r.selectedDisplayText }); }
    if (m?.listResponseMessage) { const r = m.listResponseMessage; return done("list", r, { id: r.singleSelectReply?.selectedRowId, text: r.title }); }
    const r = m?.interactiveResponseMessage, f = r?.nativeFlowResponseMessage;
    if (!f) return undefined;
    let p = {};
    try { p = JSON.parse(f.paramsJson); } catch { /* none */ }
    return done("native_flow", r, { name: f.name, params: p, id: typeof p.id === "string" ? p.id : undefined, text: r.body?.text });
  };

  // Nodes.
  const kids = (n, tag) => (Array.isArray(n?.content) ? n.content.filter((x) => !tag || x.tag === tag) : []);
  const child = (n, tag) => kids(n, tag)[0];
  const nodeText = (n, d = 0) => { if (!n) return ""; if (typeof n === "string") return "  ".repeat(d) + n; if (n instanceof Uint8Array) return "  ".repeat(d) + wrap(bytesOf(n)).toString("hex"); if (Array.isArray(n)) return n.map((x) => nodeText(x, d + 1)).join("\n"); const as = Object.entries(n.attrs ?? {}).filter(([, v]) => v !== undefined).map(([k, v]) => k + "='" + v + "'").join(" "), c = nodeText(n.content, d); return "<" + n.tag + (as ? " " + as : "") + (c ? ">\n" + c + "\n</" + n.tag + ">" : "/>"); };

  // A store of what the scripts see, as Baileys had until version 7. What it
  // hasn't seen comes from the app's own.
  const makeInMemoryStore = () => {
    const s = {
      chats: Object.assign([], { all: () => [...s.chats], get: (id) => s.chats.find((c) => c.id === id), insert() {}, upsert() {} }), contacts: {}, messages: {}, groupMetadata: {}, presences: {}, state: { connection: "close" }, labels: {},
      bind(ev) {
        base.contacts().then((l) => { for (const c of l) { const x = { id: c.id, name: c.name, notify: c.name }; s.contacts[c.id] = x; const n = String(c.phone ?? "").replace(/\D/g, ""); if (n) s.contacts[n + "@s.whatsapp.net"] = { ...x, id: n + "@s.whatsapp.net" }; } }, native.fail);
        base.chats().then((l) => { for (const c of l) s.chats.push({ id: c.id, name: c.name, unreadCount: c.unread, archived: c.archived }); }, native.fail);
        ev.on("connection.update", (u) => { Object.assign(s.state, u); });
        ev.on("messages.upsert", ({ messages }) => {
          for (const m of messages) {
            const l = (s.messages[m.key.remoteJid] ??= Object.assign({ array: [] }, { toJSON() { return this.array; }, get(id) { return this.array.find((x) => x.key.id === id); } }));
            l.array.push(m);
            if (l.array.length > 200) l.array.shift();
            const who = m.key.participant ?? m.key.remoteJid;
            if (m.pushName && !m.key.fromMe) Object.assign((s.contacts[who] ??= { id: who }), { notify: m.pushName });
          }
        });
        ev.on("contacts.update", (l) => { for (const c of l) Object.assign((s.contacts[c.id] ??= { id: c.id }), c); });
        ev.on("groups.update", (l) => { for (const g of l) if (s.groupMetadata[g.id]) Object.assign(s.groupMetadata[g.id], g); });
        ev.on("group-participants.update", ({ id }) => { delete s.groupMetadata[id]; });
      },
      loadMessage: async (jid, id) => {
        const m = s.messages[jid]?.array.find((x) => x.key.id === id);
        if (m) return m;
        const message = await base.getMessage({ remoteJid: jid, id }).catch(() => null);
        return message ? { key: { remoteJid: jid, id }, message } : undefined;
      },
      loadMessages: async (jid, n) => (s.messages[jid]?.array ?? []).slice(-n), mostRecentMessage: async (jid) => s.messages[jid]?.array.at(-1),
      fetchImageUrl: (jid, x) => (x ?? base).profilePictureUrl(jid, "image"), fetchMessageReceipts: async () => [],
      fetchGroupMetadata: async (jid, x) => (s.groupMetadata[jid] ??= await (x ?? base).groupMetadata(jid)),
      readFromFile() {}, writeToFile() {}, toJSON: () => ({ chats: s.chats, contacts: s.contacts, messages: s.messages }), fromJSON() {},
    };
    return s;
  };

  const creds = () => ({ registered: true, me: base.user && { id: base.user.id, lid: base.user.lid, name: base.user.name }, platform: "android", accountSettings: {}, account: {}, noiseKey: {}, signedIdentityKey: {} });
  const authState = () => ({ creds: creds(), keys: { get: async () => ({}), set: async () => {}, clear: async () => {}, transaction: (f) => f() } });
  const version = [2, 3000, 1032141294];
  const browser = (os, v) => (b) => [os, b, v];
  const baileys = {
    __esModule: true, proto, WAProto: proto, Boom,
    useMultiFileAuthState: async (dir) => {
      // The account is linked by the app: the folder only says so to scripts
      // that look for it.
      if (full && typeof dir === "string" && !$.fs.existsSync($.path.join(dir, "creds.json"))) { $.fs.mkdirSync(dir, { recursive: true }); $.fs.writeFileSync($.path.join(dir, "creds.json"), JSON.stringify({ registered: true })); }
      return { state: authState(), saveCreds: async () => {} };
    },
    useSingleFileAuthState: () => ({ state: authState(), saveState() {}, saveCreds() {} }),
    initAuthCreds: creds, makeCacheableSignalKeyStore: (keys) => keys, addTransactionCapability: (keys) => keys,
    BufferJSON: { replacer: (_, v) => (v instanceof Uint8Array || v?.type === "Buffer" ? { type: "Buffer", data: Buffer.from(v?.data ?? v).toString("base64") } : v), reviver: (_, v) => (v && typeof v === "object" && v.type === "Buffer" ? Buffer.from(v) : v) },
    fetchLatestBaileysVersion: async () => ({ version, isLatest: true }), fetchLatestWaWebVersion: async () => ({ version, isLatest: true }), fetchLatestVersion: async () => ({ version, isLatest: true }),
    makeInMemoryStore,
    DisconnectReason: { connectionClosed: 428, connectionLost: 408, connectionReplaced: 440, timedOut: 408, loggedOut: 401, badSession: 500, restartRequired: 515, multideviceMismatch: 411, forbidden: 403, unavailableService: 503 },
    Browsers: { ubuntu: browser("Ubuntu", "22.04.4"), macOS: browser("Mac OS", "14.4.1"), windows: browser("Windows", "10.0.22631"), baileys: browser("Baileys", "6.5.0"), appropriate: browser("WazzapClients", "1"), iOS: browser("iOS", "18.2"), android: browser("Android", "14") },
    delay: wait, delayCancellable: (ms) => { let id; return { delay: new Promise((ok) => { id = setTimeout(ok, ms); }), cancel: () => clearTimeout(id) }; }, promiseTimeout: (ms, f) => (ms ? Promise.race([new Promise(f), wait(ms).then(() => { throw new Boom("Timed Out", { statusCode: 408 }); })]) : new Promise(f)),
    normalizeMessageContent: normalize, extractMessageContent: extract, getContentType, getInteractiveResponse, isRealMessage: (m) => !!getContentType(normalize(m?.message)),
    getDevice: (id) => (/^3A.{18}$/.test(id) ? "ios" : /^3E.{20}$/.test(id) ? "web" : /^(.{21}|.{32})$/.test(id) ? "android" : /^(3F|.{18}$)/.test(id) ? "desktop" : "unknown"),
    getKeyAuthor: (k, id = "me") => (k?.fromMe ? id : k?.participant ?? k?.remoteJid) ?? "", getChatId: (k) => k.remoteJid,
    jidDecode, jidEncode, jidNormalizedUser, areJidsSameUser: (a, b) => !!a && !!b && (jidDecode(a)?.user ?? a) === (jidDecode(b)?.user ?? b),
    isJidGroup: ends("@g.us"), isJidBroadcast: ends("@broadcast"), isJidNewsletter: ends("@newsletter"), isJidStatusBroadcast: (j) => j === "status@broadcast", isLidUser: ends("@lid"), isPnUser: ends("@s.whatsapp.net"), isJidUser: ends("@s.whatsapp.net"),
    isJidBot: ends("@bot"), isJidMetaAI: ends("@bot"), isHostedPnUser: ends("@hosted"), isHostedLidUser: ends("@hosted.lid"), isJidCommunity: () => false,
    generateMessageID: newID, generateMessageIDV2: newID, generateMessageTag: () => String(Date.now()), generateMdTagPrefix: () => "0.0-", unixTimestampSeconds: (d = new Date()) => Math.floor(+d / 1000),
    generateWAMessageContent: contentOf, prepareWAMessageMedia,
    generateWAMessageFromContent: (jid, message, o = {}) => {
      if (o.quoted) quote(message, o.quoted);
      return { key: { remoteJid: jid, fromMe: true, id: o.messageId || newID() }, message, messageTimestamp: seconds(o.timestamp ?? new Date()), messageStubParameters: [], participant: ends("@g.us")(jid) ? o.userJid : undefined, status: 1 };
    },
    generateWAMessage: async (jid, c, o = {}) => baileys.generateWAMessageFromContent(jid, await contentOf(c, o), o),
    generateForwardMessageContent: forwarded, prepareDisappearingMessageSettingContent: (t) => ({ ephemeralMessage: { message: { protocolMessage: { type: 3, ephemeralExpiration: t || 0 } } } }),
    buildInteractiveMessage: (c, o) => interactive(c, o), buildListMessage: listOf, buildNativeFlowButton: button,
    wrapGroupStatusMessage: (message) => ({ groupStatusMessageV2: { message } }), isGroupStatusMessage: (m) => !!(m?.isGroupStatus ?? (m?.message ?? m)?.groupStatusMessageV2),
    generateStatusMentionMessage: statusMention, getStatusMentionMetaAttrs: statusMentionAttrs, MAX_STATUS_MENTIONS: maxMentions,
    getBizNodeForMessage: () => undefined, // the app adds it
    downloadContentFromMessage, downloadMediaMessage, downloadEncryptedContent: async () => { throw new Error("use downloadContentFromMessage"); }, getWAUploadToServer: () => upload, encryptedStream: async () => { throw new Error("use prepareWAMessageMedia"); },
    getStream: async (x) => ({ stream: Readable.from([await bytesFrom(x)]), type: "buffer" }), toBuffer: $.collect, toReadable: (b) => Readable.from([b]), generateProfilePicture: async (x) => ({ img: await bytesFrom(x) }), extractImageThumb: async (x) => ({ buffer: (await native.thumb(await bytesFrom(x))) }), generateThumbnail: async (x) => ({ thumbnail: wrap(await native.thumb(await bytesFrom(x))).toString("base64") }),
    extensionForMediaMessage: (m) => { const [c, k] = partOf(m); return c?.[k]?.mimetype?.split(";")[0].split("/")[1] ?? "jpeg"; }, assertMediaContent: (m) => extract(m), getMediaKeys: (key, type) => { const info = { image: "Image", sticker: "Image", video: "Video", gif: "Video", ptv: "Video", audio: "Audio", ptt: "Audio", document: "Document" }[type] ?? "Document"; const k = $.hkdfSync("sha256", bytesOf(key), Buffer.alloc(32), "WhatsApp " + info + " Keys", 112); return { iv: k.subarray(0, 16), cipherKey: k.subarray(16, 48), macKey: k.subarray(48, 80) }; },
    getAggregateVotesInPollMessage, getPollCreationMessage: pollOf, updateMessageWithPollUpdate: (m, u) => { (m.pollUpdates ??= []).push(u); }, updateMessageWithReaction: (m, r) => { m.reactions = [...(m.reactions ?? []), r].filter((x) => x.text); }, updateMessageWithReceipt: (m, r) => { (m.userReceipt ??= []).push(r); },
    sha256, hmacSign: (b, key, alg = "sha256") => wrap(native.hash(alg, bytesOf(key), bytesOf(b))), md5: (b) => wrap(native.hash("md5", null, bytesOf(b))), hkdf: async (key, len, o = {}) => $.hkdfSync("sha256", key, o.salt, o.info ?? "", len), toNumber: (n) => (typeof n === "object" && n ? n.toNumber?.() ?? n.low : +n || 0), trimUndefined: (o) => { for (const k of Object.keys(o)) if (o[k] === undefined) delete o[k]; return o; },
    getBinaryNodeChildren: kids, getAllBinaryNodeChildren: (n) => kids(n), getBinaryNodeChild: child, getBinaryNodeChildBuffer: (n, t) => child(n, t)?.content, getBinaryNodeChildString: (n, t) => { const c = child(n, t)?.content; return typeof c === "string" ? c : c && wrap(bytesOf(c)).toString("utf8"); }, binaryNodeToString: nodeText, reduceBinaryNodeToDictionary: (n, t) => Object.fromEntries(kids(n, t).map(({ attrs }) => [attrs.name ?? attrs.config_code, attrs.value ?? attrs.config_value])), assertNodeErrorFree: (n) => { const e = child(n, "error"); if (e) throw new Boom(e.attrs.text ?? "Unknown error", { data: +e.attrs.code }); },
    extractUrlFromText: (t) => /https?:\/\/[^\s]+/.exec(t)?.[0], getUrlInfo: async () => undefined, isWABusinessPlatform: (p) => p === "smbi" || p === "smba",
    S_WHATSAPP_NET: "@s.whatsapp.net", STORIES_JID: "status@broadcast", SERVER_JID: "server@c.us", PSA_WID: "0@c.us", OFFICIAL_BIZ_JID: "16505361212@c.us", META_AI_JID: "13135550002@c.us", META_AI_BOT_JID: "867051314767696@bot", WA_DEFAULT_EPHEMERAL: 604800,
    CALL_VIDEO_PREFIX: "https://call.whatsapp.com/video/", CALL_AUDIO_PREFIX: "https://call.whatsapp.com/voice/", URL_REGEX: /https:\/\/(?![^:@/\s]+:[^:@/\s]+@)[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}(:\d+)?(\/[^\s]*)?/g, MEDIA_KEYS: kinds, PHONE_CONNECTION_CB: "CB:Pong", DEFAULT_CONNECTION_CONFIG: { version }, DEFAULT_ORIGIN: "https://web.whatsapp.com",
    WA_DEFAULT_EPHEMERAL_SECONDS: 604800, Mimetype: {}, MessageType: {}, isJidStatus: (j) => j === "status@broadcast",
  };
  Object.defineProperties(baileys, {
    WAMessageStubType: { enumerable: true, get: () => proto.WebMessageInfo.StubType }, WAMessageStatus: { enumerable: true, get: () => proto.WebMessageInfo.Status },
  });
  for (const n of ["baileys", "@whiskeysockets/baileys", "@adiwajshing/baileys", "@adiwajshing/baileys-md", "@bochilteam/baileys", "baileys-pro", "@fizzxydev/baileys-pro", "@itsukichan/baileys", "@neoxr/baileys", "@nstar/baileys", "@kelvdra/baileys", "@skyzopedia/baileys-mod", "@yupra/baileys", "@vreden/meta", "@innovatorssoft/baileys", "@mamzofficial/baileys", "@nixzkyu/la-bail", "@kyleee-max/casileys", "@zansxart/baileysx"]) define(n, baileys);
  define("baileys/WAProto", { proto, default: { proto } });
  define("@whiskeysockets/baileys/WAProto", { proto, default: { proto } });
  define("@whiskeysockets/baileys/lib/Utils", baileys);
  define("@whiskeysockets/baileys/lib/Defaults", baileys);
  $.isJid = isJid;
  Object.assign($, { baileys, base, Boom, authState, bytesFrom, normalize, getContentType, jidDecode, me });

  // For a command, whose sock is ctx's: there's nothing to connect.
  if (!full) {
    const quiet = Object.assign(new EventEmitter(), { process() {}, flush() {}, buffer() {} });
    baileys.makeWASocket = baileys.default = () => Object.assign(base, { ev: quiet, authState: authState() });
  }
})
