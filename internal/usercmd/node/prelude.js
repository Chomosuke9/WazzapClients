// What a bot has besides JavaScript's own (bot.go runs this before the
// bot's file): Node's common modules, fetch, Baileys' names and the bot
// helper. native is what Go gives (free.go).
(function (native, sock, global, require, define) {
  "use strict";
  const Buffer = global.Buffer;
  // The encodings the engine's Buffer doesn't have.
  const byteText = /^(latin1|binary|ascii)$/i;
  const { from } = Buffer, { toString } = Buffer.prototype;
  Buffer.from = function (v, enc, ...rest) {
    if (typeof v !== "string" || !byteText.test(enc)) return from.call(Buffer, v, enc, ...rest);
    const b = Buffer.alloc(v.length);
    for (let i = 0; i < v.length; i++) b[i] = v.charCodeAt(i) & 255;
    return b;
  };
  Buffer.prototype.toString = function (enc, a = 0, z = this.length) {
    if (!byteText.test(enc)) return toString.call(this, enc, a, z);
    let s = "";
    for (let i = a; i < z; i += 4096) s += String.fromCharCode(...this.subarray(i, Math.min(i + 4096, z)));
    return s;
  };
  const bytesOf = (v, enc) => {
    if (v == null) return new Uint8Array(0);
    if (typeof v === "string") return Buffer.from(v, enc || "utf8");
    if (v instanceof ArrayBuffer) return new Uint8Array(v);
    if (ArrayBuffer.isView(v)) return new Uint8Array(v.buffer, v.byteOffset, v.byteLength);
    return Buffer.from(String(v), "utf8");
  };
  const wrap = (u8) => Buffer.from(u8.buffer, u8.byteOffset, u8.byteLength);
  const encOf = (o) => (typeof o === "string" ? o : o && o.encoding) || null;

  // Events.
  class EventEmitter {
    _of(name) {
      if (!Object.prototype.hasOwnProperty.call(this, "_events")) Object.defineProperty(this, "_events", { value: new Map() });
      if (!this._events.has(name)) this._events.set(name, []);
      return this._events.get(name);
    }
    on(name, f) { this._of(name).push(f); return this; }
    addListener(name, f) { return this.on(name, f); }
    prependListener(name, f) { this._of(name).unshift(f); return this; }
    once(name, f) {
      const g = (...a) => { this.off(name, g); return f.apply(this, a); };
      g.listener = f;
      return this.on(name, g);
    }
    off(name, f) {
      const l = this._of(name), i = l.findIndex((g) => g === f || g.listener === f);
      if (i >= 0) l.splice(i, 1);
      return this;
    }
    removeListener(name, f) { return this.off(name, f); }
    removeAllListeners(name) {
      if (name === undefined) this._of(""), this._events.clear();
      else this._of(name).length = 0;
      return this;
    }
    listeners(name) { return this._of(name).slice(); }
    listenerCount(name) { return this._of(name).length; }
    eventNames() { this._of(""); return [...this._events].filter(([, l]) => l.length).map(([n]) => n); }
    setMaxListeners() { return this; }
    emit(name, ...a) {
      const l = this.listeners(name);
      if (!l.length && name === "error") throw a[0];
      for (const f of l) f.apply(this, a);
      return l.length > 0;
    }
  }
  EventEmitter.EventEmitter = EventEmitter;
  EventEmitter.default = EventEmitter;
  define("events", EventEmitter);

  // run calls a handler of the bot's: what goes wrong in one is logged, and
  // the others go on.
  const run = (f, ...a) => {
    try {
      const p = f(...a);
      if (p && typeof p.then === "function") p.then(undefined, native.fail);
    } catch (e) {
      native.fail(e);
    }
  };

  // Files.
  const fsError = (r) => {
    if (r && r.failed) throw Object.assign(new Error(r.code + ": " + r.failed), { code: r.code, path: r.path });
    return r;
  };
  const fsPath = (p) => (p && typeof p === "object" && p.pathname ? decodeURIComponent(p.pathname) : String(p));
  const statOf = (s) => ({
    size: s.size, mtimeMs: s.mtime, mtime: new Date(s.mtime),
    isFile: () => !s.dir, isDirectory: () => s.dir, isSymbolicLink: () => false,
  });
  const sync = {
    readFile(p, o) {
      const b = wrap(fsError(native.read(fsPath(p)))), enc = encOf(o);
      return enc ? b.toString(enc) : b;
    },
    writeFile(p, d, o) { fsError(native.write(fsPath(p), bytesOf(d, encOf(o)), !!(o && o.flag === "a"))); },
    appendFile(p, d, o) { fsError(native.write(fsPath(p), bytesOf(d, encOf(o)), true)); },
    mkdir(p, o) { fsError(native.mkdir(fsPath(p), !!(o && o.recursive))); },
    readdir(p, o) {
      const l = fsError(native.readdir(fsPath(p)));
      if (o && o.withFileTypes) return l.map((e) => ({ name: e.name, isFile: () => !e.dir, isDirectory: () => e.dir }));
      return l.map((e) => e.name);
    },
    stat(p) { return statOf(fsError(native.stat(fsPath(p)))); },
    unlink(p) { fsError(native.remove(fsPath(p), false, false)); },
    rmdir(p, o) { fsError(native.remove(fsPath(p), !!(o && o.recursive), false)); },
    rm(p, o) { fsError(native.remove(fsPath(p), !!(o && o.recursive), !!(o && o.force))); },
    rename(a, b) { fsError(native.rename(fsPath(a), fsPath(b))); },
    copyFile(a, b) { sync.writeFile(b, sync.readFile(a)); },
    access(p) { sync.stat(p); },
  };
  sync.lstat = sync.stat;
  const fs = { promises: {}, constants: { F_OK: 0, R_OK: 4, W_OK: 2, X_OK: 1 } };
  for (const [name, f] of Object.entries(sync)) {
    fs[name + "Sync"] = f;
    fs.promises[name] = async (...a) => f(...a);
    fs[name] = (...a) => {
      const done = a.pop();
      if (typeof done !== "function") throw new TypeError("fs." + name + " takes a callback; use fs." + name + "Sync or fs.promises." + name);
      fs.promises[name](...a).then((v) => done(null, v), done);
    };
  }
  fs.existsSync = (p) => !native.stat(fsPath(p)).failed;
  define("fs", fs);
  define("fs/promises", fs.promises);

  // Paths.
  const sep = native.sep, win = sep === "\\";
  const split = (p) => String(p).split(win ? /[\\/]/ : /\//);
  const rootOf = (p) => (win ? /^(?:[A-Za-z]:[\\/]|[\\/]{1,2})/ : /^\//).exec(p)?.[0] ?? "";
  const path = {
    sep, delimiter: win ? ";" : ":",
    isAbsolute: (p) => rootOf(p) !== "",
    normalize(p) {
      const root = rootOf(p), out = [];
      for (const s of split(p.slice(root.length))) {
        if (s === "" || s === ".") continue;
        if (s === ".." && out.length && out[out.length - 1] !== "..") out.pop();
        else if (s !== ".." || !root) out.push(s);
      }
      return root.replace(/\//g, sep) + out.join(sep) || ".";
    },
    join: (...a) => path.normalize(a.filter((s) => s !== "").join(sep) || "."),
    resolve(...a) {
      let p = "";
      for (const s of [native.dir, ...a]) if (s) p = path.isAbsolute(s) ? s : p + sep + s;
      return path.normalize(p);
    },
    dirname(p) {
      const root = rootOf(p), l = split(p.slice(root.length)).filter(Boolean);
      l.pop();
      return root + l.join(sep) || ".";
    },
    basename(p, ext) {
      const b = split(p).filter(Boolean).pop() ?? "";
      return ext && b !== ext && b.endsWith(ext) ? b.slice(0, -ext.length) : b;
    },
    extname: (p) => /[^.\\/](\.[^.\\/]*)$/.exec(p)?.[1] ?? "",
    relative(a, b) {
      const x = split(path.resolve(a)), y = split(path.resolve(b));
      let i = 0;
      while (i < x.length && i < y.length && x[i] === y[i]) i++;
      return [...x.slice(i).filter(Boolean).map(() => ".."), ...y.slice(i)].join(sep);
    },
    parse(p) {
      const base = path.basename(p), ext = path.extname(p);
      return { root: rootOf(p), dir: path.dirname(p), base, ext, name: ext ? base.slice(0, -ext.length) : base };
    },
    format: (o) => (o.dir ? o.dir + sep : o.root ?? "") + (o.base ?? (o.name ?? "") + (o.ext ?? "")),
  };
  path[win ? "win32" : "posix"] = path;
  define("path", path);

  // The process, the system and other programs.
  const proc = Object.assign(new EventEmitter(), {
    env: native.env, platform: native.platform, arch: native.arch, pid: 0, argv: ["wazzap", native.file], argv0: "wazzap",
    version: "v20.0.0", versions: { node: "20.0.0", goja: "1" },
    cwd: () => native.dir,
    exit: () => native.exit(),
    nextTick: (f, ...a) => { Promise.resolve().then(() => run(f, ...a)); },
    uptime: () => (Date.now() - began) / 1000,
    hrtime: Object.assign(() => { const t = Date.now() - began; return [Math.floor(t / 1000), (t % 1000) * 1e6]; },
      { bigint: () => BigInt(Date.now() - began) * 1000000n }),
    memoryUsage: () => ({ rss: 0, heapTotal: 0, heapUsed: 0, external: 0 }),
    stdout: { write: (s) => { console.log(String(s).replace(/\n$/, "")); return true; } },
    stderr: { write: (s) => { console.error(String(s).replace(/\n$/, "")); return true; } },
  });
  const began = Date.now();
  global.process = proc;
  define("process", proc);
  define("os", {
    platform: () => native.platform, arch: () => native.arch, homedir: () => native.home, tmpdir: () => native.tmp,
    hostname: () => native.host, EOL: win ? "\r\n" : "\n", type: () => native.platform, cpus: () => [], uptime: proc.uptime,
  });
  const command = (shell) => (cmd, ...rest) => {
    const done = typeof rest[rest.length - 1] === "function" ? rest.pop() : null;
    const args = Array.isArray(rest[0]) ? rest.shift() : [];
    const o = rest[0] ?? {};
    const p = native.exec(shell ? "" : String(cmd), shell ? [String(cmd)] : args.map(String), {
      cwd: o.cwd ? fsPath(o.cwd) : "", env: o.env ?? null, timeout: o.timeout ?? 0, input: o.input == null ? null : bytesOf(o.input),
    }).then((r) => {
      const text = (b) => (o.encoding === "buffer" ? wrap(b) : wrap(b).toString(o.encoding ?? "utf8"));
      const out = { stdout: text(r.stdout), stderr: text(r.stderr) };
      if (r.code !== 0) throw Object.assign(new Error("Command failed (" + r.code + "): " + cmd + "\n" + wrap(r.stderr).toString()), { code: r.code }, out);
      return out;
    });
    if (done) p.then((r) => done(null, r.stdout, r.stderr), (e) => done(e, e.stdout ?? "", e.stderr ?? ""));
    return p;
  };
  // exec and execFile give a promise too, so promisify isn't needed.
  define("child_process", { exec: command(true), execFile: command(false) });
  const util = require("util");
  util.promisify = (f) => (...a) => {
    if (f === require("child_process").exec || f === require("child_process").execFile) return f(...a);
    return new Promise((ok, no) => f(...a, (e, v) => (e ? no(e) : ok(v))));
  };
  util.inspect = (v) => native.show(v);
  util.inherits = (a, b) => Object.setPrototypeOf(a.prototype, b.prototype);
  util.types = {};

  // Timers and what browsers have.
  global.global = global;
  global.setImmediate = (f, ...a) => setTimeout(f, 0, ...a);
  global.clearImmediate = clearTimeout;
  global.queueMicrotask = (f) => { Promise.resolve().then(() => run(f)); };
  // A timer that repeats keeps its first id.
  const repeating = new Map();
  let intervals = 0;
  global.setInterval = (f, ms, ...a) => {
    const id = -++intervals;
    const next = () => repeating.set(id, setTimeout(() => { next(); run(f, ...a); }, Math.max(1, ms || 0)));
    next();
    return id;
  };
  const stopTimeout = global.clearTimeout;
  global.clearInterval = global.clearTimeout = (id) => {
    if (repeating.has(id)) { stopTimeout(repeating.get(id)); repeating.delete(id); } else if (id !== undefined && id !== null) stopTimeout(id);
  };
  const wait = (ms, v) => sleep(ms).then(() => v);
  define("timers", { setTimeout, clearTimeout: global.clearTimeout, setInterval: global.setInterval, clearInterval: global.clearInterval, setImmediate: global.setImmediate });
  define("timers/promises", { setTimeout: wait });
  global.atob = (s) => Buffer.from(String(s), "base64").toString("latin1");
  global.btoa = (s) => Buffer.from(String(s), "latin1").toString("base64");
  global.TextEncoder = class TextEncoder { get encoding() { return "utf-8"; } encode(s = "") { return new Uint8Array(bytesOf(String(s))); } };
  global.TextDecoder = class TextDecoder { constructor(e = "utf-8") { this.encoding = e; } decode(b) { return wrap(bytesOf(b)).toString(this.encoding === "utf-8" ? "utf8" : this.encoding); } };
  global.structuredClone = (v) => {
    const seen = new Map();
    const copy = (x) => {
      if (typeof x === "function") throw new TypeError("a function can't be cloned");
      if (x === null || typeof x !== "object") return x;
      if (seen.has(x)) return seen.get(x);
      let y;
      if (x instanceof Date) return new Date(x);
      if (x instanceof RegExp) return new RegExp(x);
      if (x instanceof ArrayBuffer) return x.slice(0);
      if (ArrayBuffer.isView(x)) return x.slice();
      if (x instanceof Map) { seen.set(x, (y = new Map())); x.forEach((a, k) => y.set(copy(k), copy(a))); return y; }
      if (x instanceof Set) { seen.set(x, (y = new Set())); x.forEach((a) => y.add(copy(a))); return y; }
      seen.set(x, (y = Array.isArray(x) ? [] : {}));
      for (const k of Object.keys(x)) y[k] = copy(x[k]);
      return y;
    };
    return copy(v);
  };

  // crypto.
  const hasher = (make) => {
    const parts = [];
    return {
      update(d, enc) { parts.push(Buffer.from(bytesOf(d, enc))); return this; },
      digest(enc) { const b = wrap(make(Buffer.concat(parts))); return enc ? b.toString(enc) : b; },
    };
  };
  const crypto = {
    createHash: (alg) => hasher((b) => native.hash(String(alg), null, b)),
    createHmac: (alg, key) => hasher((b) => native.hash(String(alg), bytesOf(key), b)),
    randomBytes: (n) => wrap(native.random(n)),
    randomInt: (a, b) => { if (b === undefined) [a, b] = [0, a]; return a + Math.floor(Math.random() * (b - a)); },
    getRandomValues(a) { new Uint8Array(a.buffer, a.byteOffset, a.byteLength).set(native.random(a.byteLength)); return a; },
    randomUUID() {
      const b = native.random(16);
      b[6] = (b[6] & 15) | 64;
      b[8] = (b[8] & 63) | 128;
      return wrap(b).toString("hex").replace(/^(.{8})(.{4})(.{4})(.{4})/, "$1-$2-$3-$4-");
    },
  };
  crypto.webcrypto = crypto;
  global.crypto = crypto;
  define("crypto", crypto);

  // fetch.
  class Headers {
    constructor(h) {
      this.m = new Map();
      if (h instanceof Headers) h.forEach((v, k) => this.append(k, v));
      else if (Array.isArray(h)) h.forEach(([k, v]) => this.append(k, v));
      else if (h) Object.entries(h).forEach(([k, v]) => this.append(k, v));
    }
    append(k, v) { k = k.toLowerCase(); this.m.set(k, this.m.has(k) ? this.m.get(k) + ", " + v : String(v)); }
    set(k, v) { this.m.set(k.toLowerCase(), String(v)); }
    get(k) { return this.m.get(k.toLowerCase()) ?? null; }
    has(k) { return this.m.has(k.toLowerCase()); }
    delete(k) { this.m.delete(k.toLowerCase()); }
    forEach(f) { this.m.forEach((v, k) => f(v, k, this)); }
    entries() { return this.m.entries(); }
    keys() { return this.m.keys(); }
    values() { return this.m.values(); }
    [Symbol.iterator]() { return this.m.entries(); }
  }
  class Response {
    constructor(r) {
      Object.assign(this, { status: r.status, statusText: r.statusText, url: r.url, headers: new Headers(r.headers), bodyUsed: false });
      this.ok = r.status >= 200 && r.status < 300;
      Object.defineProperty(this, "_b", { value: r.body });
    }
    async buffer() { this.bodyUsed = true; return wrap(this._b); }
    async bytes() { this.bodyUsed = true; return this._b; }
    async arrayBuffer() { this.bodyUsed = true; return this._b.buffer; }
    async text() { this.bodyUsed = true; return wrap(this._b).toString("utf8"); }
    async json() { return JSON.parse(await this.text()); }
  }
  global.Headers = Headers;
  global.Response = Response;
  global.fetch = async (url, o = {}) => {
    const headers = new Headers(o.headers);
    let body = null;
    if (o.body != null) {
      if (global.URLSearchParams && o.body instanceof URLSearchParams && !headers.has("content-type")) headers.set("content-type", "application/x-www-form-urlencoded");
      else if (typeof o.body === "string" && !headers.has("content-type")) headers.set("content-type", "text/plain;charset=UTF-8");
      body = bytesOf(o.body);
    }
    return new Response(await native.fetch(String(url.href ?? url), (o.method ?? "GET").toUpperCase(), [...headers], body));
  };
  define("node-fetch", Object.assign(global.fetch, { default: global.fetch }));

  // What the bot keeps between runs, in db.json of its folder.
  const dbFile = native.data + sep + "db.json";
  let kept = null;
  const load = () => {
    if (kept) return kept;
    kept = Object.create(null);
    if (fs.existsSync(dbFile)) Object.assign(kept, JSON.parse(fs.readFileSync(dbFile, "utf8")));
    return kept;
  };
  const keep = () => {
    fs.writeFileSync(dbFile + ".new", JSON.stringify(kept));
    fs.renameSync(dbFile + ".new", dbFile);
  };
  global.db = {
    get: (k, or = null) => (k in load() ? kept[k] : or),
    set(k, v) { load()[k] = v; keep(); return v; },
    delete(k) { const had = k in load(); delete kept[k]; keep(); return had; },
    has: (k) => k in load(),
    all: () => ({ ...load() }),
    clear() { kept = Object.create(null); keep(); },
  };

  const download = sock.downloadMedia;
  sock.downloadMedia = async (m) => wrap(await download(m));
  // A contact card as Baileys sends it, with its vCard.
  const sendMessage = sock.sendMessage;
  sock.sendMessage = async (jid, c, o) => {
    if (c && c.contacts && !Array.isArray(c.contacts) && Array.isArray(c.contacts.contacts)) {
      const l = c.contacts.contacts.map((x) => ({ displayName: x.displayName ?? c.contacts.displayName, vcard: x.vcard }));
      return sock.relayMessage(jid, l.length === 1 ? { contactMessage: l[0] } : { contactsArrayMessage: { displayName: c.contacts.displayName, contacts: l } }, o);
    }
    return sendMessage(jid, c, o);
  };

  // Baileys' socket. makeWASocket gives a new one, as reconnecting code
  // expects, and the one it gave before hears no more.
  const base = sock;
  let open = false;
  const socket = () => {
    const s = Object.create(base);
    const ev = new EventEmitter();
    const listen = ev.on;
    ev.on = function (name, f) { native.listen(String(name)); return listen.call(this, name, f); };
    ev.process = (f) => {
      for (const name of events) ev.on(name, (v) => f({ [name]: v }));
      return () => ev.removeAllListeners();
    };
    ev.flush = ev.buffer = () => {};
    ev.createBufferedFunction = (f) => f;
    s.ev = ev;
    s.ws = { close() {}, isOpen: true, on() {} };
    s.end = () => { ev.removeAllListeners(); };
    s.logout = async () => { throw new Error("a bot can't log this account out"); };
    s.presenceSubscribe = async () => null;
    s.requestPairingCode = async () => { throw new Error("this account is linked already"); };
    s.authState = { creds: { registered: true, me: base.user }, keys: {} };
    s.groupFetchAllParticipating = async () => {
      const out = {};
      for (const c of await base.chats()) if (c.group) out[c.id] = await base.groupMetadata(c.id).catch(() => ({ id: c.id, subject: c.name, participants: [] }));
      return out;
    };
    return s;
  };
  const events = ["connection.update", "messages.upsert", "messages.update", "messages.reaction", "presence.update"];
  const main = socket();
  let made = null;
  const makeWASocket = () => {
    if (made) made.ev.removeAllListeners();
    made = socket();
    const mine = made;
    if (open) setTimeout(() => { if (made === mine) deliver(mine, "connection.update", { connection: "open" }); }, 0);
    return made;
  };
  const deliver = (s, name, v) => { for (const f of s.ev.listeners(name)) run(f, v); };

  const content = (m) => {
    for (let i = 0; i < 5 && m; i++) {
      const in_ = m.ephemeralMessage ?? m.viewOnceMessage ?? m.viewOnceMessageV2 ?? m.viewOnceMessageV2Extension ?? m.documentWithCaptionMessage ?? m.editedMessage;
      if (!in_) break;
      m = in_.message;
    }
    return m ?? undefined;
  };
  const user = (jid) => { const [u, server = ""] = String(jid ?? "").split("@"); return { user: u.split(":")[0].split("_")[0], server }; };
  const baileys = {
    __esModule: true, default: makeWASocket, makeWASocket,
    useMultiFileAuthState: async () => ({ state: { creds: { registered: true, me: base.user }, keys: {} }, saveCreds: async () => {} }),
    useSingleFileAuthState: () => ({ state: { creds: { registered: true }, keys: {} }, saveState() {} }),
    fetchLatestBaileysVersion: async () => ({ version: [2, 3000, 0], isLatest: true }),
    fetchLatestWaWebVersion: async () => ({ version: [2, 3000, 0], isLatest: true }),
    makeCacheableSignalKeyStore: (keys) => keys,
    makeInMemoryStore: () => ({ bind() {}, readFromFile() {}, writeToFile() {}, loadMessage: async (jid, id) => ({ key: { remoteJid: jid, id }, message: await base.getMessage({ remoteJid: jid, id }) }) }),
    DisconnectReason: { connectionClosed: 428, connectionLost: 408, connectionReplaced: 440, timedOut: 408, loggedOut: 401, badSession: 500, restartRequired: 515, multideviceMismatch: 411, forbidden: 403, unavailableService: 503 },
    Browsers: { ubuntu: (b) => ["Ubuntu", b, "22"], macOS: (b) => ["Mac OS", b, "14"], windows: (b) => ["Windows", b, "10"], baileys: (b) => ["Baileys", b, "6"], appropriate: (b) => ["WazzapClients", b, "1"] },
    delay: wait,
    normalizeMessageContent: content, extractMessageContent: content,
    getContentType: (m) => m && Object.keys(m).find((k) => (k === "conversation" || k.endsWith("Message") || k.includes("Message")) && k !== "senderKeyDistributionMessage" && k !== "messageContextInfo"),
    jidDecode: (jid) => (jid && String(jid).includes("@") ? user(jid) : undefined),
    jidEncode: (u, server) => u + "@" + server,
    jidNormalizedUser: (jid) => { const u = user(jid); return u.server ? u.user + "@" + (u.server === "c.us" ? "s.whatsapp.net" : u.server) : ""; },
    areJidsSameUser: (a, b) => user(a).user === user(b).user,
    isJidGroup: (j) => !!j?.endsWith("@g.us"), isJidBroadcast: (j) => !!j?.endsWith("@broadcast"), isJidNewsletter: (j) => !!j?.endsWith("@newsletter"),
    isJidStatusBroadcast: (j) => j === "status@broadcast", isLidUser: (j) => !!j?.endsWith("@lid"), isJidUser: (j) => !!j?.endsWith("@s.whatsapp.net"),
    generateMessageID: () => "3EB0" + crypto.randomBytes(9).toString("hex").toUpperCase(),
    downloadMediaMessage: (m, type) => {
      if (type && type !== "buffer") throw new Error('downloadMediaMessage gives a "buffer" only');
      return base.downloadMedia(m);
    },
    S_WHATSAPP_NET: "@s.whatsapp.net", STORIES_JID: "status@broadcast",
    proto: { Message: { fromObject: (o) => o, create: (o) => o }, WebMessageInfo: { fromObject: (o) => o, create: (o) => o } },
  };
  baileys.generateMessageIDV2 = baileys.generateMessageID;
  for (const n of ["baileys", "@whiskeysockets/baileys", "@adiwajshing/baileys"]) define(n, baileys);
  // What Baileys' examples load beside it.
  const pino = () => {
    const l = { level: "silent", child: () => l };
    for (const k of ["trace", "debug", "info"]) l[k] = () => {};
    for (const k of ["warn", "error", "fatal"]) l[k] = (...a) => console.error(...a);
    return l;
  };
  define("pino", Object.assign(pino, { default: pino, pino }));
  class Boom extends Error {
    constructor(m, o = {}) { super(m?.message ?? m); this.isBoom = true; this.data = o.data; this.output = { statusCode: o.statusCode ?? 500, payload: {} }; }
  }
  define("@hapi/boom", { Boom, isBoom: (e) => !!e?.isBoom });
  define("qrcode-terminal", { generate() {} });

  // The bot helper.
  const textOf = (m) => m.text ?? "";
  const context = (m, more) => {
    const to = m.key.remoteJid;
    const whole = (c) => (typeof c === "object" && c !== null ? c : { text: String(c) });
    return Object.assign({
      sock: made ?? main, message: m, key: m.key, text: textOf(m), args: [], command: "", match: null,
      chat: { id: to, name: m.chatName, group: m.isGroup },
      sender: { id: m.key.participant || (m.key.fromMe ? base.user?.id : to), name: m.pushName, me: !!m.key.fromMe },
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
      if (given) p = f(context(given, { args, rest: args.join(" "), vars }), main, require);
      else {
        const module = { exports: {}, filename: file, id: "." };
        p = f(module.exports, require, module, file, dir).then(() => {
          // A file that gives a function, as handlers do, has it called.
          const x = module.exports && module.exports.default !== undefined ? module.exports.default : module.exports;
          return typeof x === "function" && !/^class\b/.test(String(x)) ? x(main, helper) : undefined;
        });
      }
      p.then(done, failed);
    },
    emit(name, v) {
      if (name === "connection.update") {
        if (v.connection === "open") open = true;
        if (v.connection === "close") {
          open = false;
          v.lastDisconnect = { error: new Boom("Connection lost", { statusCode: 408 }), date: new Date() };
        }
      }
      const to = made;
      deliver(main, name, v);
      if (to) deliver(to, name, v);
      if (name === "messages.upsert" && v.type === "notify") v.messages.forEach(handle);
    },
    context,
  };
})
