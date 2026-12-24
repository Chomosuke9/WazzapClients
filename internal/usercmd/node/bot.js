// A bot's sock, its events and the bot helper. What this gives back is what
// Go calls: start runs the bot's file, and emit tells it what happens.
(function ($) {
  "use strict";
  const { native, global, wrap, Buffer, EventEmitter, run, base, baileys, Boom, isJid, hidden } = $;
  const download = base.downloadMedia;
  base.downloadMedia = async (m) => wrap(await download(m));

  // swap gives v with the jids in map as what they stand for, copying only
  // what changes.
  const swap = (v, map) => {
    if (typeof v === "string") return map[v] ?? v;
    if (!v || typeof v !== "object" || ArrayBuffer.isView(v)) return v;
    if (Array.isArray(v)) { const l = v.map((x) => swap(x, map)); return l.some((x, i) => x !== v[i]) ? l : v; }
    let out = v;
    for (const k of Object.keys(v)) { const x = swap(v[k], map); if (x !== v[k]) { if (out === v) out = { ...v }; out[k] = x; } }
    return out;
  };

  // Baileys' socket. makeWASocket gives a new one, as reconnecting code
  // expects, and the one it gave before hears no more. Most of its bots were
  // written when people were named by their phone number's jid, and compare
  // that with the numbers in their settings, so its sockets do so, with the
  // LID beside it (remoteJidAlt, participantAlt, lid). ctx's sock, and the
  // global one, name them as the app does, by their LID.
  let open = false;
  const socket = (phones) => {
    const s = Object.create(base);
    const ev = new EventEmitter();
    const listen = ev.on;
    ev.on = function (name, f) { native.listen(String(name)); return listen.call(this, name, f); };
    // It hears whatever comes: f gets { [event]: what it brings }.
    const all = [];
    ev.process = (f) => { all.push(f); native.listen("*"); return () => { all.splice(all.indexOf(f), 1); }; };
    hidden(ev, "all", { value: all });
    ev.flush = ev.buffer = () => {};
    ev.isBuffering = () => false;
    ev.createBufferedFunction = (f) => f;
    s.ev = ev;
    const ws = Object.assign(new EventEmitter(), { isOpen: true, isClosed: false, readyState: 1, close: async () => {}, connect() {}, send() {} });
    const hear = ws.on;
    ws.on = function (name, f) { if (/^(CB|TAG|frame)/.test(name)) native.listen("ws"); return hear.call(this, name, f); };
    s.ws = ws;
    s.end = () => { ev.removeAllListeners(); };
    s.authState = $.authState();
    if (!phones) return s;
    const u = base.user;
    if (u?.id) s.user = { ...u, id: u.id.replace(/(:\d+)?@/, ":1@"), lid: u.lid?.replace(/(:\d+)?@/, ":1@"), notify: u.name };
    s.authState.creds.me = s.user;
    s.groupMetadata = async (jid) => byPhone(await base.groupMetadata(jid));
    s.communityMetadata = s.groupMetadata;
    s.groupFetchAllParticipating = async () => Object.fromEntries(Object.entries(await base.groupFetchAllParticipating()).map(([k, g]) => [k, byPhone(g)]));
    s.onWhatsApp = async (...a) => (await base.onWhatsApp(...a.flat())).filter((x) => x.exists).map((x) => ({ ...x, jid: x.phone ?? x.jid, lid: x.lid ?? (isJid(x.jid) && x.jid.endsWith("@lid") ? x.jid : undefined) }));
    s.relayMessage = async (...a) => (await base.relayMessage(...a)).key.id;
    return s;
  };
  const byPhone = (g) => ({ ...g, participants: g.participants.map((p) => { const id = p.phoneNumber ?? p.id; return { ...p, id, jid: id, lid: p.lid ?? (p.id.endsWith("@lid") ? p.id : undefined) }; }) });
  const main = socket(false);
  let made = null;
  const makeWASocket = () => {
    if (made) { made.ev.removeAllListeners(); made.ev.all.length = 0; }
    native.phones();
    made = socket(true);
    const mine = made;
    if (open) setTimeout(() => { if (made === mine) { deliver(mine, "connection.update", { connection: "open", isOnline: true, receivedPendingNotifications: true }); } }, 0);
    return made;
  };
  makeWASocket.default = makeWASocket;
  baileys.makeWASocket = baileys.default = makeWASocket;
  // Some have the functions on the default one too.
  for (const k of Object.keys(baileys)) if (!(k in makeWASocket)) Object.defineProperty(makeWASocket, k, { configurable: true, enumerable: true, get: () => baileys[k] });

  const deliver = (s, name, v) => {
    for (const f of s.ev.listeners(name)) run(f, v);
    for (const f of [...s.ev.all]) run(f, { [name]: v });
  };
  const node = (s, n) => {
    const { tag, attrs = {} } = n, child = Array.isArray(n.content) ? n.content[0]?.tag : "";
    const names = ["frame", "CB:" + tag, ...Object.entries(attrs).flatMap(([k, v]) => ["CB:" + tag + "," + k + ":" + v, "CB:" + tag + "," + k, "CB:" + tag + "," + k + ":" + v + "," + child]), "CB:" + tag + ",," + child];
    if (attrs.id) names.push("TAG:" + attrs.id);
    for (const name of names) for (const f of s.ws.listeners(name)) run(f, n);
  };
  // named adds the other jid of who a message is from and where.
  const named = (m, back) => {
    if (!m?.key) return m;
    const key = { ...m.key }, alt = (k) => { const lid = back[key[k]]; if (lid) key[k + "Alt"] = lid; };
    alt("remoteJid"); alt("participant");
    key.addressingMode = key.remoteJidAlt || key.participantAlt ? "pn" : undefined;
    if (!/@(g\.us|broadcast|newsletter)$/.test(key.remoteJid)) { delete key.participant; delete key.participantAlt; if (key.remoteJidAlt) key.senderPn = key.remoteJid; } else if (key.participantAlt) key.participantPn = key.participant;
    return { ...m, key, participant: key.participant };
  };
  const byPhones = (name, v, jids) => {
    if (!jids) return v;
    const back = Object.fromEntries(Object.entries(jids).map(([a, b]) => [b, a]));
    v = swap(v, jids);
    if (name === "messages.upsert") return { ...v, messages: v.messages.map((m) => named(m, back)) };
    return name.startsWith("messages.") && Array.isArray(v) ? v.map((m) => named(m, back)) : v;
  };

  // The bot helper.
  const textOf = (m) => m.text ?? "";
  const context = (m, more) => {
    const to = m.key.remoteJid;
    const whole = (c) => (typeof c === "object" && c !== null ? c : { text: String(c) });
    return Object.assign({
      sock: made ?? main, message: m, key: m.key, text: textOf(m), args: [], command: "", match: null,
      chat: { id: to, name: m.chatName, group: m.isGroup },
      // Your own messages say who sent them only when another device did.
      sender: m.key.fromMe ? { id: base.user?.lid || base.user?.id, name: base.user?.name, me: true } : { id: m.key.participant || to, name: m.pushName, me: false },
      quoted: m.quoted ?? null,
      reply: (c, o) => base.sendMessage(to, whole(c), { quoted: m, ...o }),
      send: (c, o) => base.sendMessage(to, whole(c), o),
      react: (emoji) => base.sendMessage(to, { react: { text: emoji, key: m.key } }),
      typing: () => base.sendPresenceUpdate("composing", to),
      read: () => base.readMessages([m.key]),
      download: () => base.downloadMedia(m),
    }, more);
  };
  const commands = new Map(), heard = [], every = [];
  const helper = {
    id: native.id, name: native.name, dir: native.dir, dataDir: native.data,
    /** What a command starts with: one text or several. */
    prefix: ["!", "."],
    command(names, f) {
      for (const n of [].concat(names)) commands.set(String(n).toLowerCase(), f);
      native.listen("messages.upsert");
      return helper;
    },
    hears(patterns, f) {
      heard.push([[].concat(patterns), f]);
      native.listen("messages.upsert");
      return helper;
    },
    on(name, f) {
      if (name === "message") { every.push(f); native.listen("messages.upsert"); } else main.ev.on(name, f);
      return helper;
    },
    commands: () => [...commands.keys()],
    /** Whether your own messages run commands too. */
    self: false,
  };
  global.bot = helper;
  global.sock = main;
  const handle = (m) => {
    if (m.key.fromMe && !helper.self) return;
    const text = textOf(m).trim();
    for (const f of every) run(f, context(m));
    for (const p of [].concat(helper.prefix)) {
      if (!text.startsWith(p)) continue;
      const [name = "", ...args] = text.slice(p.length).trim().split(/\s+/);
      const f = commands.get(name.toLowerCase());
      if (!f) continue;
      run(f, context(m, { command: name.toLowerCase(), args, rest: text.slice(p.length).trim().slice(name.length).trim() }));
      return;
    }
    for (const [patterns, f] of heard) {
      for (const p of patterns) {
        let match = null;
        if (p instanceof RegExp) { p.lastIndex = 0; match = p.exec(text); } else if (text.toLowerCase().includes(String(p).toLowerCase())) match = [String(p)];
        if (match) { run(f, context(m, { match })); break; }
      }
    }
  };

  return {
    // start runs the bot's file, or a rule's code with the message given.
    start(f, file, dir, given, args, done, failed, vars) {
      let p;
      if (given) p = f(context(given, { args, rest: args.join(" "), vars }), main, global.require);
      else {
        const module = { exports: {}, filename: file, id: ".", children: [], paths: [], loaded: false };
        global.require.main = module; // require.main === module
        p = f(module.exports, global.require, module, file, dir).then(() => {
          // A file that gives a function, as handlers do, has it called.
          const x = module.exports && module.exports.default !== undefined ? module.exports.default : module.exports;
          return typeof x === "function" && !/^class\b/.test(String(x)) ? x(main, helper) : undefined;
        });
      }
      p.then(done, failed);
    },
    // jids are the phone numbers' for the LIDs in v, once a socket was made.
    emit(name, v, jids) {
      if (name === "ws") { node(main, v); if (made) node(made, v); return; }
      if (name === "connection.update") {
        if (v.connection === "open") { open = true; Object.assign(v, { isOnline: true, receivedPendingNotifications: true }); }
        if (v.connection === "close") {
          open = false;
          v.lastDisconnect = { error: new Boom("Connection lost", { statusCode: 408 }), date: new Date() };
        }
      }
      if (name === "call") for (const c of v) c.date = new Date(c.date);
      const to = made;
      deliver(main, name, v);
      if (to) deliver(to, name, byPhones(name, v, jids));
      if (name === "messages.upsert" && v.type === "notify" && !v.quiet) v.messages.forEach(handle);
    },
    context,
  };
})
