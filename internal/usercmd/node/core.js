// What every script has besides JavaScript's own, commands too: Buffer's
// missing pieces, events, timers, crypto and what browsers have. $ is shared
// by the files here; $.native is what Go gives (free.go, native.go).
(function ($) {
  "use strict";
  const { native, global, define, require } = $;
  const Buffer = global.Buffer;
  // The encodings the engine's Buffer doesn't have.
  const byteText = /^(latin1|binary|ascii)$/i, url64 = /^base64url$/i;
  const { from } = Buffer, { toString } = Buffer.prototype;
  Buffer.from = function (v, enc, ...rest) {
    if (typeof v === "string" && url64.test(enc)) return from.call(Buffer, v.replace(/-/g, "+").replace(/_/g, "/"), "base64");
    // What JSON.stringify makes of a Buffer.
    if (v && v.type === "Buffer" && v.data !== undefined) return typeof v.data === "string" ? from.call(Buffer, v.data, "base64") : from.call(Buffer, v.data);
    if (v instanceof Uint8Array && !Buffer.isBuffer(v)) { const b = Buffer.alloc(v.length); b.set(v); return b; }
    if (typeof v !== "string" || !byteText.test(enc)) return from.call(Buffer, v, enc, ...rest);
    const b = Buffer.alloc(v.length);
    for (let i = 0; i < v.length; i++) b[i] = v.charCodeAt(i) & 255;
    return b;
  };
  Buffer.isBuffer ??= (b) => b instanceof Buffer;
  Buffer.byteLength ??= (v, enc) => Buffer.from(v, enc).length;
  Buffer.allocUnsafe ??= Buffer.alloc;
  Buffer.isEncoding ??= (e) => /^(utf-?8|hex|base64|base64url|latin1|binary|ascii|utf16le|ucs2)$/i.test(e);
  Buffer.concat ??= (l, n) => {
    const b = Buffer.alloc(n ?? l.reduce((s, x) => s + x.length, 0));
    let i = 0;
    for (const x of l) { b.set(i + x.length > b.length ? x.subarray(0, b.length - i) : x, i); i += x.length; }
    return b;
  };
  Buffer.compare ??= (a, b) => {
    for (let i = 0; i < Math.min(a.length, b.length); i++) if (a[i] !== b[i]) return a[i] < b[i] ? -1 : 1;
    return Math.sign(a.length - b.length);
  };
  const own = {
    toString(enc, a = 0, z = this.length) {
      if (url64.test(enc)) return toString.call(this, "base64", a, z).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
      if (!byteText.test(enc)) return toString.call(this, enc, a, z);
      let s = "";
      for (let i = a; i < z; i += 4096) s += String.fromCharCode(...this.subarray(i, Math.min(i + 4096, z)));
      return s;
    },
    equals(b) { return Buffer.compare(this, b) === 0; },
    copy(to, at = 0, a = 0, z = this.length) { const p = this.subarray(a, Math.min(z, a + to.length - at)); to.set(p, at); return p.length; },
    toJSON() { return { type: "Buffer", data: Array.from(this) }; },
  };
  Buffer.prototype.toString = own.toString;
  for (const k of ["equals", "copy", "toJSON"]) Buffer.prototype[k] ??= own[k];
  // slice shares the bytes, and stays a Buffer.
  const { subarray } = Uint8Array.prototype;
  Buffer.prototype.slice = Buffer.prototype.subarray = function (a, z) {
    const p = subarray.call(this, a, z);
    return Buffer.isBuffer(p) ? p : from.call(Buffer, p.buffer, p.byteOffset, p.byteLength);
  };
  const indexOf = Buffer.prototype.indexOf;
  Buffer.prototype.indexOf = function (v, at = 0, enc) {
    if (typeof v === "number") return indexOf ? indexOf.call(this, v, at) : Array.prototype.indexOf.call(this, v, at);
    const x = typeof v === "string" ? Buffer.from(v, enc) : v;
    outer: for (let i = at; i <= this.length - x.length; i++) {
      for (let j = 0; j < x.length; j++) if (this[i + j] !== x[j]) continue outer;
      return i;
    }
    return -1;
  };
  Buffer.prototype.includes = function (v, at, enc) { return this.indexOf(v, at, enc) >= 0; };

  const bytesOf = (v, enc) => {
    if (v == null) return new Uint8Array(0);
    if (typeof v === "string") return Buffer.from(v, enc || "utf8");
    if (v instanceof ArrayBuffer) return new Uint8Array(v);
    if (ArrayBuffer.isView(v)) return new Uint8Array(v.buffer, v.byteOffset, v.byteLength);
    if (Array.isArray(v) || v.type === "Buffer") return Buffer.from(v);
    return Buffer.from(String(v), "utf8");
  };
  const wrap = (u8) => from.call(Buffer, u8.buffer, u8.byteOffset, u8.byteLength);
  const hidden = (o, name, d) => Object.defineProperty(o, name, { configurable: true, enumerable: false, ...d });

  // Baileys' 64-bit numbers have toNumber, and since version 7 it names
  // people with objects that have an id, where it had only their jid. Both
  // work on the plain values here.
  hidden(Number.prototype, "toNumber", { value: function () { return +this; }, writable: true });
  hidden(String.prototype, "id", { get() { return this.includes("@") ? String(this) : undefined; } });

  // Events.
  class EventEmitter {
    _of(name) {
      if (!Object.prototype.hasOwnProperty.call(this, "_events")) hidden(this, "_events", { value: new Map(), writable: true });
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
    rawListeners(name) { return this.listeners(name); }
    listenerCount(name) { return this._of(name).length; }
    eventNames() { this._of(""); return [...this._events].filter(([, l]) => l.length).map(([n]) => n); }
    setMaxListeners() { return this; }
    getMaxListeners() { return 0; }
    emit(name, ...a) {
      const l = this.listeners(name);
      if (!l.length && name === "error") throw a[0];
      for (const f of l) f.apply(this, a);
      return l.length > 0;
    }
  }
  EventEmitter.EventEmitter = EventEmitter;
  EventEmitter.default = EventEmitter;
  EventEmitter.defaultMaxListeners = 0;
  EventEmitter.once = (e, name) => new Promise((ok, no) => {
    const bad = (x) => { e.off(name, good); no(x); };
    const good = (...a) => { e.off("error", bad); ok(a); };
    e.once(name, good);
    if (name !== "error") e.once("error", bad);
  });
  define("events", EventEmitter);

  // run calls a handler of the script's: what goes wrong in one is logged,
  // and the others go on.
  const run = (f, ...a) => {
    try {
      const p = f(...a);
      if (p && typeof p.then === "function") p.then(undefined, native.fail);
    } catch (e) {
      native.fail(e);
    }
  };

  const util = require("util");
  util.promisify = (f) => {
    if (f[util.promisify.custom]) return f[util.promisify.custom];
    return (...a) => new Promise((ok, no) => f(...a, (e, v) => (e ? no(e) : ok(v))));
  };
  util.promisify.custom = Symbol.for("nodejs.util.promisify.custom");
  util.callbackify = (f) => (...a) => { const cb = a.pop(); f(...a).then((v) => cb(null, v), cb); };
  util.inspect = (v) => native.show(v);
  util.inspect.custom = Symbol.for("nodejs.util.inspect.custom");
  util.inherits = (a, b) => { a.super_ = b; Object.setPrototypeOf(a.prototype, b.prototype); };
  util.deprecate = (f) => f;
  util.isDeepStrictEqual = (a, b) => native.show(a) === native.show(b);
  util.types = { isPromise: (p) => p instanceof Promise, isDate: (d) => d instanceof Date, isRegExp: (r) => r instanceof RegExp, isUint8Array: (u) => u instanceof Uint8Array };
  util.stripVTControlCharacters = (s) => String(s).replace(/\x1b\[[0-9;]*m/g, "");

  // Timers and what browsers have.
  global.global = global.globalThis ?? global;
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
  // Node's timers are objects: timer.unref() is often called on one.
  for (const k of ["unref", "ref"]) hidden(Number.prototype, k, { value: function () { return this; }, writable: true });
  hidden(Number.prototype, "hasRef", { value: () => true, writable: true });
  const wait = (ms, v) => sleep(ms).then(() => v);
  define("timers", { setTimeout, clearTimeout: global.clearTimeout, setInterval: global.setInterval, clearInterval: global.clearInterval, setImmediate: global.setImmediate });
  define("timers/promises", { setTimeout: wait, setImmediate: (v) => wait(0, v) });
  global.atob = (s) => Buffer.from(String(s), "base64").toString("latin1");
  global.btoa = (s) => Buffer.from(String(s), "latin1").toString("base64");
  global.TextEncoder = class TextEncoder { get encoding() { return "utf-8"; } encode(s = "") { return new Uint8Array(bytesOf(String(s))); } };
  global.TextDecoder = class TextDecoder { constructor(e = "utf-8") { this.encoding = e; } decode(b) { return wrap(bytesOf(b)).toString(/^utf-?8$/i.test(this.encoding) ? "utf8" : this.encoding); } };
  define("string_decoder", { StringDecoder: class { constructor(e) { this.e = e; } write(b) { return wrap(bytesOf(b)).toString(this.e ?? "utf8"); } end(b) { return b ? this.write(b) : ""; } } });
  const began = Date.now();
  const performance = { now: () => Date.now() - began, timeOrigin: began, mark() {}, measure() {} };
  global.performance ??= performance;
  define("perf_hooks", { performance });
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
      if (Buffer.isBuffer(x)) return Buffer.from(x);
      if (ArrayBuffer.isView(x)) return x.slice();
      if (x instanceof Map) { seen.set(x, (y = new Map())); x.forEach((a, k) => y.set(copy(k), copy(a))); return y; }
      if (x instanceof Set) { seen.set(x, (y = new Set())); x.forEach((a) => y.add(copy(a))); return y; }
      seen.set(x, (y = Array.isArray(x) ? [] : {}));
      for (const k of Object.keys(x)) y[k] = copy(x[k]);
      return y;
    };
    return copy(v);
  };
  class DOMException extends Error { constructor(m, name = "Error") { super(m); this.name = name; } }
  global.DOMException ??= DOMException;
  class AbortSignal extends EventEmitter {
    constructor() { super(); this.aborted = false; this.reason = undefined; this.onabort = null; }
    addEventListener(n, f, o) { if (o?.once) this.once(n, f); else this.on(n, f); }
    removeEventListener(n, f) { this.off(n, f); }
    dispatchEvent() { return true; }
    throwIfAborted() { if (this.aborted) throw this.reason; }
    static abort(why) { const s = new AbortSignal(); stop(s, why); return s; }
    static timeout(ms) { const s = new AbortSignal(); setTimeout(() => stop(s, new DOMException("The operation was aborted due to timeout", "TimeoutError")), ms); return s; }
    static any(l) { const s = new AbortSignal(); for (const x of l) { if (x.aborted) stop(s, x.reason); else x.on("abort", () => stop(s, x.reason)); } return s; }
  }
  const stop = (s, why) => {
    if (s.aborted) return;
    s.aborted = true;
    s.reason = why ?? new DOMException("This operation was aborted", "AbortError");
    s.onabort?.({ type: "abort" });
    s.emit("abort", { type: "abort", target: s });
  };
  global.AbortSignal = AbortSignal;
  global.AbortController = class AbortController { constructor() { this.signal = new AbortSignal(); } abort(why) { stop(this.signal, why); } };
  class Blob {
    constructor(parts = [], o = {}) { hidden(this, "_b", { value: Buffer.concat([...parts].map((p) => Buffer.from(p instanceof Blob ? p._b : bytesOf(p)))) }); this.type = o.type ?? ""; }
    get size() { return this._b.length; }
    async arrayBuffer() { const b = this._b; return b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength); }
    async bytes() { return new Uint8Array(this._b); }
    async text() { return this._b.toString("utf8"); }
    slice(a, z, type) { return new Blob([this._b.subarray(a, z)], { type }); }
    stream() { return $.stream.Readable.from([this._b]); }
  }
  global.Blob = Blob;
  global.File = class File extends Blob { constructor(parts, name, o) { super(parts, o); this.name = name; this.lastModified = Date.now(); } };
  class FormData {
    constructor() { hidden(this, "_l", { value: [] }); }
    append(k, v, name) { this._l.push([String(k), v, name]); }
    set(k, v, name) { this.delete(k); this.append(k, v, name); }
    get(k) { return this._l.find((x) => x[0] === k)?.[1] ?? null; }
    getAll(k) { return this._l.filter((x) => x[0] === k).map((x) => x[1]); }
    has(k) { return this._l.some((x) => x[0] === k); }
    delete(k) { for (let i = this._l.length - 1; i >= 0; i--) if (this._l[i][0] === k) this._l.splice(i, 1); }
    entries() { return this._l.map(([k, v]) => [k, v])[Symbol.iterator](); }
    forEach(f) { for (const [k, v] of this._l) f(v, k, this); }
    [Symbol.iterator]() { return this.entries(); }
  }
  global.FormData = FormData;
  // multipart writes a form as a request's body: parts are { name, value,
  // filename, type }, a value text or bytes.
  $.multipart = (parts, boundary = "----wazzap" + Math.random().toString(16).slice(2)) => {
    const out = [];
    for (const p of parts) {
      let h = "--" + boundary + '\r\nContent-Disposition: form-data; name="' + p.name + '"';
      if (p.filename) h += '; filename="' + p.filename + '"';
      if (p.filename || p.type) h += "\r\nContent-Type: " + (p.type || "application/octet-stream");
      out.push(Buffer.from(h + "\r\n\r\n"), Buffer.from(bytesOf(p.value)), Buffer.from("\r\n"));
    }
    out.push(Buffer.from("--" + boundary + "--\r\n"));
    return { body: Buffer.concat(out), type: "multipart/form-data; boundary=" + boundary };
  };
  $.formParts = (f) => f._l.map(([name, v, filename]) => (v instanceof Blob ? { name, value: v._b, filename: filename ?? v.name ?? "blob", type: v.type } : { name, value: String(v) }));

  // crypto.
  const hasher = (make) => {
    const parts = [];
    return {
      update(d, enc) { parts.push(Buffer.from(bytesOf(d, enc))); return this; },
      digest(enc) { const b = wrap(make(Buffer.concat(parts))); return enc && enc !== "buffer" ? b.toString(enc) : b; },
      copy() { const h = hasher(make); parts.forEach((p) => h.update(p)); return h; },
    };
  };
  const cipher = (back) => (alg, key, iv, o) => {
    const parts = [];
    let tag, aad;
    const c = {
      update(d, enc, out) { parts.push(Buffer.from(bytesOf(d, enc))); return out ? "" : Buffer.alloc(0); },
      final(out) {
        const r = native.cipher(String(alg), bytesOf(key), bytesOf(iv), Buffer.concat(parts), back, tag ?? null, aad ?? null, c.pad !== false);
        tag = r.tag ? wrap(r.tag) : tag;
        const b = wrap(r.data);
        return out ? b.toString(out) : b;
      },
      setAutoPadding(on = true) { c.pad = on; return c; },
      setAAD(d) { aad = bytesOf(d); return c; },
      getAuthTag: () => tag,
      setAuthTag(t) { tag = bytesOf(t); return c; },
    };
    if (o?.authTagLength) c.tagLength = o.authTagLength;
    return c;
  };
  const hmac = (alg, key, d) => wrap(native.hash(alg, bytesOf(key), bytesOf(d)));
  const pbkdf2Sync = (pw, salt, n, len, alg = "sha1") => wrap(native.pbkdf2(bytesOf(pw), bytesOf(salt), n, len, alg));
  const hkdfSync = (alg, key, salt, info, len) => {
    const size = hmac(alg, "", "").length;
    const prk = hmac(alg, salt?.length ? salt : Buffer.alloc(size), key), out = [];
    for (let i = 1, t = Buffer.alloc(0); out.length * size < len; i++) out.push((t = hmac(alg, prk, Buffer.concat([t, Buffer.from(bytesOf(info)), Buffer.from([i])]))));
    return Buffer.concat(out).subarray(0, len);
  };
  const randomBytes = (n, cb) => { const b = wrap(native.random(n)); if (cb) { setTimeout(() => cb(null, b), 0); return undefined; } return b; };
  const crypto = {
    createHash: (alg) => hasher((b) => native.hash(String(alg), null, b)),
    createHmac: (alg, key) => hasher((b) => native.hash(String(alg), bytesOf(key), b)),
    getHashes: () => ["md5", "sha1", "sha256", "sha384", "sha512"],
    createCipheriv: cipher(false), createDecipheriv: cipher(true),
    pbkdf2Sync, pbkdf2: (pw, salt, n, len, alg, cb) => { const b = pbkdf2Sync(pw, salt, n, len, alg); setTimeout(() => cb(null, b), 0); },
    hkdfSync,
    timingSafeEqual: (a, b) => Buffer.compare(bytesOf(a), bytesOf(b)) === 0,
    randomBytes,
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
  crypto.subtle = { digest: async (alg, d) => { const b = native.hash(String(alg.name ?? alg), null, bytesOf(d)); return b.buffer; } };
  global.crypto = crypto;
  define("crypto", crypto);

  class AssertionError extends Error { constructor(m) { super(m ?? "The expression evaluated to a falsy value"); this.name = "AssertionError"; this.code = "ERR_ASSERTION"; } }
  const assert = (v, m) => { if (!v) throw m instanceof Error ? m : new AssertionError(m); };
  Object.assign(assert, { ok: assert, AssertionError, equal: (a, b, m) => assert(a == b, m), strictEqual: (a, b, m) => assert(Object.is(a, b), m),
    notStrictEqual: (a, b, m) => assert(!Object.is(a, b), m), deepStrictEqual: (a, b, m) => assert(util.isDeepStrictEqual(a, b), m), fail: (m) => assert(false, m) });
  assert.deepEqual = assert.deepStrictEqual;
  define("assert", assert);
  define("querystring", {
    parse: (s) => { const o = {}; for (const [k, v] of new URLSearchParams(s)) o[k] = k in o ? [].concat(o[k], v) : v; return o; },
    stringify: (o) => Object.entries(o ?? {}).flatMap(([k, v]) => [].concat(v).map((x) => encodeURIComponent(k) + "=" + encodeURIComponent(x ?? ""))).join("&"),
    escape: encodeURIComponent, unescape: decodeURIComponent,
  });
  Object.assign($, { Buffer, bytesOf, wrap, hidden, EventEmitter, run, util, wait, began, crypto, hkdfSync, Blob, FormData });
})
