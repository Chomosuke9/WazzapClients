// What bots for Baileys load beside it most, made small: enough for what
// they do with each. The real package goes first when the bot's folder has
// it (node_modules).
(function ($) {
  "use strict";
  const { global, define, Buffer, bytesOf, wrap, native, EventEmitter, run, places } = $;
  const weak = (name, x) => define(name, x, true);

  // axios.
  const lower = (o) => Object.fromEntries(Object.entries(o ?? {}).map(([k, v]) => [k.toLowerCase(), v]));
  class AxiosError extends Error {
    constructor(m, code, config, request, response) { super(m); Object.assign(this, { name: "AxiosError", isAxiosError: true, code, config, request, response, status: response?.status }); }
    toJSON() { return { message: this.message, name: this.name, code: this.code, status: this.status }; }
  }
  const query = (o) => {
    if (o instanceof URLSearchParams) return String(o);
    const out = [];
    const add = (k, v) => {
      if (v === undefined || v === null) return;
      if (Array.isArray(v)) v.forEach((x) => add(k + "[]", x));
      else if (v instanceof Date) add(k, v.toISOString());
      else if (typeof v === "object") Object.entries(v).forEach(([x, y]) => add(k + "[" + x + "]", y));
      else out.push(encodeURIComponent(k).replace(/%5B/g, "[").replace(/%5D/g, "]") + "=" + encodeURIComponent(v));
    };
    Object.entries(o ?? {}).forEach(([k, v]) => add(k, v));
    return out.join("&");
  };
  const hooks = () => { const l = []; return { l, use(ok, no) { l.push([ok, no]); return l.length - 1; }, eject(i) { l[i] = null; }, clear() { l.length = 0; } }; };
  const axiosWith = (defaults) => {
    const interceptors = { request: hooks(), response: hooks() };
    const send = async (c) => {
      let url = c.url ?? "";
      if (c.baseURL && !/^[a-z][a-z\d+.-]*:/i.test(url)) url = c.baseURL.replace(/\/+$/, "") + (url ? "/" + url.replace(/^\/+/, "") : "");
      const q = c.paramsSerializer ? (c.paramsSerializer.serialize ?? c.paramsSerializer)(c.params) : query(c.params);
      if (q) url += (url.includes("?") ? "&" : "?") + q;
      const headers = new $.Headers({ accept: "application/json, text/plain, */*", ...c.headers });
      if (c.auth) headers.set("authorization", "Basic " + Buffer.from(c.auth.username + ":" + (c.auth.password ?? "")).toString("base64"));
      let d = c.data;
      const plain = d && typeof d === "object" && [Object.prototype, null].includes(Object.getPrototypeOf(d)) || Array.isArray(d);
      if (c.transformRequest) for (const f of [].concat(c.transformRequest)) d = f(d, headers);
      else if (plain && /x-www-form-urlencoded/i.test(headers.get("content-type") ?? "")) d = new URLSearchParams(query(d));
      else if (plain && /multipart\/form-data/i.test(headers.get("content-type") ?? "")) { const f = new $.FormData(); Object.entries(d).forEach(([k, v]) => f.append(k, v)); headers.delete("content-type"); d = f; }
      else if (plain || typeof d === "number" || typeof d === "boolean") { d = JSON.stringify(d); if (!headers.has("content-type")) headers.set("content-type", "application/json"); }
      else if (typeof d === "string" && !headers.has("content-type")) headers.set("content-type", "application/x-www-form-urlencoded");
      let r;
      const body = await $.bodyOf(d, headers);
      const redirect = c.maxRedirects === 0 ? "manual" : "follow";
      try { r = await $.request(url, c.method, headers, body, { timeout: c.timeout, redirect, signal: c.signal, insecure: c.httpsAgent?.options?.rejectUnauthorized === false }); } catch (e) {
        if (c.signal?.aborted) throw Object.assign(new AxiosError("canceled", "ERR_CANCELED", c), { name: "CanceledError", __CANCEL__: true });
        throw new AxiosError(/deadline|timeout/i.test(e.message) ? "timeout of " + c.timeout + "ms exceeded" : e.message, /deadline|timeout/i.test(e.message) ? "ECONNABORTED" : /no such host/.test(e.message) ? "ENOTFOUND" : "ERR_NETWORK", c, {});
      }
      const b = wrap(r.body);
      let data;
      switch (c.responseType) {
        case "arraybuffer": data = b; break;
        case "stream": data = $.Readable.from([b]); break;
        case "blob": data = new $.Blob([b]); break;
        default: data = b.toString(c.responseEncoding ?? "utf8"); if (c.responseType !== "text" && !c.transformResponse) try { data = JSON.parse(data); } catch { /* text */ }
      }
      if (c.transformResponse) for (const f of [].concat(c.transformResponse)) data = f(data);
      const res = { data, status: r.status, statusText: r.statusText, headers: headersOf(r.headers), config: c, request: { res: { responseUrl: r.url }, responseURL: r.url, path: url } };
      const good = c.validateStatus === undefined ? r.status >= 200 && r.status < 300 : c.validateStatus === null || c.validateStatus(r.status);
      if (!good) throw new AxiosError("Request failed with status code " + r.status, r.status < 500 ? "ERR_BAD_REQUEST" : "ERR_BAD_RESPONSE", c, res.request, res);
      return res;
    };
    const headersOf = (l) => { const h = new $.Headers(l), o = Object.fromEntries(h); if (h.has("set-cookie")) o["set-cookie"] = h.getSetCookie(); return Object.defineProperty(o, "get", { value: (k) => h.get(k), enumerable: false }); };
    const axios = (a, b) => {
      const c = { method: "get", ...axios.defaults, ...(typeof a === "string" ? { ...b, url: a } : a) };
      const { common, get, post, ...rest } = axios.defaults.headers ?? {};
      c.headers = { ...rest, ...common, ...(c.method.toLowerCase() === "post" ? post : get), ...(c.headers ?? {}) };
      let p = Promise.resolve(c);
      for (const h of [...interceptors.request.l].reverse()) if (h) p = p.then(...h);
      p = p.then(send);
      for (const h of interceptors.response.l) if (h) p = p.then(...h);
      return p;
    };
    axios.defaults = { headers: { common: {}, get: {}, post: {} }, ...defaults };
    axios.request = axios;
    axios.interceptors = interceptors;
    for (const m of ["get", "delete", "head", "options"]) axios[m] = (url, c) => axios({ ...c, url, method: m });
    for (const m of ["post", "put", "patch"]) {
      axios[m] = (url, data, c) => axios({ ...c, url, data, method: m });
      axios[m + "Form"] = (url, data, c) => axios({ ...c, url, data, method: m, headers: { "content-type": "multipart/form-data", ...lower(c?.headers) } });
    }
    axios.getUri = (c) => c.url + (c.params ? "?" + query(c.params) : "");
    return axios;
  };
  const axios = axiosWith({});
  Object.assign(axios, { create: (d = {}) => Object.assign(axiosWith({ ...d, headers: { common: {}, get: {}, post: {}, ...d.headers } }), { create: axios.create }), all: (l) => Promise.all(l), spread: (f) => (a) => f(...a),
    isAxiosError: (e) => !!e?.isAxiosError, isCancel: (e) => !!e?.__CANCEL__, AxiosError, Axios: class {},
    CancelToken: { source: () => { const a = new AbortController(); return { token: a.signal, cancel: (m) => a.abort(m) }; } } });
  axios.default = axios;
  weak("axios", axios);

  // chalk, and others that color what's printed: the log has no colors.
  const plainColor = () => {
    const f = (...a) => a.map(String).join(" ");
    const p = new Proxy(f, { get: (t, k) => (k === "level" ? 0 : k === "supportsColor" ? false : ["hex", "rgb", "bgHex", "bgRgb", "keyword", "bgKeyword", "ansi256", "bgAnsi256"].includes(k) ? () => p : k === "default" || k === "Instance" || typeof k !== "string" || !(k in t) ? (k === "then" ? undefined : k === "Instance" ? function () { return p; } : p) : t[k]) });
    return p;
  };
  const chalk = plainColor();
  for (const n of ["chalk", "colors", "colors/safe", "picocolors", "kleur", "ansi-colors"]) weak(n, chalk);
  const gradient = () => Object.assign((s) => s, { multiline: (s) => s });
  weak("gradient-string", Object.assign(gradient, Object.fromEntries(["rainbow", "pastel", "atlas", "cristal", "teen", "mind", "morning", "vice", "passion", "fruit", "instagram", "retro", "summer"].map((k) => [k, gradient()]))));
  const figlet = (s, o, cb) => (cb ?? o)(null, String(s));
  weak("figlet", Object.assign(figlet, { text: figlet, textSync: (s) => String(s) }));
  weak("cfonts", { say: (s) => console.log(String(s)), render: (s) => ({ string: String(s) }) });
  const boxen = (s) => String(s);
  weak("boxen", Object.assign(boxen, { default: boxen }));
  const spinner = (o) => { const t = { text: typeof o === "string" ? o : o?.text ?? "", start(s) { if (s) t.text = s; return t; }, stop() { return t; }, clear() { return t; } }; for (const k of ["succeed", "fail", "warn", "info"]) t[k] = (s) => { console.log(s ?? t.text); return t; }; return t; };
  weak("ora", Object.assign(spinner, { default: spinner }));
  weak("qrcode-terminal", { generate(q, o, cb) { (typeof o === "function" ? o : cb)?.(""); }, setErrorLevel() {} });

  // node-cache.
  class NodeCache extends EventEmitter {
    constructor(o = {}) { super(); this.options = o; this.data = {}; this.stats = { hits: 0, misses: 0, keys: 0 }; }
    _live(k) { const x = this.data[k]; if (x && x.t && x.t < Date.now()) { delete this.data[k]; this.emit("expired", k, x.v); return undefined; } return x; }
    set(k, v, ttl) { ttl = ttl ?? this.options.stdTTL ?? 0; this.data[k] = { v: this.options.useClones === false || typeof v === "function" ? v : $.global.structuredClone(v), t: ttl > 0 ? Date.now() + ttl * 1000 : 0 }; this.emit("set", k, v); return true; }
    mset(l) { l.forEach((x) => this.set(x.key, x.val, x.ttl)); return true; }
    get(k) { const x = this._live(k); this.stats[x ? "hits" : "misses"]++; return x?.v; }
    mget(l) { return Object.fromEntries(l.filter((k) => this.has(k)).map((k) => [k, this.get(k)])); }
    take(k) { const v = this.get(k); this.del(k); return v; }
    has(k) { return !!this._live(k); }
    del(k) { let n = 0; for (const x of [].concat(k)) if (this._live(x)) { const { v } = this.data[x]; delete this.data[x]; this.emit("del", x, v); n++; } return n; }
    ttl(k, s) { const x = this._live(k); if (!x) return false; x.t = s > 0 ? Date.now() + s * 1000 : 0; return true; }
    getTtl(k) { return this._live(k)?.t; }
    keys() { return Object.keys(this.data).filter((k) => this._live(k)); }
    getStats() { return { ...this.stats, keys: this.keys().length }; }
    flushAll() { this.data = {}; this.emit("flush"); }
    close() {}
  }
  NodeCache.default = NodeCache.NodeCache = NodeCache;
  weak("node-cache", NodeCache);
  weak("@cacheable/node-cache", NodeCache);

  // form-data.
  class NodeForm extends $.Readable {
    constructor() { super(); this.parts = []; this.boundary = "----wazzap" + Buffer.from(native.random(8)).toString("hex"); }
    append(name, value, o) {
      const f = typeof o === "string" ? { filename: o } : o ?? {};
      this.parts.push({ name, value, filename: f.filename ?? (value?.path ? String(value.path).split(/[\\/]/).pop() : value instanceof Uint8Array ? "file" : undefined), type: f.contentType });
    }
    async whole() { const l = []; for (const p of this.parts) l.push({ ...p, value: typeof p.value?.pipe === "function" ? await $.collect(p.value) : p.value }); return $.multipart(l, this.boundary).body; }
    getBuffer() { return $.multipart(this.parts, this.boundary).body; }
    getBoundary() { return this.boundary; }
    getHeaders(h) { return { ...h, "content-type": "multipart/form-data; boundary=" + this.boundary }; }
    getLengthSync() { return this.getBuffer().length; }
    getLength(cb) { this.whole().then((b) => cb(null, b.length), cb); }
    pipe(to) { this.whole().then((b) => { this.push(b); this.push(null); }, (e) => this.emit("error", e)); return super.pipe(to); }
    submit(url, cb) { this.whole().then((body) => global.fetch(url, { method: "POST", headers: this.getHeaders(), body })).then((r) => cb?.(null, r), cb); }
  }
  NodeForm.default = NodeForm;
  weak("form-data", NodeForm);

  // file-type and mime-types.
  const kinds = [["ffd8ff", "jpg", "image/jpeg"], ["89504e470d0a1a0a", "png", "image/png"], ["47494638", "gif", "image/gif"], ["25504446", "pdf", "application/pdf"], ["4f676753", "ogg", "audio/ogg"], ["494433", "mp3", "audio/mpeg"], ["fffb", "mp3", "audio/mpeg"], ["fff3", "mp3", "audio/mpeg"], ["1a45dfa3", "webm", "video/webm"], ["526172211a07", "rar", "application/x-rar-compressed"], ["377abcaf271c", "7z", "application/x-7z-compressed"], ["1f8b", "gz", "application/gzip"], ["664c6143", "flac", "audio/x-flac"], ["424d", "bmp", "image/bmp"], ["d0cf11e0", "cfb", "application/x-cfb"], ["7f454c46", "elf", "application/x-elf"], ["4d5a", "exe", "application/x-msdownload"]];
  const kindOf = (d) => {
    const b = wrap(bytesOf(d)), hex = b.subarray(0, 16).toString("hex"), at = (i, s) => b.subarray(i, i + s.length).toString("latin1") === s;
    if (at(0, "RIFF")) return at(8, "WEBP") ? { ext: "webp", mime: "image/webp" } : at(8, "WAVE") ? { ext: "wav", mime: "audio/vnd.wave" } : { ext: "avi", mime: "video/vnd.avi" };
    if (at(4, "ftyp")) { const s = b.subarray(8, 12).toString("latin1"); return s.startsWith("M4A") ? { ext: "m4a", mime: "audio/x-m4a" } : s === "qt  " ? { ext: "mov", mime: "video/quicktime" } : s.startsWith("3g") ? { ext: "3gp", mime: "video/3gpp" } : /hei|mif/.test(s) ? { ext: "heic", mime: "image/heic" } : { ext: "mp4", mime: "video/mp4" }; }
    if (hex.startsWith("504b0304")) {
      const s = b.subarray(0, 4000).toString("latin1");
      const office = [["word/", "docx", "wordprocessingml.document"], ["xl/", "xlsx", "spreadsheetml.sheet"], ["ppt/", "pptx", "presentationml.presentation"]].find((x) => s.includes(x[0]));
      if (office) return { ext: office[1], mime: "application/vnd.openxmlformats-officedocument." + office[2] };
      return s.includes("AndroidManifest") ? { ext: "apk", mime: "application/vnd.android.package-archive" } : { ext: "zip", mime: "application/zip" };
    }
    const k = kinds.find((x) => hex.startsWith(x[0]));
    return k && { ext: k[1], mime: k[2] };
  };
  const fileType = { fromBuffer: async (b) => kindOf(b), fileTypeFromBuffer: async (b) => kindOf(b), fromFile: async (p) => kindOf($.fs.readFileSync(p)), fileTypeFromFile: async (p) => kindOf($.fs.readFileSync(p)), fromStream: async (s) => kindOf(await $.collect(s)), fileTypeFromStream: async (s) => kindOf(await $.collect(s)) };
  weak("file-type", Object.assign({ default: fileType }, fileType));
  const mimes = { jpg: "image/jpeg", jpeg: "image/jpeg", png: "image/png", gif: "image/gif", webp: "image/webp", svg: "image/svg+xml", bmp: "image/bmp", ico: "image/vnd.microsoft.icon", heic: "image/heic", mp4: "video/mp4", mkv: "video/x-matroska", webm: "video/webm", mov: "video/quicktime", avi: "video/x-msvideo", "3gp": "video/3gpp", mp3: "audio/mpeg", m4a: "audio/mp4", ogg: "audio/ogg", opus: "audio/ogg", oga: "audio/ogg", wav: "audio/wav", flac: "audio/x-flac", aac: "audio/aac", pdf: "application/pdf", zip: "application/zip", rar: "application/vnd.rar", "7z": "application/x-7z-compressed", gz: "application/gzip", tar: "application/x-tar", apk: "application/vnd.android.package-archive", exe: "application/x-msdownload", json: "application/json", js: "text/javascript", css: "text/css", html: "text/html", htm: "text/html", txt: "text/plain", csv: "text/csv", md: "text/markdown", xml: "application/xml", doc: "application/msword", docx: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", xls: "application/vnd.ms-excel", xlsx: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", ppt: "application/vnd.ms-powerpoint", pptx: "application/vnd.openxmlformats-officedocument.presentationml.presentation" };
  const extOf = (p) => String(p).toLowerCase().split(/[./\\]/).pop();
  const lookup = (p) => mimes[extOf(p)] ?? false;
  const extension = (t) => { t = String(t).split(";")[0].trim().toLowerCase(); return Object.keys(mimes).find((k) => mimes[k] === t) ?? false; };
  weak("mime-types", { lookup, extension, contentType: (p) => (p.includes("/") ? p : lookup(p)), charset: () => "UTF-8", types: mimes });
  weak("mime", { getType: (p) => lookup(p) || null, getExtension: (t) => extension(t) || null, lookup });

  // moment and moment-timezone, for dates in chat messages.
  const unitMs = { millisecond: 1, second: 1e3, minute: 6e4, hour: 36e5, day: 864e5, week: 6048e5 };
  const unitOf = (u = "millisecond") => ({ ms: "millisecond", s: "second", m: "minute", h: "hour", d: "day", D: "day", w: "week", M: "month", Q: "quarter", y: "year", date: "day", isoWeek: "week" })[u] ?? String(u).toLowerCase().replace(/s$/, "");
  const two = (n, l = 2) => String(Math.abs(n)).padStart(l, "0");
  const nth = (n) => n + (n % 100 > 10 && n % 100 < 14 ? "th" : ["th", "st", "nd", "rd"][n % 10] ?? "th");
  let locale = "en", home = "";
  const words = { id: { long: ["dalam ", "", "", " yang lalu"], s: "beberapa detik", m: "semenit", mm: " menit", h: "sejam", hh: " jam", d: "sehari", dd: " hari", M: "sebulan", MM: " bulan", y: "setahun", yy: " tahun" }, en: { long: ["in ", "", "", " ago"], s: "a few seconds", m: "a minute", mm: " minutes", h: "an hour", hh: " hours", d: "a day", dd: " days", M: "a month", MM: " months", y: "a year", yy: " years" } };
  const longDates = { en: { LT: "h:mm A", LTS: "h:mm:ss A", L: "MM/DD/YYYY", LL: "MMMM D, YYYY", LLL: "MMMM D, YYYY h:mm A", LLLL: "dddd, MMMM D, YYYY h:mm A" }, id: { LT: "HH.mm", LTS: "HH.mm.ss", L: "DD/MM/YYYY", LL: "D MMMM YYYY", LLL: "D MMMM YYYY [pukul] HH.mm", LLLL: "dddd, D MMMM YYYY [pukul] HH.mm" } };
  const spoken = (ms, l, suffix) => {
    const w = words[l] ?? words.en, a = Math.abs(ms), r = Math.round;
    const s = r(a / 1e3), m = r(a / 6e4), h = r(a / 36e5), d = r(a / 864e5), M = r(d / 30.4), y = r(d / 365);
    const t = s < 45 ? w.s : m <= 1 ? w.m : m < 45 ? m + w.mm : h <= 1 ? w.h : h < 22 ? h + w.hh : d <= 1 ? w.d : d < 26 ? d + w.dd : M <= 1 ? w.M : d < 320 ? M + w.MM : y <= 1 ? w.y : y + w.yy;
    return !suffix ? t : ms > 0 ? w.long[0] + t : t + w.long[3];
  };
  const utc = (y, M = 0, d = 1, h = 0, m = 0, s = 0, ms = 0) => { const x = new Date(Date.UTC(2000, 0, 1, h, m, s, ms)); x.setUTCFullYear(y, M, d); return +x; };
  // A wall clock's time in a zone, as an instant.
  const instant = (wall, zone) => { const a = wall - native.zone(zone, wall).offset * 1000; return wall - native.zone(zone, a).offset * 1000; };
  class Moment {
    constructor(t, zone, l) { this._t = t; this._z = zone; this._l = l ?? locale; }
    get _x() { return this._wall ??= new Date(this._t + native.zone(this._z, this._t).offset * 1000); }
    _set(t) { this._t = t; this._wall = undefined; return this; }
    _by(f) { const x = new Date(+this._x); f(x); return this._set(instant(+x, this._z)); }
    clone() { return new Moment(this._t, this._z, this._l); }
    tz(z) { if (z === undefined) return this._z; if (!native.zone(z, 0)) console.warn("moment: there's no time zone " + z); else { this._z = z; this._wall = undefined; } return this; }
    utc() { return this.tz("UTC"); }
    local() { this._z = ""; this._wall = undefined; return this; }
    utcOffset(n) { if (n === undefined) return native.zone(this._z, this._t).offset / 60; const h = typeof n === "string" ? parseInt(n, 10) : Math.abs(n) < 16 ? n : n / 60; return this.tz("Etc/GMT" + (h > 0 ? "-" : "+") + Math.abs(h)); }
    locale(l) { if (l === undefined) return this._l; this._l = [].concat(l)[0].slice(0, 2); return this; }
    lang(l) { return this.locale(l); }
    isValid() { return !Number.isNaN(this._t); }
    format(f = "YYYY-MM-DDTHH:mm:ssZ") {
      if (!this.isValid()) return "Invalid date";
      const x = this._x, z = native.zone(this._z, this._t), p = places[this._l] ?? places.en, h = x.getUTCHours(), dow = x.getUTCDay(), M = x.getUTCMonth(), D = x.getUTCDate(), Y = x.getUTCFullYear();
      const off = (c) => (z.offset < 0 ? "-" : "+") + two(Math.trunc(z.offset / 3600)) + c + two(Math.trunc((z.offset % 3600) / 60));
      f = f.replace(/\[[^\]]*\]|\bL{1,4}T?S?\b/g, (s) => (longDates[this._l] ?? longDates.en)[s] ?? s);
      const part = { YYYY: () => Y, YY: () => two(Y % 100), Y: () => Y, Q: () => Math.floor(M / 3) + 1, MMMM: () => p.months[M], MMM: () => p.month?.[M] ?? p.months[M].slice(0, 3), MM: () => two(M + 1), Mo: () => nth(M + 1), M: () => M + 1,
        DDDD: () => two(this.dayOfYear(), 3), DDD: () => this.dayOfYear(), DD: () => two(D), Do: () => (this._l === "id" ? D : nth(D)), D: () => D, dddd: () => p.days[dow], ddd: () => p.days[dow].slice(0, 3), dd: () => p.days[dow].slice(0, 2), d: () => dow, E: () => dow || 7, e: () => dow,
        ww: () => two(this.isoWeek()), w: () => this.isoWeek(), WW: () => two(this.isoWeek()), W: () => this.isoWeek(), HH: () => two(h), H: () => h, hh: () => two(h % 12 || 12), h: () => h % 12 || 12, kk: () => two(h || 24), k: () => h || 24, mm: () => two(x.getUTCMinutes()), m: () => x.getUTCMinutes(), ss: () => two(x.getUTCSeconds()), s: () => x.getUTCSeconds(),
        SSS: () => two(x.getUTCMilliseconds(), 3), SS: () => two(Math.floor(x.getUTCMilliseconds() / 10)), S: () => Math.floor(x.getUTCMilliseconds() / 100), A: () => (this._l === "id" ? (h < 11 ? "pagi" : h < 15 ? "siang" : h < 19 ? "sore" : "malam") : h < 12 ? "AM" : "PM"), a: () => (this._l === "id" ? (h < 11 ? "pagi" : h < 15 ? "siang" : h < 19 ? "sore" : "malam") : h < 12 ? "am" : "pm"),
        ZZ: () => off(""), Z: () => off(":"), zz: () => z.name, z: () => z.name, X: () => Math.floor(this._t / 1000), x: () => this._t };
      return f.replace(/\[([^\]]*)\]|YYYY|YY|Y|Q|MMMM|MMM|MM|Mo|M|DDDD|DDD|DD|Do|D|dddd|ddd|dd|d|E|e|ww|w|WW|W|HH|H|hh|h|kk|k|mm|m|ss|s|SSS|SS|S|A|a|ZZ|Z|zz|z|X|x/g, (s, raw) => (raw !== undefined ? raw : String(part[s]())));
    }
    add(n, u, sign = 1) {
      if (n instanceof Duration) return this._set(this._t + sign * n.ms);
      if (n && typeof n === "object") { for (const [k, v] of Object.entries(n)) this.add(v, k, sign); return this; }
      n = Number(n) * sign;
      u = unitOf(u);
      if (u === "quarter") { u = "month"; n *= 3; }
      if (u === "year") { u = "month"; n *= 12; }
      if (u === "month") return this._by((x) => { const d = x.getUTCDate(); x.setUTCDate(1); x.setUTCMonth(x.getUTCMonth() + n); x.setUTCDate(Math.min(d, new Date(utc(x.getUTCFullYear(), x.getUTCMonth() + 1, 0)).getUTCDate())); });
      if (u === "day" || u === "week") return this._by((x) => x.setUTCDate(x.getUTCDate() + n * (u === "week" ? 7 : 1)));
      return this._set(this._t + n * unitMs[u]);
    }
    subtract(n, u) { return this.add(n, u, -1); }
    startOf(u) {
      const iso = u === "isoWeek";
      u = unitOf(u);
      return this._by((x) => {
        if (u === "year") x.setUTCMonth(0, 1);
        if (u === "quarter") x.setUTCMonth(Math.floor(x.getUTCMonth() / 3) * 3, 1);
        if (u === "month") x.setUTCDate(1);
        if (u === "week") x.setUTCDate(x.getUTCDate() - (iso || this._l === "id" ? (x.getUTCDay() + 6) % 7 : x.getUTCDay()));
        if (["year", "quarter", "month", "week", "day"].includes(u)) x.setUTCHours(0, 0, 0, 0);
        if (u === "hour") x.setUTCMinutes(0, 0, 0);
        if (u === "minute") x.setUTCSeconds(0, 0);
        if (u === "second") x.setUTCMilliseconds(0);
      });
    }
    endOf(u) { return this.startOf(u).add(1, u === "isoWeek" ? "week" : u)._shift(-1); }
    _shift(ms) { return this._set(this._t + ms); }
    diff(o, u, exact) {
      o = moment(o);
      u = unitOf(u);
      let n;
      if (["month", "quarter", "year"].includes(u)) {
        const a = this._x, b = new Date(o._t + native.zone(this._z, o._t).offset * 1000);
        n = (a.getUTCFullYear() - b.getUTCFullYear()) * 12 + a.getUTCMonth() - b.getUTCMonth();
        const at = o.clone().tz(this._z || native.zone("", 0).zone).add(n, "month");
        const next = o.clone().tz(this._z || native.zone("", 0).zone).add(n + (this._t < at._t ? -1 : 1), "month");
        n += (this._t - at._t) / Math.abs(next._t - at._t);
        n /= u === "year" ? 12 : u === "quarter" ? 3 : 1;
      } else n = (this._t - o._t) / unitMs[u];
      return exact ? n : Math.trunc(n) + 0;
    }
    from(o, bare) { return spoken(this._t - moment(o)._t, this._l, !bare); }
    fromNow(bare) { return this.from(Date.now(), bare); }
    to(o, bare) { return spoken(moment(o)._t - this._t, this._l, !bare); }
    toNow(bare) { return this.to(Date.now(), bare); }
    calendar() { return this.format("LLL"); }
    isBefore(o, u) { return u ? +this.clone().endOf(u) < +moment(o) : this._t < +moment(o); }
    isAfter(o, u) { return u ? +this.clone().startOf(u) > +moment(o) : this._t > +moment(o); }
    isSame(o, u) { return u ? +this.clone().startOf(u) === +moment(o).clone().tz(this._z || native.zone("", 0).zone).startOf(u) : this._t === +moment(o); }
    isSameOrBefore(o, u) { return this.isSame(o, u) || this.isBefore(o, u); }
    isSameOrAfter(o, u) { return this.isSame(o, u) || this.isAfter(o, u); }
    isBetween(a, b) { return this.isAfter(a) && this.isBefore(b); }
    dayOfYear() { return Math.floor((+this._x - utc(this._x.getUTCFullYear())) / 864e5) + 1; }
    isoWeek() { const x = new Date(+this._x); x.setUTCHours(0, 0, 0, 0); x.setUTCDate(x.getUTCDate() + 4 - (x.getUTCDay() || 7)); return Math.ceil(((+x - utc(x.getUTCFullYear())) / 864e5 + 1) / 7); }
    week() { return this.isoWeek(); }
    isoWeekday() { return this._x.getUTCDay() || 7; }
    daysInMonth() { return new Date(utc(this._x.getUTCFullYear(), this._x.getUTCMonth() + 1, 0)).getUTCDate(); }
    get(u) { return this[{ day: "date" }[unitOf(u)] ?? unitOf(u)](); }
    set(u, v) { if (typeof u === "object") { for (const [k, x] of Object.entries(u)) this.set(k, x); return this; } return this[{ day: u.startsWith("date") || u === "D" ? "date" : "day" }[unitOf(u)] ?? unitOf(u)](v); }
    unix() { return Math.floor(this._t / 1000); }
    valueOf() { return this._t; }
    toDate() { return new Date(this._t); }
    toISOString() { return this.toDate().toISOString(); }
    toJSON() { return this.toISOString(); }
    toString() { return this.format("ddd MMM DD YYYY HH:mm:ss [GMT]ZZ"); }
    toObject() { const x = this._x; return { years: x.getUTCFullYear(), months: x.getUTCMonth(), date: x.getUTCDate(), hours: x.getUTCHours(), minutes: x.getUTCMinutes(), seconds: x.getUTCSeconds(), milliseconds: x.getUTCMilliseconds() }; }
  }
  for (const [name, field] of [["year", "FullYear"], ["month", "Month"], ["date", "Date"], ["hour", "Hours"], ["minute", "Minutes"], ["second", "Seconds"], ["millisecond", "Milliseconds"]]) {
    Moment.prototype[name] = Moment.prototype[name + "s"] = function (v) { return v === undefined ? this._x["getUTC" + field]() : this._by((x) => x["setUTC" + field](v)); };
  }
  Moment.prototype.dates = undefined;
  Moment.prototype.day = Moment.prototype.weekday = Moment.prototype.days = function (v) { return v === undefined ? this._x.getUTCDay() : this.add(v - this._x.getUTCDay(), "day"); };
  // parse reads a date's text, by a format when there's one.
  const parse = (s, f, zone) => {
    if (Array.isArray(f)) { for (const x of f) { const t = parse(s, x, zone); if (!Number.isNaN(t)) return t; } return NaN; }
    if (f) {
      const v = {}, keys = [];
      const re = f.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replace(/YYYY|YY|MMMM|MMM|MM|M|DD|D|HH|H|hh|h|mm|m|ss|s|SSS|A|a|X|x/g, (k) => { keys.push(k); return { YYYY: "(\\d{4})", MMMM: "([\\p{L}]+)", MMM: "([\\p{L}]+)", A: "(am|pm)", a: "(am|pm)", SSS: "(\\d{3})", X: "(\\d+)", x: "(\\d+)" }[k] ?? "(\\d{1,2})"; });
      const m = new RegExp("^\\s*" + re, "iu").exec(s);
      if (!m) return NaN;
      keys.forEach((k, i) => { v[k[0] === "D" ? "D" : k] = m[i + 1]; });
      if (v.X) return Number(v.X) * 1000;
      if (v.x) return Number(v.x);
      const now = new Date(Date.now() + native.zone(zone, Date.now()).offset * 1000), name = v.MMMM ?? v.MMM;
      let M = name ? Object.values(places).map((p) => p.months.findIndex((n) => n.toLowerCase().startsWith(name.toLowerCase().slice(0, 3)))).find((i) => i >= 0) : (v.MM ?? v.M) !== undefined ? (v.MM ?? v.M) - 1 : undefined;
      const Y = v.YYYY ?? (v.YY && 2000 + +v.YY) ?? now.getUTCFullYear(), timeOnly = v.D === undefined && M === undefined && !v.YYYY;
      M ??= timeOnly ? now.getUTCMonth() : 0;
      let h = +(v.HH ?? v.H ?? v.hh ?? v.h ?? 0);
      const half = (v.A ?? v.a)?.toLowerCase();
      if (half) h = (h % 12) + (half === "pm" ? 12 : 0);
      return instant(utc(+Y, M, +(v.D ?? (timeOnly ? now.getUTCDate() : 1)), h, +(v.mm ?? v.m ?? 0), +(v.ss ?? v.s ?? 0), +(v.SSS ?? 0)), zone);
    }
    const m = /^(\d{4})-(\d\d)(?:-(\d\d))?(?:[T ](\d\d):?(\d\d)?(?::?(\d\d)(?:\.(\d{1,3})\d*)?)?)?$/.exec(s.trim());
    if (m) return instant(utc(+m[1], m[2] - 1, +(m[3] ?? 1), +(m[4] ?? 0), +(m[5] ?? 0), +(m[6] ?? 0), +(m[7] ?? "0").padEnd(3, "0")), zone);
    return +new Date(s);
  };
  const timeOf = (v, f, zone) => {
    if (v === undefined) return Date.now();
    if (v === null) return NaN;
    if (v instanceof Moment) return v._t;
    if (Array.isArray(v)) return instant(utc(...v), zone);
    if (typeof v === "string") return parse(v, f, zone);
    if (typeof v === "object" && !(v instanceof Date)) return instant(utc(v.year ?? v.years ?? new Date().getFullYear(), v.month ?? v.months ?? 0, v.day ?? v.date ?? 1, v.hour ?? v.hours ?? 0, v.minute ?? v.minutes ?? 0, v.second ?? v.seconds ?? 0), zone);
    return +v;
  };
  const moment = (v, f) => new Moment(timeOf(v, typeof f === "string" || Array.isArray(f) ? f : undefined, v instanceof Moment ? v._z : home), v instanceof Moment ? v._z : home, v instanceof Moment ? v._l : undefined);
  class Duration {
    constructor(n, u) { this._l = locale; this.ms = typeof n === "object" && n ? (n instanceof Duration ? n.ms : Object.entries(n).reduce((s, [k, v]) => s + v * (unitMs[unitOf(k)] ?? (unitOf(k) === "year" ? 365 : 30) * 864e5), 0)) : typeof n === "string" && n.includes(":") ? n.split(":").reduce((s, x) => s * 60 + +x, 0) * 1000 * (n.split(":").length === 2 ? 60 : 1) : Number(n) * (unitMs[unitOf(u)] ?? (unitOf(u) === "year" ? 365 : 30) * 864e5); }
    asMilliseconds() { return this.ms; } asSeconds() { return this.ms / 1e3; } asMinutes() { return this.ms / 6e4; } asHours() { return this.ms / 36e5; } asDays() { return this.ms / 864e5; } asWeeks() { return this.ms / 6048e5; } asMonths() { return this.ms / (864e5 * 30.436875); } asYears() { return this.ms / (864e5 * 365.2425); }
    milliseconds() { return this.ms % 1e3; } seconds() { return Math.trunc(this.ms / 1e3) % 60; } minutes() { return Math.trunc(this.ms / 6e4) % 60; } hours() { return Math.trunc(this.ms / 36e5) % 24; }
    days() { return Math.trunc(this.ms / 864e5) % 30; } months() { return Math.trunc(this.asMonths()) % 12; } years() { return Math.trunc(this.asYears()); }
    locale(l) { this._l = l; return this; }
    humanize(suffix) { return spoken(this.ms, this._l, suffix); }
    add(n, u) { this.ms += new Duration(n, u).ms; return this; }
    subtract(n, u) { this.ms -= new Duration(n, u).ms; return this; }
    valueOf() { return this.ms; }
    toISOString() { return "PT" + this.ms / 1e3 + "S"; }
  }
  Object.assign(moment, {
    utc: (v, f) => new Moment(timeOf(v, f, "UTC"), "UTC"), unix: (s) => moment(s * 1000), duration: (n, u) => new Duration(n, u), isMoment: (m) => m instanceof Moment, isDuration: (d) => d instanceof Duration, isDate: (d) => d instanceof Date,
    locale: (l) => { if (l) locale = [].concat(l)[0].slice(0, 2); return locale; }, now: () => Date.now(), max: (...l) => l.flat().reduce((a, b) => (+a > +b ? a : b)), min: (...l) => l.flat().reduce((a, b) => (+a < +b ? a : b)),
    months: () => (places[locale] ?? places.en).months, weekdays: () => (places[locale] ?? places.en).days, updateLocale() {}, defineLocale() {}, suppressDeprecationWarnings: true, ISO_8601: undefined,
    tz: Object.assign((...a) => { const z = a.pop(); if (!native.zone(z, 0)) throw new Error("Moment Timezone has no data for " + z); return new Moment(a[0] instanceof Moment ? a[0]._t : timeOf(a[0], a[1], z), z); }, { setDefault: (z) => { home = z ?? ""; return moment; }, guess: () => native.zone("", Date.now()).zone, names: () => ["Asia/Jakarta", "Asia/Makassar", "Asia/Jayapura", "UTC"], zone: (z) => (native.zone(z, 0) ? { name: z } : null) }),
  });
  moment.lang = moment.locale;
  moment.default = moment;
  weak("moment", moment);
  weak("moment-timezone", moment);
  weak("moment-timezone/moment-timezone", moment);
  weak("moment/locale/id", moment);

  // node-cron and node-schedule: what a pattern's five or six fields say.
  const names = "jan feb mar apr may jun jul aug sep oct nov dec".split(" "), dayNames = "sun mon tue wed thu fri sat".split(" ");
  const field = (s, lo, hi, list) => {
    const set = new Set();
    for (let part of String(s).toLowerCase().split(",")) {
      let step = 1;
      if (part.includes("/")) { const [a, b] = part.split("/"); part = a; step = +b; }
      const n = (x) => { const i = list?.indexOf(x.slice(0, 3)) ?? -1; return i >= 0 ? i + lo : +x; };
      let [a, b] = part === "*" || part === "?" ? [lo, hi] : part.includes("-") ? part.split("-").map(n) : [n(part), step > 1 ? hi : n(part)];
      if ([a, b, step].some(Number.isNaN) || step < 1) throw new Error(s + " isn't a cron field");
      for (let i = a; i <= b; i += step) set.add(i);
    }
    return set;
  };
  const cronOf = (p) => {
    let f = p.trim().split(/\s+/);
    f = { "@hourly": "0 * * * *", "@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@weekly": "0 0 * * 0", "@monthly": "0 0 1 * *", "@yearly": "0 0 1 1 *" }[f[0]]?.split(" ") ?? f;
    if (f.length === 5) f = ["0", ...f];
    if (f.length !== 6) throw new Error(p + " isn't a cron pattern");
    const days = field(f[5], 0, 7, dayNames);
    if (days.has(7)) days.add(0);
    return { s: field(f[0], 0, 59), m: field(f[1], 0, 59), h: field(f[2], 0, 23), D: field(f[3], 1, 31), M: field(f[4], 1, 12, names), d: days, any: [f[3] === "*", f[5] === "*"] };
  };
  const due = (c, x) => {
    const D = c.D.has(x.getUTCDate()), d = c.d.has(x.getUTCDay());
    return c.s.has(x.getUTCSeconds()) && c.m.has(x.getUTCMinutes()) && c.h.has(x.getUTCHours()) && c.M.has(x.getUTCMonth() + 1) && (c.any[0] || c.any[1] ? D && d : D || d);
  };
  // Every second is looked at once, those a busy moment skipped too.
  const clock = (test, f, o = {}) => {
    const zone = o.timezone ?? o.timeZone ?? o.tz ?? "";
    let at = Math.floor(Date.now() / 1000), id = null;
    const job = new EventEmitter();
    const look = () => {
      const now = Math.floor(Date.now() / 1000);
      for (at = Math.max(at, now - 60); at < now;) if (test(new Date(++at * 1000 + native.zone(zone, at * 1000).offset * 1000))) { run(f, new Date(at * 1000)); job.emit("run"); }
    };
    Object.assign(job, { start() { if (id === null) { at = Math.floor(Date.now() / 1000); id = setInterval(look, 500); } return job; }, stop() { clearInterval(id); id = null; return job; }, destroy: () => job.stop(), cancel: () => { job.stop(); return true; }, now: () => run(f, new Date()), getStatus: () => (id === null ? "stopped" : "scheduled") });
    if (o.scheduled !== false) job.start();
    return job;
  };
  const cron = {
    schedule: (p, f, o) => { const c = cronOf(p); return clock((x) => due(c, x), f, o); }, createTask: (p, f, o) => cron.schedule(p, f, { ...o, scheduled: false }),
    validate: (p) => { try { cronOf(p); return true; } catch { return false; } }, getTasks: () => new Map(),
  };
  weak("node-cron", Object.assign({ default: cron }, cron));
  class CronJob { constructor(p, f, _, start, zone) { if (typeof p === "object") [p, f, start, zone] = [p.cronTime, p.onTick, p.start, p.timeZone]; const j = cron.schedule(p, f, { scheduled: !!start, timezone: zone }); return j; } }
  weak("cron", { CronJob, job: (...a) => new CronJob(...a) });
  weak("node-schedule", { scheduleJob: (...a) => {
    if (typeof a[1] !== "function") a.shift(); // a name
    const [when, f] = a;
    if (when instanceof Date) { const id = setTimeout(() => run(f, when), Math.max(0, when - Date.now())); return { cancel: () => { clearTimeout(id); return true; } }; }
    if (typeof when === "string") return cron.schedule(when, f);
    const c = { ...when.rule ? { ...cronOf(when.rule) } : {}, tz: when.tz }, has = (v, n) => v === undefined || v === null || (Array.isArray(v) ? v.includes(n) : v === n);
    if (when.rule) return clock((x) => due(c, x), f, { tz: when.tz });
    return clock((x) => has(when.second ?? 0, x.getUTCSeconds()) && has(when.minute, x.getUTCMinutes()) && has(when.hour, x.getUTCHours()) && has(when.date, x.getUTCDate()) && has(when.month, x.getUTCMonth()) && has(when.dayOfWeek, x.getUTCDay()), f, { tz: when.tz });
  }, RecurrenceRule: class {}, Range: function (a, b, s = 1) { const l = []; for (let i = a; i <= b; i += s) l.push(i); return l; }, scheduledJobs: {}, gracefulShutdown: async () => {} });

  // dotenv, uuid, nanoid, and others of a few lines.
  const dotenv = {
    parse: (s) => { const o = {}; for (const l of String(s).split(/\r?\n/)) { const m = /^\s*(?:export\s+)?([\w.-]+)\s*=\s*(.*?)\s*$/.exec(l); if (m && !l.trim().startsWith("#")) { let v = m[2]; const q = /^(['"`])([\s\S]*)\1/.exec(v); v = q ? (q[1] === '"' ? q[2].replace(/\\n/g, "\n") : q[2]) : v.replace(/\s+#.*$/, ""); o[m[1]] = v; } } return o; },
    config: (o = {}) => { try { const parsed = dotenv.parse($.fs.readFileSync(o.path ?? ".env", "utf8")); for (const [k, v] of Object.entries(parsed)) if (o.override || !(k in $.proc.env)) $.proc.env[k] = v; return { parsed }; } catch (error) { return { error, parsed: {} }; } },
  };
  weak("dotenv", Object.assign({ default: dotenv }, dotenv));
  weak("dotenv/config", dotenv);
  const v4 = () => global.crypto.randomUUID();
  weak("uuid", { v4, v1: v4, v7: v4, validate: (s) => /^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i.test(s) });
  const nanoid = (n = 21) => Array.from(native.random(n), (b) => "useandom-26T198340PX75pxJACKVERYMINDBUSHWOLF_GQZbfghjklqvwyzrict"[b & 63]).join("");
  weak("nanoid", { nanoid });
  weak("ms", (v) => { if (typeof v === "number") { const [n, u] = v >= 864e5 ? [864e5, "d"] : v >= 36e5 ? [36e5, "h"] : v >= 6e4 ? [6e4, "m"] : v >= 1e3 ? [1e3, "s"] : [1, "ms"]; return Math.round(v / n) + u; } const m = /^(-?[\d.]+)\s*([a-z]*)$/i.exec(v); return m ? m[1] * ({ s: 1e3, m: 6e4, h: 36e5, d: 864e5, w: 6048e5, y: 31557600e3 }[m[2][0]?.toLowerCase() === "m" && /^ms|^mil/i.test(m[2]) ? "" : m[2][0]?.toLowerCase()] ?? 1) : undefined; });
  const human = (ms) => { const s = Math.floor(ms / 1000), l = [[Math.floor(s / 86400), "day"], [Math.floor(s / 3600) % 24, "hour"], [Math.floor(s / 60) % 60, "minute"], [s % 60, "second"]].filter((x) => x[0]).map(([n, u]) => n + " " + u + (n === 1 ? "" : "s")); return l.join(", ") || "0 seconds"; };
  weak("humanize-duration", human);
  weak("parse-ms", (ms) => ({ days: Math.floor(ms / 864e5), hours: Math.floor(ms / 36e5) % 24, minutes: Math.floor(ms / 6e4) % 60, seconds: Math.floor(ms / 1e3) % 60, milliseconds: Math.floor(ms) % 1000 }));
  weak("async-mutex", { Mutex: class { constructor() { this.p = Promise.resolve(); } acquire() { let free; const next = new Promise((ok) => { free = ok; }), got = this.p.then(() => free); this.p = this.p.then(() => next); return got; } async runExclusive(f) { const free = await this.acquire(); try { return await f(); } finally { free(); } } } });
  const loadFile = (f, or) => { try { return JSON.parse($.fs.readFileSync(f, "utf8")); } catch { return or; } };
  class JSONFile { constructor(f) { this.f = f; } async read() { return loadFile(this.f, null); } async write(d) { $.fs.writeFileSync(this.f, JSON.stringify(d, null, 2)); } }
  class Low { constructor(a, d = null) { this.adapter = a; this.data = d; } async read() { this.data = (await this.adapter.read()) ?? this.data; } async write() { await this.adapter.write(this.data); } }
  weak("lowdb", { Low, JSONFile, Memory: class { async read() { return null; } async write() {} } });
  weak("lowdb/node", { JSONFile, JSONFilePreset: async (f, d) => { const db = new Low(new JSONFile(f), d); await db.read(); return db; } });

  // express, as bots use it: to answer that they're up.
  const router = () => {
    const l = [];
    const add = (method, path, fs_, whole) => {
      const keys = [];
      const re = path instanceof RegExp ? path : new RegExp("^" + path.replace(/\/$/, "").replace(/[.+^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*").replace(/:(\w+)/g, (_, k) => { keys.push(k); return "([^/]+)"; }) + (whole ? "/?$" : "(?=/|$)"), "i");
      l.push({ method, re, keys, fs: fs_.flat(), base: whole ? "" : path.replace(/\/$/, "") });
    };
    const app = (q, s, out) => {
      let i = 0;
      const path = q.path;
      const next = (e) => {
        while (i < l.length) {
          const x = l[i++], m = x.re.exec(q.path);
          if (!m || x.method && x.method !== q.method && !(x.method === "GET" && q.method === "HEAD")) continue;
          q.params = { ...q.params, ...Object.fromEntries(x.keys.map((k, n) => [k, decodeURIComponent(m[n + 1])])) };
          let n = 0;
          const each = (err) => {
            q.path = path;
            const f = x.fs[n++];
            if (!f) return next(err);
            if (!!err !== (f.length === 4)) return each(err);
            if (x.base) q.path = path.slice(x.base.length) || "/";
            try { const p = err ? f(err, q, s, each) : f(q, s, each); p?.catch?.(each); return p; } catch (bad) { return each(bad); }
          };
          return each(e);
        }
        return out(e);
      };
      return next();
    };
    app.use = (p, ...f) => { if (typeof p === "function") [p, f] = ["/", [p, ...f]]; add(null, p, f, false); return app; };
    for (const m of ["get", "post", "put", "delete", "patch", "head", "options"]) app[m] = (p, ...f) => { if (m === "get" && !f.length) return app.settings?.[p]; add(m.toUpperCase(), p, f, true); return app; };
    app.all = (p, ...f) => { add(null, p, f, true); return app; };
    return app;
  };
  const express = () => {
    const app = router();
    app.settings = {};
    app.set = (k, v) => { app.settings[k] = v; return app; };
    app.enable = app.disable = () => app;
    const answer = (q, s) => {
      const u = new URL(q.url, "http://x");
      Object.assign(q, { path: decodeURIComponent(u.pathname), query: Object.fromEntries(u.searchParams), params: {}, ip: q.socket.remoteAddress, hostname: q.headers.host, protocol: "http", get: (k) => q.headers[k.toLowerCase()], originalUrl: q.url });
      Object.assign(s, {
        status(c) { s.statusCode = c; return s; }, set(k, v) { if (typeof k === "object") Object.entries(k).forEach(([a, b]) => s.setHeader(a, b)); else s.setHeader(k, v); return s; }, type(t) { s.setHeader("content-type", t.includes("/") ? t : mimes[t] ?? t); return s; },
        json(v) { if (!s.hasHeader("content-type")) s.setHeader("content-type", "application/json; charset=utf-8"); s.end(JSON.stringify(v, null, app.settings["json spaces"])); return s; },
        send(v) { if (v instanceof Uint8Array) { if (!s.hasHeader("content-type")) s.setHeader("content-type", "application/octet-stream"); s.end(v); } else if (v !== null && typeof v === "object") s.json(v); else { if (!s.hasHeader("content-type")) s.setHeader("content-type", "text/html; charset=utf-8"); s.end(String(v ?? "")); } return s; },
        sendStatus: (c) => s.status(c).send($.http.STATUS_CODES[c] ?? String(c)), redirect(c, to) { if (typeof c === "string") [c, to] = [302, c]; s.statusCode = c; s.setHeader("location", to); s.end(); },
        sendFile(p, o) { p = o?.root ? $.path.join(o.root, p) : p; if (!s.hasHeader("content-type")) s.setHeader("content-type", lookup(p) || "application/octet-stream"); s.end($.fs.readFileSync(p)); }, locals: {},
      });
      s.header = s.set;
      app(q, s, (e) => { if (s.headersSent) return; if (e) { native.fail(e); s.status(500).send("Internal Server Error"); } else s.status(404).send("Cannot " + q.method + " " + q.path); });
    };
    app.listen = (...a) => $.http.createServer(answer).listen(...a);
    app.handler = answer;
    return app;
  };
  const reads = (test, f) => (o) => (q, s, next) => { if (q.body !== undefined || !test.test(q.headers["content-type"] ?? "")) { q.body ??= {}; next(); return; } $.collect(q).then((b) => { q.body = b.length ? f(b, o) : {}; next(); }, next); };
  Object.assign(express, { default: express, Router: router, json: reads(/json/i, (b) => JSON.parse(b.toString())), urlencoded: reads(/urlencoded/i, (b) => Object.fromEntries(new URLSearchParams(b.toString()))), text: reads(/^text/i, (b) => b.toString()), raw: reads(/./, (b) => b),
    static: (dir) => (q, s, next) => { const p = $.path.join(dir, $.path.normalize("/" + q.path)), f = $.fs.statSync(p, { throwIfNoEntry: false })?.isDirectory() ? $.path.join(p, "index.html") : p; if (q.method === "GET" && $.fs.existsSync(f)) s.sendFile(f); else next(); } });
  weak("express", express);
  weak("cors", () => (q, s, next) => { s.setHeader("access-control-allow-origin", "*"); if (q.method === "OPTIONS") s.sendStatus(204); else next(); });
  weak("body-parser", { json: express.json, urlencoded: express.urlencoded, text: express.text, raw: express.raw });
})
