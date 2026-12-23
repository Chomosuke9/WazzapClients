// Node's own modules, for bots: files, paths, the process, other programs,
// fetch, and an HTTP server. Commands don't get these.
(function ($) {
  "use strict";
  const { native, global, define, Buffer, bytesOf, wrap, EventEmitter, run, util, wait, began, Readable, Writable, Blob, FormData } = $;
  const encOf = (o) => (typeof o === "string" ? o : o && o.encoding) || null;

  // Files.
  const fsError = (r) => {
    if (r && r.failed) throw Object.assign(new Error(r.code + ": " + r.failed), { code: r.code, path: r.path });
    return r;
  };
  const fsPath = (p) => (p && typeof p === "object" && p.pathname ? decodeURIComponent(p.pathname) : String(p));
  const statOf = (s) => ({
    size: s.size, mtimeMs: s.mtime, mtime: new Date(s.mtime), ctime: new Date(s.mtime), birthtime: new Date(s.mtime), atime: new Date(s.mtime), mode: 0o644,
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
    mkdtemp(p) { const d = p + Buffer.from(native.random(4)).toString("hex"); sync.mkdir(d); return d; },
    readdir(p, o) {
      const l = fsError(native.readdir(fsPath(p))), out = [];
      for (const e of l) {
        out.push(o?.withFileTypes ? { name: e.name, path: fsPath(p), parentPath: fsPath(p), isFile: () => !e.dir, isDirectory: () => e.dir, isSymbolicLink: () => false } : e.name);
        if (o?.recursive && e.dir) for (const x of sync.readdir(fsPath(p) + sep + e.name, o)) out.push(typeof x === "string" ? e.name + sep + x : x);
      }
      return out;
    },
    stat(p, o) {
      const s = native.stat(fsPath(p));
      if (s.failed && o?.throwIfNoEntry === false) return undefined;
      return statOf(fsError(s));
    },
    unlink(p) { fsError(native.remove(fsPath(p), false, false)); },
    rmdir(p, o) { fsError(native.remove(fsPath(p), !!(o && o.recursive), false)); },
    rm(p, o) { fsError(native.remove(fsPath(p), !!(o && o.recursive), !!(o && o.force))); },
    rename(a, b) { fsError(native.rename(fsPath(a), fsPath(b))); },
    copyFile(a, b) { sync.writeFile(b, sync.readFile(a)); },
    cp(a, b, o) { if (sync.stat(a).isDirectory()) { if (!o?.recursive) throw new Error("ERR_FS_EISDIR: " + a); sync.mkdir(b, { recursive: true }); for (const n of sync.readdir(a)) sync.cp(a + sep + n, b + sep + n, o); } else sync.copyFile(a, b); },
    access(p) { sync.stat(p); },
    truncate(p, n = 0) { sync.writeFile(p, sync.readFile(p).subarray(0, n)); },
    realpath(p) { return path.resolve(fsPath(p)); },
    chmod() {}, utimes() {},
  };
  sync.lstat = sync.stat;
  const fs = { promises: {}, constants: { F_OK: 0, R_OK: 4, W_OK: 2, X_OK: 1, COPYFILE_EXCL: 1 } };
  for (const [name, f] of Object.entries(sync)) {
    fs[name + "Sync"] = f;
    fs.promises[name] = async (...a) => f(...a);
    fs[name] = (...a) => {
      const done = a.pop();
      if (typeof done !== "function") throw new TypeError("fs." + name + " takes a callback; use fs." + name + "Sync or fs.promises." + name);
      fs.promises[name](...a).then((v) => done(null, v), done);
    };
  }
  fs.existsSync = (p) => { try { return !native.stat(fsPath(p)).failed; } catch { return false; } };
  fs.exists = (p, cb) => cb(fs.existsSync(p));
  fs.promises.constants = fs.constants;
  fs.createReadStream = (p, o) => {
    const r = new Readable({ encoding: encOf(o) });
    r.path = p;
    setTimeout(() => {
      try {
        let b = sync.readFile(p);
        if (o?.start !== undefined || o?.end !== undefined) b = b.subarray(o.start ?? 0, (o.end ?? b.length - 1) + 1);
        r.emit("open", 0);
        for (let i = 0; i < b.length; i += 65536) r.push(b.subarray(i, i + 65536));
        r.push(null);
      } catch (e) { r.destroy(e); }
    }, 0);
    return r;
  };
  fs.createWriteStream = (p, o) => {
    const w = new Writable({ write(d, _, cb) { try { sync.appendFile(p, d); w.bytesWritten += d.length; cb(); } catch (e) { cb(e); } } });
    w.path = p;
    w.bytesWritten = 0;
    try { if ((o?.flags ?? o) !== "a") sync.writeFile(p, ""); setTimeout(() => w.emit("open", 0), 0); } catch (e) { setTimeout(() => w.destroy(e), 0); }
    return w;
  };
  // Watching: the files are looked at every so often.
  const watched = new Map();
  fs.watchFile = (p, o, f) => {
    if (typeof o === "function") [f, o] = [o, {}];
    fs.unwatchFile(p);
    const look = () => { const s = native.stat(fsPath(p)); return s.failed ? { size: 0, mtime: 0, dir: false } : s; };
    let was = look();
    watched.set(path.resolve(fsPath(p)), setInterval(() => { const s = look(); if (s.mtime !== was.mtime) { const old = was; was = s; f(statOf(s), statOf(old)); } }, Math.max(o?.interval ?? 5007, 500)));
  };
  fs.unwatchFile = (p) => { const k = path.resolve(fsPath(p)); clearInterval(watched.get(k)); watched.delete(k); };
  fs.watch = (p, o, f) => {
    if (typeof o === "function") f = o;
    const w = Object.assign(new EventEmitter(), { close: () => fs.unwatchFile(p) });
    fs.watchFile(p, { interval: 1000 }, () => { f?.("change", path.basename(fsPath(p))); w.emit("change", "change", path.basename(fsPath(p))); });
    return w;
  };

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
      for (const s of [cwd, ...a]) if (s) p = path.isAbsolute(s) ? s : p + sep + s;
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
    toNamespacedPath: (p) => p,
  };
  path.posix = path.win32 = path;
  define("path", path);
  let cwd = native.dir;
  define("fs", fs);
  define("fs/promises", fs.promises);
  const nodeURL = global.require("url");
  nodeURL.fileURLToPath = (u) => { const p = decodeURIComponent(String(u.href ?? u).replace(/^file:\/\//, "")); return win ? p.replace(/^\//, "") : p; };
  nodeURL.pathToFileURL = (p) => new URL("file://" + (win ? "/" : "") + path.resolve(p).replace(/\\/g, "/"));

  // The process, the system and other programs.
  const say = (f) => ({ write: (s) => { console[f](String(s).replace(/\n$/, "")); return true; }, isTTY: false, columns: 80, rows: 24, on() { return this; }, once() { return this; }, end() {}, emit() {} });
  const proc = Object.assign(new EventEmitter(), {
    env: native.env, platform: native.platform, arch: native.arch, pid: native.pid, ppid: 1, title: "node", argv: ["wazzap", native.file], argv0: "wazzap", execArgv: [], execPath: "node",
    version: "v20.18.0", versions: { node: "20.18.0", v8: "11.3", goja: "1" }, release: { name: "node" }, exitCode: undefined, config: {},
    cwd: () => cwd,
    chdir: (p) => { cwd = path.resolve(fsPath(p)); },
    exit: () => { proc.emit("exit", 0); native.exit(); },
    kill: () => {}, abort: () => native.exit(), umask: () => 18, getuid: () => 1000, emitWarning: (w) => console.warn(String(w)),
    nextTick: (f, ...a) => { Promise.resolve().then(() => run(f, ...a)); },
    uptime: () => (Date.now() - began) / 1000,
    hrtime: Object.assign((from) => {
      const t = Date.now() - began, now = [Math.floor(t / 1000), (t % 1000) * 1e6];
      if (!from) return now;
      const d = now[0] * 1e9 + now[1] - from[0] * 1e9 - from[1];
      return [Math.floor(d / 1e9), d % 1e9];
    }, { bigint: () => BigInt(Date.now() - began) * 1000000n }),
    memoryUsage: Object.assign(() => native.memory(), { rss: () => native.memory().rss }),
    cpuUsage: () => ({ user: 0, system: 0 }),
    stdout: say("log"), stderr: say("error"),
    stdin: Object.assign(new EventEmitter(), { isTTY: false, setEncoding() { return this; }, resume() { return this; }, pause() { return this; }, setRawMode() { return this; }, unref() { return this; } }),
    send: undefined,
  });
  global.process = proc;
  define("process", proc);
  const sys = native.system;
  define("os", {
    platform: () => native.platform, arch: () => native.arch, homedir: () => native.home, tmpdir: () => native.tmp,
    hostname: () => native.host, EOL: win ? "\r\n" : "\n", type: () => ({ linux: "Linux", darwin: "Darwin", win32: "Windows_NT" })[native.platform] ?? native.platform,
    release: () => "", version: () => "", machine: () => native.arch, endianness: () => "LE", loadavg: () => [0, 0, 0], networkInterfaces: () => ({}),
    cpus: () => Array.from({ length: sys.cpus }, () => ({ model: sys.cpu, speed: 0, times: { user: 0, nice: 0, sys: 0, idle: 0, irq: 0 } })), availableParallelism: () => sys.cpus,
    totalmem: () => sys.total, freemem: () => native.memory().free, uptime: () => native.memory().uptime, userInfo: () => ({ username: "", homedir: native.home, uid: 1000, gid: 1000, shell: null }),
    constants: { signals: {} },
  });
  const shellLine = (cmd) => (win ? ["cmd", ["/d", "/s", "/c", cmd]] : ["/bin/sh", ["-c", cmd]]);
  const command = (shell) => (cmd, ...rest) => {
    const done = typeof rest[rest.length - 1] === "function" ? rest.pop() : null;
    const args = Array.isArray(rest[0]) ? rest.shift() : [];
    const o = rest[0] ?? {};
    const child = childOf(null);
    const p = native.exec(shell ? "" : String(cmd), shell ? [String(cmd)] : args.map(String), {
      cwd: o.cwd ? fsPath(o.cwd) : cwd, env: o.env ?? null, timeout: o.timeout ?? 0, input: o.input == null ? null : bytesOf(o.input),
    }).then((r) => {
      const text = (b) => (o.encoding === "buffer" || o.encoding === null ? wrap(b) : wrap(b).toString(o.encoding ?? "utf8"));
      const out = { stdout: text(r.stdout), stderr: text(r.stderr) };
      child.exitCode = r.code;
      setTimeout(() => {
        child.stdout.push(r.stdout.length ? wrap(r.stdout) : null); if (r.stdout.length) child.stdout.push(null);
        child.stderr.push(r.stderr.length ? wrap(r.stderr) : null); if (r.stderr.length) child.stderr.push(null);
        child.emit("exit", r.code, null); child.emit("close", r.code, null);
      }, 0);
      if (r.code !== 0) throw Object.assign(new Error("Command failed (" + r.code + "): " + cmd + "\n" + wrap(r.stderr).toString()), { code: r.code, cmd: String(cmd) }, out);
      return out;
    });
    if (done) p.then((r) => done(null, r.stdout, r.stderr), (e) => done(e, e.stdout ?? "", e.stderr ?? ""));
    // It's a promise too, so promisify isn't needed, and a child process.
    return Object.assign(p, { stdout: child.stdout, stderr: child.stderr, stdin: child.stdin, pid: 0, kill() { return false; }, on: (n, f) => { child.on(n, f); return p; }, once: (n, f) => { child.once(n, f); return p; } });
  };
  const childOf = (h) => Object.assign(new EventEmitter(), {
    stdout: new Readable(), stderr: new Readable(), pid: h?.pid ?? 0, exitCode: null, killed: false,
    stdin: new Writable({ write(d, _, cb) { h?.write(bytesOf(d)); cb(); }, final(cb) { h?.end(); cb(); } }),
    ref() {}, unref() {},
    kill() { this.killed = true; h?.kill(); return true; },
  });
  const spawn = (cmd, args = [], o = {}) => {
    if (!Array.isArray(args)) [o, args] = [args, []];
    if (o.shell) [cmd, args] = shellLine([cmd, ...args].join(" "));
    let child;
    const h = native.spawn(String(cmd), args.map(String), { cwd: o.cwd ? fsPath(o.cwd) : cwd, env: o.env ?? null }, (what, v) => {
      if (what === "stdout" || what === "stderr") child[what].push(wrap(v));
      else if (what === "error") { child.stdout.push(null); child.stderr.push(null); child.emit("error", Object.assign(new Error("spawn " + cmd + " " + v), { code: "ENOENT", path: cmd })); child.emit("close", -2, null); } else {
        child.exitCode = v;
        child.stdout.push(null); child.stderr.push(null);
        child.emit("exit", v, null);
        setTimeout(() => child.emit("close", v, null), 1); // after what it wrote
      }
    });
    child = childOf(h);
    return child;
  };
  const runNow = (cmd, args, o = {}) => {
    const r = native.execSync(cmd, args.map(String), { cwd: o.cwd ? fsPath(o.cwd) : cwd, env: o.env ?? null, timeout: o.timeout ?? 0, input: o.input == null ? null : bytesOf(o.input) });
    const text = (b) => (o.encoding && o.encoding !== "buffer" ? wrap(b).toString(o.encoding) : wrap(b));
    return { status: r.failed ? null : r.code, stdout: text(r.stdout ?? new Uint8Array(0)), stderr: text(r.stderr ?? new Uint8Array(0)), error: r.failed ? Object.assign(new Error("spawnSync " + cmd + " " + r.failed), { code: "ENOENT" }) : undefined };
  };
  const orThrow = (r, cmd) => {
    if (r.error) throw r.error;
    if (r.status !== 0) throw Object.assign(new Error("Command failed: " + cmd + "\n" + r.stderr), r);
    return r.stdout;
  };
  const execFile = command(false), exec = command(true);
  exec[util.promisify.custom] = (...a) => exec(...a);
  execFile[util.promisify.custom] = (...a) => execFile(...a);
  define("child_process", {
    exec, execFile, spawn, fork: (file, args, o) => spawn("node", [file, ...(args ?? [])], o),
    spawnSync: (cmd, args = [], o = {}) => { if (!Array.isArray(args)) [o, args] = [args, []]; if (o.shell) [cmd, args] = shellLine([cmd, ...args].join(" ")); return runNow(cmd, args, o); },
    execSync: (cmd, o) => { const [sh, args] = shellLine(cmd); return orThrow(runNow(sh, args, o), cmd); },
    execFileSync: (cmd, args = [], o = {}) => { if (!Array.isArray(args)) [o, args] = [args, []]; return orThrow(runNow(cmd, args, o), cmd); },
  });
  define("readline", {
    // There's no terminal to type in: a question shows in the log, and has
    // no answer.
    createInterface: (o) => {
      const r = Object.assign(new EventEmitter(), { question: (q, a, b) => { console.log(q); void a; void b; }, close() { r.emit("close"); }, prompt() {}, setPrompt() {}, write() {}, pause() { return r; }, resume() { return r; } });
      const input = o?.input ?? o;
      if (input && input !== proc.stdin && typeof input.on === "function") {
        let rest = "";
        const lines = [];
        let over = false, tell = null;
        input.on("data", (d) => { const l = (rest + d).split(/\r?\n/); rest = l.pop(); for (const s of l) { lines.push(s); r.emit("line", s); } tell?.(); });
        input.on("end", () => { if (rest) { lines.push(rest); r.emit("line", rest); } over = true; r.emit("close"); tell?.(); });
        r[Symbol.asyncIterator] = () => ({ next: async () => { while (!lines.length && !over) await new Promise((ok) => { tell = ok; }); return lines.length ? { value: lines.shift(), done: false } : { value: undefined, done: true }; }, [Symbol.asyncIterator]() { return this; } });
      }
      return r;
    },
    clearLine() {}, cursorTo() {}, moveCursor() {}, emitKeypressEvents() {},
  });
  define("readline/promises", { createInterface: () => Object.assign(new EventEmitter(), { question: (q) => { console.log(q); return new Promise(() => {}); }, close() {} }) });
  define("tty", { isatty: () => false });
  define("v8", { getHeapStatistics: () => { const m = native.memory(); return { heap_size_limit: sys.total, total_heap_size: m.heapTotal, used_heap_size: m.heapUsed }; } });
  define("cluster", { isMaster: true, isPrimary: true, isWorker: false, fork: () => { throw new Error("a bot runs as one process"); }, on() {} });
  define("worker_threads", { isMainThread: true, parentPort: null, workerData: null, Worker: class { constructor() { throw new Error("there are no worker threads here; run a real node with child_process"); } } });
  define("async_hooks", { AsyncLocalStorage: class { run(s, f, ...a) { this.s = s; return f(...a); } getStore() { return this.s; } enterWith(s) { this.s = s; } } });
  define("module", Object.assign(function Module() {}, { createRequire: () => global.require, builtinModules: [] }));
  define("dns", { lookup: (h, o, cb) => (cb ?? o)(null, h, 4), promises: { lookup: async (h) => ({ address: h, family: 4 }) } });
  const zip = (how) => (d) => { const r = native.zip(how, bytesOf(d)); if (r.failed) throw new Error(r.failed); return wrap(r); };
  const zlib = { constants: { BROTLI_PARAM_QUALITY: 1, Z_BEST_COMPRESSION: 9 } };
  for (const k of ["gzip", "gunzip", "deflate", "inflate", "deflateRaw", "inflateRaw", "unzip"]) {
    const f = zip(k);
    zlib[k + "Sync"] = f;
    zlib[k] = (d, o, cb) => { cb = cb ?? o; let r; try { r = f(d); } catch (e) { setTimeout(() => cb(e), 0); return; } setTimeout(() => cb(null, r), 0); };
    zlib["create" + k[0].toUpperCase() + k.slice(1)] = () => { const l = []; return new $.Transform({ transform(d, _, cb) { l.push(d); cb(); }, flush(cb) { try { cb(null, f(Buffer.concat(l))); } catch (e) { cb(e); } } }); };
  }
  define("zlib", zlib);

  // fetch.
  class Headers {
    constructor(h) {
      this.m = new Map();
      if (h instanceof Headers) h.forEach((v, k) => this.append(k, v));
      else if (Array.isArray(h)) h.forEach(([k, v]) => this.append(k, v));
      else if (h) Object.entries(h).forEach(([k, v]) => { if (v !== undefined) this.append(k, v); });
    }
    append(k, v) { k = k.toLowerCase(); this.m.set(k, this.m.has(k) ? this.m.get(k) + ", " + v : String(v)); }
    set(k, v) { this.m.set(k.toLowerCase(), String(v)); }
    get(k) { return this.m.get(k.toLowerCase()) ?? null; }
    getSetCookie() { return this.m.has("set-cookie") ? this.m.get("set-cookie").split(/, (?=[^;,]+=)/) : []; }
    has(k) { return this.m.has(k.toLowerCase()); }
    delete(k) { this.m.delete(k.toLowerCase()); }
    forEach(f) { this.m.forEach((v, k) => f(v, k, this)); }
    entries() { return this.m.entries(); }
    keys() { return this.m.keys(); }
    values() { return this.m.values(); }
    raw() { const o = {}; this.m.forEach((v, k) => { o[k] = [v]; }); return o; }
    [Symbol.iterator]() { return this.m.entries(); }
  }
  class Response {
    constructor(body, o = {}) {
      Object.assign(this, { status: o.status ?? 200, statusText: o.statusText ?? "", url: o.url ?? "", headers: new Headers(o.headers), bodyUsed: false, redirected: false, type: "basic" });
      this.ok = this.status >= 200 && this.status < 300;
      Object.defineProperty(this, "_b", { value: bytesOf(body) });
    }
    get body() { return (this._s ??= Readable.from([wrap(this._b)])); }
    async buffer() { this.bodyUsed = true; return wrap(this._b); }
    async bytes() { this.bodyUsed = true; return this._b; }
    async arrayBuffer() { this.bodyUsed = true; const b = this._b; return b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength); }
    async blob() { this.bodyUsed = true; return new Blob([this._b], { type: this.headers.get("content-type") ?? "" }); }
    async text() { this.bodyUsed = true; return wrap(this._b).toString("utf8"); }
    async json() { return JSON.parse(await this.text()); }
    clone() { return new Response(this._b, { status: this.status, statusText: this.statusText, url: this.url, headers: this.headers }); }
    static json(v, o) { return new Response(JSON.stringify(v), { ...o, headers: { "content-type": "application/json", ...o?.headers } }); }
  }
  class Request { constructor(url, o = {}) { Object.assign(this, { method: "GET" }, o, { url: String(url.url ?? url.href ?? url), headers: new Headers(o.headers) }); } }
  Object.assign(global, { Headers, Response, Request });
  // request does one, for fetch, axios and http.
  const request = (url, method, headers, body, o = {}) => {
    const p = native.fetch(String(url), String(method ?? "GET").toUpperCase(), [...headers], body, o.redirect ?? "follow", o.timeout ?? 0, o.insecure ?? false);
    const s = o.signal;
    if (!s) return p;
    if (s.aborted) return Promise.reject(s.reason);
    return Promise.race([p, new Promise((_, no) => s.addEventListener("abort", () => no(s.reason ?? new Error("aborted")), { once: true }))]);
  };
  const bodyOf = async (b, headers) => {
    const type = (t) => { if (!headers.has("content-type")) headers.set("content-type", t); };
    if (b == null) return null;
    if (b instanceof FormData) { const m = $.multipart($.formParts(b)); headers.set("content-type", m.type); return m.body; }
    if (b instanceof Blob) { if (b.type) type(b.type); return b._b; }
    if (b instanceof URLSearchParams) { type("application/x-www-form-urlencoded;charset=UTF-8"); return bytesOf(String(b)); }
    if (typeof b === "string") { type("text/plain;charset=UTF-8"); return bytesOf(b); }
    if (typeof b.getBuffer === "function" && b.getHeaders) { for (const [k, v] of Object.entries(b.getHeaders())) headers.set(k, v); return await b.whole(); }
    if (typeof b.pipe === "function" || b[Symbol.asyncIterator]) return $.collect(b);
    return bytesOf(b);
  };
  global.fetch = async (url, o = {}) => {
    if (url instanceof Request) o = { ...url, ...o };
    const headers = new Headers(o.headers), body = await bodyOf(o.body, headers);
    let r;
    try { r = await request(url.url ?? url.href ?? url, o.method, headers, body, o); } catch (e) {
      if (o.signal?.aborted) throw o.signal.reason;
      throw Object.assign(new TypeError("fetch failed: " + e.message), { cause: e });
    }
    return new Response(r.body, r);
  };
  define("node-fetch", Object.assign(global.fetch, { default: global.fetch, Headers, Response, Request, FormData, Blob }), true);
  define("undici", { fetch: global.fetch, Headers, Response, Request, FormData, request: async (u, o) => { const r = await fetch(u, o); return { statusCode: r.status, headers: Object.fromEntries(r.headers), body: r }; } }, true);

  // http and https: requests, and a small server.
  const client = (scheme) => {
    const make = (url, o, cb) => {
      if (typeof url === "object" && !(url instanceof URL)) [o, cb, url] = [url, o, null];
      if (typeof o === "function") [cb, o] = [o, {}];
      o = o ?? {};
      if (!url) url = (o.protocol ?? scheme) + "//" + (o.hostname ?? o.host ?? "localhost") + (o.port ? ":" + o.port : "") + (o.path ?? "/");
      const parts = [], headers = new Headers(o.headers);
      const q = new Writable({ write(d, _, done) { parts.push(d); done(); }, final(done) {
        done();
        request(url.href ?? url, o.method, headers, parts.length ? Buffer.concat(parts) : null, { redirect: "manual", timeout: o.timeout, insecure: o.rejectUnauthorized === false }).then((r) => {
          const res = Readable.from([wrap(r.body)]);
          Object.assign(res, { statusCode: r.status, statusMessage: r.statusText, headers: Object.fromEntries(new Headers(r.headers)), rawHeaders: r.headers.flat() });
          cb?.(res);
          q.emit("response", res);
        }, (e) => q.emit("error", e));
      } });
      Object.assign(q, { setHeader: (k, v) => headers.set(k, v), getHeader: (k) => headers.get(k), removeHeader: (k) => headers.delete(k), setTimeout: (ms, f) => { if (f) q.once("timeout", f); return q; }, abort: () => q.destroy(), flushHeaders() {} });
      return q;
    };
    return { request: make, get: (...a) => { const q = make(...a); q.end(); return q; }, Agent: class Agent { constructor(o) { this.options = o ?? {}; } destroy() {} }, globalAgent: {} };
  };
  const statusText = { 200: "OK", 201: "Created", 204: "No Content", 301: "Moved Permanently", 302: "Found", 304: "Not Modified", 400: "Bad Request", 401: "Unauthorized", 403: "Forbidden", 404: "Not Found", 405: "Method Not Allowed", 429: "Too Many Requests", 500: "Internal Server Error", 502: "Bad Gateway", 503: "Service Unavailable" };
  const createServer = (o, f) => {
    if (typeof o === "function") f = o;
    const server = new EventEmitter();
    if (f) server.on("request", f);
    let h = null, at = null;
    server.listen = (port = 0, host, back, cb) => {
      if (port && typeof port === "object") [port, host] = [port.port ?? 0, port.host];
      for (const x of [host, back, cb]) if (typeof x === "function") server.once("listening", x);
      h = native.serve(Number(port) || 0, typeof host === "string" ? host : "", (r, answer) => {
        const q = Readable.from([wrap(r.body)]);
        Object.assign(q, { method: r.method, url: r.url, headers: Object.fromEntries(new Headers(r.headers)), httpVersion: "1.1", socket: { remoteAddress: r.from, encrypted: false }, connection: { remoteAddress: r.from } });
        const headers = new Headers(), parts = [];
        const s = new Writable({ write(d, _, done) { parts.push(d); s.headersSent = true; done(); }, final(done) { done(); s.headersSent = true; answer(s.statusCode, [...headers], Buffer.concat(parts)); } });
        Object.assign(s, {
          statusCode: 200, statusMessage: "", headersSent: false, req: q,
          setHeader: (k, v) => { headers.set(k, Array.isArray(v) ? v.join(", ") : v); return s; }, getHeader: (k) => headers.get(k) ?? undefined, hasHeader: (k) => headers.has(k), removeHeader: (k) => headers.delete(k),
          writeHead(code, m, h2) { s.statusCode = code; for (const [k, v] of Object.entries((typeof m === "object" ? m : h2) ?? {})) s.setHeader(k, v); return s; }, flushHeaders() {},
        });
        run(() => server.emit("request", q, s));
      }, (bad, addr) => {
        if (bad) return server.emit("error", Object.assign(new Error(bad), { code: /in use/.test(bad) ? "EADDRINUSE" : "EACCES", port }));
        at = addr;
        server.listening = true;
        return server.emit("listening");
      });
      return server;
    };
    server.close = (cb) => { h?.close(); server.listening = false; setTimeout(() => { cb?.(); server.emit("close"); }, 0); return server; };
    server.address = () => at;
    server.setTimeout = server.ref = server.unref = () => server;
    return server;
  };
  class IncomingMessage extends Readable {}
  class ServerResponse extends Writable {}
  const http = Object.assign(client("http:"), { createServer, Server: createServer, STATUS_CODES: statusText, METHODS: ["GET", "HEAD", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"], IncomingMessage, ServerResponse });
  define("http", http);
  define("https", Object.assign(client("https:"), { createServer: () => { throw new Error("there's no HTTPS server here; use http"); } }));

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
  // require: what Node's has besides. A file whose cache entry is deleted,
  // as scripts that reload themselves do, is read again.
  const req = global.require;
  req.resolve = (p) => {
    if (!/^[./\\]|^[A-Za-z]:/.test(p)) return p;
    p = path.resolve(p);
    return [p, p + ".js", p + ".cjs", p + ".mjs", p + ".json", path.join(p, "index.js")].find((x) => fs.existsSync(x) && !sync.stat(x).isDirectory()) ?? p;
  };
  req.cache = new Proxy({}, { deleteProperty: (_, k) => { native.forget(path.resolve(String(k))); return true; }, get: () => undefined, has: () => false });
  req.main = { filename: native.file };
  Object.assign($, { fs, path, proc, http, Headers, Response, request, bodyOf, fsPath });
})
