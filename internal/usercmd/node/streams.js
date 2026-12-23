// Node's streams, as much of them as bots use: reading and writing files and
// downloads, pipes, pipeline and for await. What's pushed waits in memory.
(function ($) {
  "use strict";
  const { Buffer, bytesOf, wrap, EventEmitter, define } = $;
  const chunk = (d, enc) => (typeof d === "string" ? Buffer.from(d, enc) : d instanceof Uint8Array && !Buffer.isBuffer(d) ? wrap(bytesOf(d)) : d);
  const later = (f) => { setTimeout(f, 0); };

  // Both halves, for Duplex and Transform have the two.
  const readable = (Base) => class extends Base {
    constructor(o = {}) {
      super(o);
      Object.assign(this, { readable: true, destroyed: false, readableEnded: false, _q: [], _waits: [], _over: false, _flow: null });
      if (o.read) this._read = o.read;
      if (o.encoding) this._enc = o.encoding;
      this._objects = !!(o.objectMode || o.readableObjectMode);
    }
    _read() {}
    push(d, enc) {
      if (d === null) this._over = true; else this._q.push(this._objects ? d : chunk(d, enc));
      this._go();
      return true;
    }
    unshift(d) { this._q.unshift(chunk(d)); this._go(); }
    on(n, f) {
      super.on(n, f);
      if (n === "data" && this._flow !== false) this.resume();
      if (n === "readable") this._go();
      return this;
    }
    resume() { this._flow = true; this._go(); return this; }
    pause() { this._flow = false; return this; }
    isPaused() { return this._flow === false; }
    setEncoding(e) { this._enc = e; return this; }
    read() {
      if (!this._q.length) return null;
      const d = this._objects ? this._q.shift() : Buffer.concat(this._q.splice(0));
      this._go();
      return this._out(d);
    }
    _out(d) { return this._enc && d instanceof Uint8Array ? wrap(bytesOf(d)).toString(this._enc) : d; }
    _go() {
      if (this._going) return;
      this._going = true;
      later(() => {
        this._going = false;
        if (this.destroyed) return;
        if (!this._q.length && !this._over && (this._flow || this._waits.length)) this._read(65536);
        while (this._waits.length && (this._q.length || this._over)) {
          this._waits.shift()(this._q.length ? { value: this._out(this._q.shift()), done: false } : { value: undefined, done: true });
        }
        if (this._flow) while (this._flow && this._q.length) this.emit("data", this._out(this._q.shift()));
        else if (this.listenerCount("readable") && (this._q.length || this._over)) this.emit("readable");
        if (this._over && !this._q.length && !this.readableEnded && (this._flow || this.listenerCount("readable") || this._waits.length === 0 && this._iterated)) {
          this.readableEnded = true;
          this.emit("end");
          this.emit("close");
        }
      });
    }
    pipe(to, o) {
      this.on("data", (d) => to.write(d));
      if (o?.end !== false) this.on("end", () => { if (to !== $.global.process?.stdout) to.end(); });
      to.emit("pipe", this);
      return to;
    }
    unpipe() { this.removeAllListeners("data"); return this; }
    destroy(e) {
      if (this.destroyed) return this;
      this.destroyed = true;
      for (const f of this._waits.splice(0)) f(e ? Promise.reject(e) : { value: undefined, done: true });
      later(() => { if (e && this.listenerCount("error")) this.emit("error", e); this.emit("close"); });
      return this;
    }
    [Symbol.asyncIterator]() {
      this._iterated = true;
      let bad = null;
      this.on("error", (e) => { bad = e; for (const f of this._waits.splice(0)) f(Promise.reject(e)); });
      return {
        next: () => (bad ? Promise.reject(bad) : new Promise((ok) => { this._waits.push(ok); this._go(); })),
        return: async () => { this.destroy(); return { value: undefined, done: true }; },
        [Symbol.asyncIterator]() { return this; },
      };
    }
    async toArray() { const l = []; for await (const d of this) l.push(d); return l; }
  };
  const writable = (Base) => class extends Base {
    constructor(o = {}) {
      super(o);
      Object.assign(this, { writable: true, writableEnded: false, writableFinished: false, _chain: Promise.resolve() });
      if (o.write) this._write = o.write;
      if (o.final) this._final = o.final;
      this._raw = !!(o.objectMode || o.writableObjectMode || o.decodeStrings === false);
    }
    _write(d, enc, cb) { cb(); }
    _then(f) { this._chain = this._chain.then(() => new Promise((ok, no) => f((e) => (e ? no(e) : ok())))); return this._chain; }
    write(d, enc, cb) {
      if (typeof enc === "function") [cb, enc] = [enc];
      if (this.writableEnded) { const e = Object.assign(new Error("write after end"), { code: "ERR_STREAM_WRITE_AFTER_END" }); later(() => this.emit("error", e)); return false; }
      this._then((done) => this._write(this._raw ? d : chunk(d, enc), enc ?? "buffer", done)).then(() => cb?.(), (e) => { cb?.(e); if (!this._failed) { this._failed = true; this.emit("error", e); } });
      return true;
    }
    end(d, enc, cb) {
      if (typeof d === "function") [cb, d] = [d]; else if (typeof enc === "function") [cb, enc] = [enc];
      if (d != null) this.write(d, enc);
      if (this.writableEnded) return this;
      this.writableEnded = true;
      if (cb) this.once("finish", cb);
      this._then((done) => (this._final ? this._final(done) : done())).then(() => { this.writableFinished = true; this.emit("finish"); if (!this._isBoth) this.emit("close"); }, (e) => { if (!this._failed) { this._failed = true; this.emit("error", e); } });
      return this;
    }
    cork() {}
    uncork() {}
    setDefaultEncoding() { return this; }
    destroy(e) { if (!this.destroyed) { this.destroyed = true; later(() => { if (e) this.emit("error", e); this.emit("close"); }); } return this; }
  };
  class Stream extends EventEmitter { constructor() { super(); } }
  const Readable = readable(Stream), Writable = writable(Stream);
  class Duplex extends readable(writable(Stream)) { constructor(o) { super(o); this._isBoth = true; } }
  class Transform extends Duplex {
    constructor(o = {}) { super(o); if (o.transform) this._transform = o.transform; if (o.flush) this._flush = o.flush; }
    _transform(d, enc, cb) { cb(null, d); }
    _write(d, enc, cb) { this._transform(d, enc, (e, x) => { if (!e && x != null) this.push(x); cb(e); }); }
    _final(cb) {
      const end = (e, x) => { if (!e && x != null) this.push(x); if (!e) this.push(null); cb(e); };
      if (this._flush) this._flush(end); else end();
    }
  }
  class PassThrough extends Transform {}
  Readable.from = (it) => {
    const r = new Readable({ objectMode: true });
    if (typeof it === "string" || it instanceof Uint8Array) it = [it];
    (async () => { for await (const d of it) r.push(chunk(d)); r.push(null); })().catch((e) => r.destroy(e));
    return r;
  };
  Readable.fromWeb = (r) => (r instanceof Readable ? r : Readable.from(r));
  Readable.toWeb = (r) => r;
  const finished = (s, o, cb) => {
    if (typeof o === "function") cb = o;
    const p = new Promise((ok, no) => {
      if (s.writableFinished || s.readableEnded) return ok();
      s.on("finish", ok); s.on("end", ok); s.on("error", no); s.on("close", ok);
    });
    if (!cb) return p;
    p.then(() => cb(), cb);
    return undefined;
  };
  const pipeline = (...s) => {
    let cb = null;
    if (typeof s[s.length - 1] === "function" && !s[s.length - 1].prototype?.pipe) cb = s.pop();
    if (Array.isArray(s[0])) s = s[0];
    if (s[s.length - 1] && !s[s.length - 1].on) s.pop(); // options
    if (!s[0].pipe) s[0] = Readable.from(s[0]);
    const p = new Promise((ok, no) => {
      for (const x of s) x.on("error", no);
      const last = s[s.length - 1];
      last.on("finish", ok);
      if (!last.write) last.on("end", ok);
    });
    s.reduce((a, b) => a.pipe(b));
    if (!cb) return p;
    p.then(() => cb(), cb);
    return s[s.length - 1];
  };
  // promises.pipeline has no callback; the other's promise isn't Node's, and
  // does no harm.
  const promises = { pipeline: (...s) => pipeline(...s), finished: (s) => finished(s) };
  const stream = Object.assign(Stream, { Stream, Readable, Writable, Duplex, Transform, PassThrough, pipeline, finished, promises });
  define("stream", stream);
  define("stream/promises", promises);
  define("stream/web", { ReadableStream: Readable });
  const collect = async (s) => Buffer.concat((await Readable.from(s).toArray()).map((d) => chunk(d)));
  define("stream/consumers", { buffer: collect, text: async (s) => (await collect(s)).toString("utf8"), json: async (s) => JSON.parse((await collect(s)).toString("utf8")) });
  $.global.ReadableStream ??= Readable;
  Object.assign($, { stream, Readable, Writable, Transform, collect });
})
