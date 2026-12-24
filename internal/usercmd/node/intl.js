// Dates and numbers in the words of a place, which the engine doesn't have:
// toLocaleString with a locale, and the parts of Intl bots use. Indonesian,
// English, Spanish, Portuguese and German; others are written as English.
(function ($) {
  "use strict";
  const { native, global, hidden } = $;
  const w = (s) => s.split(" ");
  const places = {
    en: { days: w("Sunday Monday Tuesday Wednesday Thursday Friday Saturday"), months: w("January February March April May June July August September October November December"), short: 3, cut: 3 },
    id: { days: w("Minggu Senin Selasa Rabu Kamis Jumat Sabtu"), months: w("Januari Februari Maret April Mei Juni Juli Agustus September Oktober November Desember"), short: 3, cut: 3, month: { 7: "Agu" }, colon: "." },
    es: { days: w("domingo lunes martes miércoles jueves viernes sábado"), months: w("enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre"), short: 3, cut: 3, month: { 8: "sept" }, of: " de " },
    pt: { days: w("domingo segunda-feira terça-feira quarta-feira quinta-feira sexta-feira sábado"), months: w("janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro"), short: 3, cut: 3, dot: ".", of: " de " },
    de: { days: w("Sonntag Montag Dienstag Mittwoch Donnerstag Freitag Samstag"), months: w("Januar Februar März April Mai Juni Juli August September Oktober November Dezember"), short: 2, cut: 3, sep: ".", dayDot: "." },
  };
  const tagOf = (l) => String(Array.isArray(l) ? l[0] ?? "en-US" : l ?? "en-US");
  const placeOf = (tag) => places[tag.slice(0, 2).toLowerCase()] ?? places.en;
  const two = (n) => String(n).padStart(2, "0");
  const styles = {
    date: { full: { weekday: "long", day: "numeric", month: "long", year: "numeric" }, long: { day: "numeric", month: "long", year: "numeric" }, medium: { day: "numeric", month: "short", year: "numeric" }, short: { day: "2-digit", month: "2-digit", year: "2-digit" } },
    time: { full: { hour: "numeric", minute: "2-digit", second: "2-digit", timeZoneName: "short" }, long: { hour: "numeric", minute: "2-digit", second: "2-digit", timeZoneName: "short" }, medium: { hour: "numeric", minute: "2-digit", second: "2-digit" }, short: { hour: "numeric", minute: "2-digit" } },
  };
  const dateKeys = ["weekday", "year", "month", "day"], timeKeys = ["hour", "minute", "second", "dayPeriod", "fractionalSecondDigits"];
  const zoneOf = (o) => {
    const z = o.timeZone ?? "";
    if (z && !native.zone(z, 0)) throw new RangeError("Invalid time zone specified: " + z);
    return z;
  };
  // parts are a date's pieces, as formatToParts has them.
  const parts = (d, tag, given, want) => {
    const t = +new Date(d ?? Date.now());
    if (Number.isNaN(t)) throw new RangeError("Invalid time value");
    let o = { ...given };
    if (o.dateStyle || o.timeStyle) o = { ...o, ...styles.date[o.dateStyle], ...styles.time[o.timeStyle] };
    else {
      const has = (l) => l.some((k) => o[k] !== undefined);
      const any = want === "date" ? has(dateKeys) : want === "time" ? has(timeKeys) : has([...dateKeys, ...timeKeys]);
      if (!any && want !== "time") Object.assign(o, { year: "numeric", month: "numeric", day: "numeric" });
      if (!any && want !== "date") Object.assign(o, { hour: "numeric", minute: "2-digit", second: "2-digit" });
    }
    const p = placeOf(tag), us = /^en(-US)?$/i.test(tag) || p === places.en && !/^en-|^(sv|fr|it|nl|ja|zh|ko|ru|tr|pl|vi|th|ar|hi|ms)/i.test(tag);
    const iso = /^(sv|en-CA|fr-CA|lt)/i.test(tag);
    const z = native.zone(zoneOf(o), t), x = new Date(t + z.offset * 1000);
    const out = [], lit = (value) => { if (out.length) out.push({ type: "literal", value }); };
    const year = o.year && (o.year === "2-digit" ? two(x.getUTCFullYear() % 100) : String(x.getUTCFullYear()));
    const day = o.day && (o.day === "2-digit" ? two(x.getUTCDate()) : String(x.getUTCDate()));
    const m = x.getUTCMonth(), words = o.month === "long" || o.month === "short" || o.month === "narrow";
    const month = o.month && (o.month === "long" ? p.months[m] : o.month === "short" ? (p.month?.[m] ?? p.months[m].slice(0, p.cut)) + (p.dot ?? "") : o.month === "narrow" ? p.months[m][0] : o.month === "2-digit" || p === places.pt || p === places.de && false ? two(m + 1) : String(m + 1));
    if (o.weekday) out.push({ type: "weekday", value: o.weekday === "long" ? p.days[x.getUTCDay()] : p.days[x.getUTCDay()].slice(0, p.short) + (p.dot ?? "") });
    const add = (type, value, sep) => { if (value) { lit(sep); out.push({ type, value }); } };
    const gap = o.weekday ? (/^en-(GB|AU|NZ|IE)/i.test(tag) && words ? " " : ", ") : "";
    if (iso && !words) {
      let sep = gap;
      for (const [k, v] of [["year", year], ["month", month && two(m + 1)], ["day", day && two(x.getUTCDate())]]) if (v) { add(k, v, sep); sep = "-"; }
    } else if (words) {
      if (us) { add("month", month, gap); add("day", day, month ? " " : gap); add("year", year, day ? ", " : month ? " " : gap); } else {
        add("day", day && day + (p.dayDot ?? ""), gap); add("month", month, day ? p.of ?? " " : gap); add("year", year, day || month ? p.of ?? " " : gap);
      }
    } else {
      const sep = p.sep ?? "/";
      let first = gap;
      for (const [k, v] of us ? [["month", month], ["day", day], ["year", year]] : [["day", p === places.pt && day ? two(day) : day], ["month", month], ["year", year]]) if (v) { add(k, v, first); first = sep; }
      if (p === places.en && !us && out.length) for (const q of out) if (q.type === "day" || q.type === "month") q.value = two(q.value);
    }
    const twelve = o.hour12 ?? (o.hourCycle ? /^h1[12]$/.test(o.hourCycle) : us || /^en-(CA|AU|NZ|IN|PH)/i.test(tag));
    if (o.hour || o.minute || o.second) {
      const h = x.getUTCHours(), colon = p.colon ?? ":";
      let sep = (o.dateStyle === "full" || o.dateStyle === "long") ? (us ? " at " : p === places.id ? " pukul " : ", ") : iso && !/^en/i.test(tag) ? " " : ", ";
      if (o.hour) { const v = twelve ? h % 12 || 12 : h; add("hour", o.hour === "2-digit" || !twelve ? two(v) : String(v), sep); sep = colon; }
      if (o.minute) { add("minute", o.hour || o.minute === "2-digit" ? two(x.getUTCMinutes()) : String(x.getUTCMinutes()), sep); sep = colon; }
      if (o.second) add("second", o.minute || o.second === "2-digit" ? two(x.getUTCSeconds()) : String(x.getUTCSeconds()), sep);
      if (o.fractionalSecondDigits) add("fractionalSecond", String(x.getUTCMilliseconds()).padStart(3, "0").slice(0, o.fractionalSecondDigits), ".");
      if (o.hour && twelve) add("dayPeriod", us || p !== places.en ? (h < 12 ? "AM" : "PM") : h < 12 ? "am" : "pm", " ");
    }
    if (o.timeZoneName) add("timeZoneName", z.name, " ");
    return out;
  };
  const joined = (l) => l.map((x) => x.value).join("");
  const date = (d, tag, o, want) => (Number.isNaN(+d) ? "Invalid Date" : joined(parts(d, tag, o ?? {}, want)));

  const symbols = { IDR: ["id", "Rp"], USD: ["en", "$"], EUR: ["", "€"], GBP: ["en", "£"], JPY: ["", "¥"], KRW: ["", "₩"], INR: ["", "₹"], BRL: ["pt", "R$"], CNY: ["", "CN¥"], VND: ["", "₫"], PHP: ["", "₱"] };
  const group = (s, sep) => s.replace(/\B(?=(\d{3})+$)/g, sep);
  const number = (n, tag, o = {}) => {
    if (typeof n !== "bigint") n = Number(n);
    if (Number.isNaN(n)) return "NaN";
    const p = placeOf(tag), english = p === places.en, [thousand, point] = english ? [",", "."] : [".", ","];
    let v = n < 0 ? -n : n, tail = "";
    if (o.style === "percent") { v *= 100; tail = english || p === places.id ? "%" : " %"; }
    const compact = o.notation === "compact";
    if (compact) {
      const units = p === places.id ? [[1e12, " T"], [1e9, " M"], [1e6, " jt"], [1e3, " rb"]] : [[1e12, "T"], [1e9, "B"], [1e6, "M"], [1e3, "K"]];
      for (const [size, unit] of units) if (Number(v) >= size) { v = Number(v) / size; tail = unit + tail; break; }
    }
    const money = o.style === "currency", none = money && /^(JPY|KRW|VND)$/.test(o.currency);
    const least = o.minimumFractionDigits ?? (money && o.maximumFractionDigits === undefined && !compact ? (none ? 0 : 2) : 0);
    const most = o.maximumFractionDigits ?? Math.max(least, money ? (none ? 0 : 2) : o.style === "percent" ? 0 : compact ? (v < 10 ? 1 : 0) : 3);
    let s;
    if (v === Infinity) s = "∞";
    else if (typeof v === "bigint") s = String(v);
    else {
      if (o.maximumSignificantDigits) v = Number(v.toPrecision(o.maximumSignificantDigits));
      s = v < 1e21 ? v.toFixed(Math.min(most, 20)) : BigInt(v).toString();
      // toFixed rounds what the number is, not what it reads as (1.005).
      if (s.includes(".")) { let [a, b] = s.split("."); while (b.length > least && b.endsWith("0")) b = b.slice(0, -1); s = b ? a + "." + b : a; }
    }
    let [a, b] = s.split(".");
    a = a.padStart(o.minimumIntegerDigits ?? 1, "0");
    s = (o.useGrouping === false ? a : group(a, thousand)) + (b ? point + b : "") + tail;
    if (money) {
      const c = String(o.currency).toUpperCase(), [home, sign] = symbols[c] ?? ["-", c];
      const shown = o.currencyDisplay === "code" ? c : home && !tag.toLowerCase().startsWith(home) && c !== "USD" && c !== "GBP" ? c : sign;
      s = p === places.de || p === places.es ? s + " " + shown : shown + (/[A-Za-z]$/.test(shown) || !english ? " " : "") + s;
    }
    if (o.style === "unit" && o.unit) s += " " + o.unit;
    return (n < 0 ? "-" : o.signDisplay === "always" || o.signDisplay === "exceptZero" && n > 0 ? "+" : "") + s;
  };
  const override = (proto, name, f) => hidden(proto, name, { value: f, writable: true });
  override(Number.prototype, "toLocaleString", function (l, o) { return number(+this, tagOf(l), o); });
  override(BigInt.prototype, "toLocaleString", function (l, o) { return number(BigInt(this), tagOf(l), o); });
  override(Date.prototype, "toLocaleString", function (l, o) { return date(this, tagOf(l), o, "any"); });
  override(Date.prototype, "toLocaleDateString", function (l, o) { return date(this, tagOf(l), o, "date"); });
  override(Date.prototype, "toLocaleTimeString", function (l, o) { return date(this, tagOf(l), o, "time"); });

  // A format can be made with or without new.
  const formatter = (make) => function Format(l, o) { return make(tagOf(l), o ?? {}); };
  const known = { supportedLocalesOf: (l) => [].concat(l) };
  const units = { id: { second: "detik", minute: "menit", hour: "jam", day: "hari", week: "minggu", month: "bulan", year: "tahun" } };
  global.Intl = {
    DateTimeFormat: Object.assign(formatter((tag, o) => ({
      format: (d) => date(new Date(d ?? Date.now()), tag, o, "date"), formatToParts: (d) => parts(d, tag, o, "date"),
      formatRange: (a, b) => date(new Date(a), tag, o, "date") + " – " + date(new Date(b), tag, o, "date"),
      resolvedOptions: () => ({ locale: tag, calendar: "gregory", numberingSystem: "latn", timeZone: o.timeZone ?? native.zone("", Date.now()).zone, ...o }),
    })), known),
    NumberFormat: Object.assign(formatter((tag, o) => ({ format: (n) => number(n, tag, o), formatToParts: (n) => [{ type: "integer", value: number(n, tag, o) }], resolvedOptions: () => ({ locale: tag, ...o }) })), known),
    RelativeTimeFormat: Object.assign(formatter((tag) => ({
      format(n, unit) {
        unit = unit.replace(/s$/, "");
        const v = number(Math.abs(n), tag), name = units[tag.slice(0, 2)]?.[unit];
        if (name) return n < 0 ? v + " " + name + " yang lalu" : "dalam " + v + " " + name;
        const s = v + " " + unit + (Math.abs(n) === 1 ? "" : "s");
        return n < 0 || Object.is(n, -0) ? s + " ago" : "in " + s;
      },
    })), known),
    PluralRules: Object.assign(formatter((tag) => ({ select: (n) => (tag.startsWith("en") && Math.abs(n) === 1 ? "one" : "other") })), known),
    ListFormat: Object.assign(formatter((tag, o) => ({
      format(l) {
        l = [...l];
        const word = tag.startsWith("id") ? (o.type === "disjunction" ? "atau" : "dan") : o.type === "disjunction" ? "or" : "and";
        if (l.length < 2) return l.join("");
        return l.slice(0, -1).join(", ") + (l.length > 2 ? ", " : " ") + word + " " + l[l.length - 1];
      },
    })), known),
    Collator: Object.assign(formatter((tag, o) => ({
      compare(a, b) {
        if (o.numeric) { const x = parseFloat(a), y = parseFloat(b); if (!Number.isNaN(x) && !Number.isNaN(y) && x !== y) return x - y; }
        if (o.sensitivity === "base" || o.sensitivity === "accent") [a, b] = [String(a).toLowerCase(), String(b).toLowerCase()];
        return a < b ? -1 : a > b ? 1 : 0;
      },
    })), known),
    Segmenter: Object.assign(formatter((tag, o) => ({
      segment(s) { let i = 0; return (o.granularity === "word" ? s.match(/[\p{L}\p{N}]+|[^\p{L}\p{N}]+/gu) ?? [] : Array.from(s)).map((segment) => { const x = { segment, index: i, input: s, isWordLike: /[\p{L}\p{N}]/u.test(segment) }; i += segment.length; return x; }); },
    })), known),
    getCanonicalLocales: (l) => [].concat(l ?? []),
    supportedValuesOf: () => [],
  };
  $.places = places;
})
