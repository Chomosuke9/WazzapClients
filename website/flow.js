'use strict'
// Flows as the app reads, checks and runs them: a port of internal/bot's
// file.go and flow.go, and of how the editor names and places blocks
// (internal/ui/flowblocks.go and flowcanvas.go). flowview.js draws them.
const Flow = (() => {
  const I = typeof module === 'undefined' ? Interactive : require('./interactive.js')
  const { trim } = I

  // A kind's name, its group in the editor's list, and the fields it reads.
  const kinds = {
    message: ['Message', 'start', 'lines match where chats from forMe cooldown'],
    joins: ['Someone joins', 'start', 'admin'],
    leaves: ['Someone leaves', 'start', 'admin'],
    reacted: ['Someone reacts', 'start', 'text'],
    clock: ['At a time', 'start', 'clock every day chat'],
    send: ['Send message', 'send', 'text quote to chat'],
    buttons: ['Send buttons', 'send', 'text lines'],
    interactive: ['Interactive message', 'send', 'message unit'],
    file: ['Send file', 'send', 'text path'],
    poll: ['Send poll', 'send', 'text lines multi'],
    snippet: ['Send snippet', 'send', 'snippet'],
    forward: ['Forward', 'send', 'chat'],
    react: ['React', 'send', 'text'],
    ask: ['Ask and wait', 'decide', 'text save want else unit'],
    if: ['If / Otherwise', 'decide', 'what match lines'],
    choose: ['Choose a way', 'decide', 'what match lines'],
    hours: ['Check the time', 'decide', 'clock until days'],
    repeat: ['Repeat', 'decide', 'num'],
    random: ['Pick at random', 'decide', 'num'],
    wait: ['Wait', 'decide', 'num unit'],
    set: ['Set a value', 'value', 'save text how keep'],
    web: ['Get from the web', 'value', 'text save part post body'],
    code: ['Run JavaScript', 'value', 'text save'],
    read: ['Mark as read', 'chat', ''],
    delete: ['Delete their message', 'chat', ''],
    group: ['Manage the group', 'chat', 'how'],
  }
  const known = (k) => Object.hasOwn(kinds, k)
  const nameOf = (b) => b.message ? I.types[b.message.type] || I.types[0] : kinds[b.kind][0]
  const starts = (b) => kinds[b.kind][1] === 'start'

  // What a file may hold: Go's names, and what's there.
  const button = { Kind: 'int', Label: 'str', ID: 'str', URL: 'str', Code: 'str', Phone: 'str', Flow: 'str', Params: 'str',
    Sections: [{ Title: 'str', Rows: [{ ID: 'str', Title: 'str', Description: 'str' }] }] }
  const header = { Kind: 'int', Title: 'str', Subtitle: 'str', File: 'str', Thumb: 'str', Lat: 'str', Lng: 'str' }
  const step = { Kind: 'int', ID: 'str', Label: 'str', Options: [{ Title: 'str', Default: 'bool' }], Multiple: 'bool', Custom: 'bool', Fields: [{ ID: 'str', Label: 'str', Required: 'bool', Default: 'str' }], Button: 'str' }
  step.Options[0].Follow = [step] // what a pill asks once it's chosen
  const message = { Type: 'int', Header: header, Body: 'str', Footer: 'str', Buttons: [button],
    Cards: [{ Header: header, Body: 'str', Footer: 'str', Buttons: [button] }], List: button,
    Offer: { Text: 'str', Code: 'str', URL: 'str', For: 'int' }, Form: { Button: 'str', Steps: [step] },
    Payment: { Kind: 'int', Button: 'str', Ref: 'str', Currency: 'str', Items: [{ Name: 'str', Price: 'str', Count: 'str' }], Tax: 'str', Shipping: 'str', Discount: 'str', Total: 'str',
      Methods: [{ Kind: 'int', URL: 'str', Code: 'str', Key: 'str', Name: 'str', Account: 'str', Number: 'str', NumberKind: 'str', Bank: 'str' }], Status: 'str', Paid: 'str', Title: 'str', Due: 'str', URL: 'str' }, CopyForMac: 'bool' }
  const block = { id: 'int', kind: 'str', x: 'int', y: 'int', text: 'str', lines: ['str'], match: 'str', where: 'str', chats: ['str'], from: 'str',
    forMe: 'bool', cooldown: 'int', admin: 'bool', what: 'str', save: 'str', part: 'str', path: 'str', clock: 'str', until: 'str', every: 'int',
    day: 'int', days: 'int', chat: 'str', num: 'int', unit: 'int', quote: 'bool', multi: 'bool', to: 'int', how: 'int', keep: 'int', want: 'int',
    else: 'str', post: 'bool', body: 'str', snippet: 'int', message: null }
  const whole = { wazzapFlow: 'int', name: 'str', about: 'str', blocks: [block], links: [{ from: 'int', port: 'int', to: 'int' }] }
  const renamed = { CopyForMac: 'mac', Description: 'desc' }
  const jsName = (k) => renamed[k] || (/^[A-Z]/.test(k) ? k.toLowerCase() : k)
  const zero = (spec) => spec === 'int' ? 0 : spec === 'str' ? '' : spec === 'bool' ? false : Array.isArray(spec) ? [] : spec && decode(spec, null)
  const typeOf = (v) => Array.isArray(v) ? 'a list' : v === null ? 'null' : { string: 'text', number: 'a number', boolean: 'true or false', object: 'an object' }[typeof v]
  const wanted = { int: 'a whole number', str: 'text', bool: 'true or false' }
  class Bad extends Error {}

  // decode reads v as Go would: names in any capitals, null as nothing. at
  // says where it is, and odd is told of a name that means nothing.
  const decode = (spec, v, at = '', odd = () => {}) => {
    if (typeof spec === 'string') {
      if (v === null) return zero(spec)
      const ok = spec === 'int' ? Number.isInteger(v) : typeof v === (spec === 'str' ? 'string' : 'boolean')
      if (!ok) throw new Bad(`${at} should be ${wanted[spec]}, not ${typeof v === 'number' ? v : typeOf(v)}.`)
      return v
    }
    if (Array.isArray(spec)) {
      if (v === null) return []
      if (!Array.isArray(v)) throw new Bad(`${at} should be a list, not ${typeOf(v)}.`)
      return v.map((x, i) => decode(spec[0], x, spec[0] === block ? `Block ${x?.id ?? i + 1}` : `${at}, number ${i + 1},`, odd))
    }
    const out = {}
    for (const [k, s] of Object.entries(spec)) out[jsName(k)] = zero(s)
    if (v === null) return out
    if (typeof v !== 'object' || Array.isArray(v)) throw new Bad(`${at || 'The file'} should be an object, not ${typeOf(v)}.`)
    const names = Object.keys(spec)
    for (const [k, x] of Object.entries(v)) {
      const name = Object.hasOwn(spec, k) ? k : names.find((n) => n.toLowerCase() === k.toLowerCase())
      const where = `${at ? `${at}: ` : ''}“${name ?? k}”`
      if (!name) odd(k, names, at, v)
      else if (name === 'message') out.message = x === null ? null : decode(message, x, where, odd)
      else out[jsName(name)] = decode(spec[name], x, where, odd)
    }
    return out
  }

  // How far apart two words are, to say what a mistyped one may have been.
  const near = (a, list) => {
    const far = (x, y) => {
      let row = [...Array(y.length + 1).keys()]
      for (let i = 1; i <= x.length; i++) {
        const next = [i]
        for (let j = 1; j <= y.length; j++) next[j] = Math.min(next[j - 1] + 1, row[j] + 1, row[j - 1] + (x[i - 1] !== y[j - 1]))
        row = next
      }
      return row[y.length]
    }
    const [d, best] = list.map((n) => [far(a.toLowerCase(), n.toLowerCase()), n]).sort((x, y) => x[0] - y[0])[0] || [9]
    return d <= Math.max(1, Math.floor(a.length / 3)) ? best : ''
  }

  const maxFile = 4 << 20, maxBlocks = 2000
  const fields = (s) => s.split(/\s+/).filter(Boolean)
  const cutTo = (s, n, more = '') => [...s].length > n ? [...s].slice(0, n).join('') + more : s

  // read is a flow's file as the app imports it: {name, about, flow, lost,
  // odd}, or {error}. lost are the wires left out, each with why, and odd
  // what nothing reads. With loose, the version isn't needed: a recipe's.
  const read = (text, loose = false) => {
    const bad = (error) => ({ error })
    text = text.replace(/^\ufeff/, '')
    if (new Blob([text]).size > maxFile) return bad('It\'s over 4 MB.')
    let v
    try { v = JSON.parse(text) } catch (e) { return bad(`It isn't valid JSON. ${e.message.replace(/^JSON\.parse: /, '')}${/[.!]$/.test(e.message) ? '' : '.'}`) }
    if (v === null || typeof v !== 'object' || Array.isArray(v)) return bad("It isn't a flow of this app.")
    const is = Object.entries(v).findLast(([k]) => k.toLowerCase() === 'wazzapflow')?.[1]
    if (!loose || is !== undefined) {
      if (!Number.isInteger(is) || is < 1) return bad('It isn\'t a flow of this app: that begins with "wazzapFlow": 1.')
      if (is > 1) return bad('It was made by a newer version of this app. Update to import it.')
    }
    const odd = []
    let x
    try {
      x = decode(whole, v, '', (k, names, at, o) => {
        const like = near(k, names)
        odd.push({ block: at.startsWith('Block ') ? o.id : 0, text: `Nothing reads “${k}”${like && !Object.keys(o).some((n) => n.toLowerCase() === like.toLowerCase()) ? `. Did you mean “${like}”?` : ', so it does nothing.'}` })
      })
    } catch (e) {
      if (e instanceof Bad) return bad(e.message)
      throw e
    }
    if (!x.blocks.length) return bad('It has no blocks.')
    if (x.blocks.length > maxBlocks) return bad('It has too many blocks.')
    const ids = new Map()
    for (const b of x.blocks) {
      if (b.id < 1 || b.id > 2 ** 30) return bad(b.id ? `A block's “id” is ${b.id}. They count from 1.` : `A block has no “id”${b.kind ? `: a “${cutTo(b.kind, 30)}”` : ''}. Give each a number of its own, from 1.`)
      if (ids.has(b.id)) return bad(`Two blocks have the number ${b.id}.`)
      if (!known(b.kind)) return bad(`Block ${b.id} is of a kind the app doesn't know, “${cutTo(b.kind, 30)}”.${near(b.kind, Object.keys(kinds)) ? ` Did you mean “${near(b.kind, Object.keys(kinds))}”?` : ''}`)
      b.x = Math.min(Math.max(b.x, -1e6), 1e6)
      b.y = Math.min(Math.max(b.y, -1e6), 1e6)
      // What's of someone's account or computer isn't taken.
      Object.assign(b, { chat: '', chats: [], path: '', snippet: 0 })
      if (b.message) for (const h of [b.message.header, ...b.message.cards.map((c) => c.header)]) h.file = ''
      ids.set(b.id, b)
    }
    const lost = [], used = new Set()
    const links = x.links.filter((l) => {
      const a = ids.get(l.from), b = ids.get(l.to), key = `${l.from} ${l.port}`
      const n = a ? paths(a).length : 0
      const why = !a ? `there's no block ${l.from}` : !b ? `there's no block ${l.to}` : starts(b) ? `block ${l.to} is a start, and nothing leads to one`
        : l.port < 0 || l.port >= n ? `block ${l.from} has ${n === 1 ? 'only port 0' : `ports 0 to ${n - 1}`}`
          : used.has(key) ? `port ${l.port} of block ${l.from} has a wire already` : ''
      if (why) lost.push({ block: b ? l.to : a ? l.from : 0, link: l, text: `The wire from block ${l.from}${l.port ? `, port ${l.port},` : ''} to block ${l.to} is left out: ${why}.` })
      else used.add(key)
      return !why
    })
    return { name: cutTo(fields(x.name).join(' '), 60) || 'Flow', about: cutTo(fields(x.about).join(' '), 200, '…'), flow: { blocks: x.blocks, links }, lost, odd }
  }

  // The ways on from a block: their names, or one without a name.
  const answers = (m) => m ? I.answers(structuredClone(m)) : []
  const paths = (b) => {
    const named = (what) => b.lines.map((s, i) => trim(s) || `${what} ${i + 1}`)
    switch (b.kind) {
      case 'buttons': return named('Button')
      case 'interactive': {
        const as = answers(b.message)
        return as.length ? [...as.map((a, i) => a.label || `Choice ${i + 1}`), 'No answer'] : ['']
      }
      case 'ask': return ['Answered', 'No answer']
      case 'if': case 'hours': return ['Yes', 'No']
      case 'choose': return [...named('Way'), 'Otherwise']
      case 'repeat': return ['Each time', 'Done']
      case 'random': return Array.from({ length: Math.max(b.num, 2) }, (_, i) => `Way ${i + 1}`)
      case 'web': return ['Worked', "Didn't work"]
    }
    return ['']
  }
  const forks = (b) => b.kind === 'buttons' || paths(b)[0] !== ''

  const words = (b) => b.lines.map(trim).filter(Boolean)
  const saves = (b) => {
    if (b.kind === 'repeat') return 'turn'
    return ['ask', 'web', 'set', 'code'].includes(b.kind) ? b.save.replace(/^[{} \t\n]+|[{} \t\n]+$/g, '').toLowerCase().replaceAll(' ', '_') : ''
  }

  // All a block keeps something in: a form's answers have a value each.
  const keeps = (b) => [...saves(b) ? [saves(b)] : [], ...b.kind === 'interactive' ? answers(b.message).flatMap((a) => (a.form || []).map((q) => q.id)) : []]

  // A pattern of Go's as JavaScript's, or null for one Go doesn't take.
  const pattern = (s) => {
    if (/\(\?<?[=!]|(?<!\\)(\\\\)*\\[1-9k]/.test(s)) return null
    s = s.replace(/^\(\?[ism]+\)/, '').replaceAll('(?P<', '(?<').replaceAll('\\z', '$').replaceAll('\\A', '^')
    try { return new RegExp(s, 'i') } catch { return null }
  }
  const clockTime = (s) => {
    const m = /^([+-]?\d+):([+-]?\d+)$/.exec(trim(s))
    if (!m || m[2].length !== 2) return null
    const h = Number(m[1]), min = Number(m[2])
    return h >= 0 && h < 24 && min >= 0 && min < 60 ? h * 60 + min : null
  }
  // An address is checked with letters where its {values} go.
  const plainVars = (s) => s.replace(/\{[\p{L}\p{M}\p{Nd}_]+\}/gu, 'x')
  // The host of a web address, "" for one that isn't. any takes ftp:// too.
  const hostOf = (s, any) => {
    s = trim(s)
    const m = /^[a-z][a-z\d+.-]*:\/\/(?:[^/?#@]*@)?((?:\[[\da-f:.]+\]|[^/?#:[\]\s"<>\\^`{|}%]+)(?::\d*)?)(?=[/?#]|$)/i.exec(s)
    if (!any && !/^https?:/i.test(s)) return ''
    return !m || /[\x00-\x1f\x7f]/.test(s) || /%(?![\da-f]{2})/i.test(s.replace(/[?#].*/s, '')) ? '' : m[1]
  }

  // What a block still needs, "" when nothing.
  const missing = (b) => {
    const empty = !trim(b.text)
    switch (b.kind) {
      case 'message': case 'if': {
        if (b.kind === 'message' && b.where === 'chosen' && !b.chats.length) return 'Choose a chat'
        if (b.match === 'any' || b.match === 'empty') return ''
        const ws = words(b)
        if (!ws.length) return b.kind === 'if' ? 'Write what to look for' : 'Write what the message says'
        return b.match === 'regex' && ws.some((w) => !pattern(w)) ? "That pattern doesn't work" : ''
      }
      case 'clock': return clockTime(b.clock) === null ? 'Write a time, like 09:00' : b.chat ? '' : 'Choose a chat'
      case 'send': return empty ? 'Write the message' : b.to === 2 && !b.chat ? 'Choose a chat' : ''
      case 'forward': return b.chat ? '' : 'Choose a chat'
      case 'buttons': case 'choose': case 'poll': {
        const [one, two] = { buttons: ['Name every button', 'Two buttons have the same name'], choose: ['Write what each way is for', 'Two ways are the same'], poll: ['Write every option', 'Two options are the same'] }[b.kind]
        const seen = new Set()
        for (const s of b.lines.map(trim)) {
          if (!s) return one
          if (seen.has(s)) return two
          seen.add(s)
        }
        if (b.kind === 'buttons' && empty) return 'Write the text over the buttons'
        if (b.kind === 'poll' && empty) return 'Write the question'
        return b.kind === 'poll' && b.lines.length < 2 ? 'A poll needs two options' : ''
      }
      case 'interactive': {
        if (!b.message) return 'Write the message'
        const d = structuredClone(b.message)
        I.answers(d)
        const [p] = I.problems(d)
        return p?.hard ? p.text.replace(/\.$/, '') : ''
      }
      case 'file': return b.path ? '' : 'Choose a file'
      case 'snippet': return b.snippet ? '' : 'Choose a snippet'
      case 'react': return empty ? 'Choose an emoji' : ''
      case 'ask': return empty ? 'Write the question' : ''
      case 'hours': return clockTime(b.clock) === null || clockTime(b.until) === null ? 'Write both times, like 09:00' : ''
      case 'wait': return b.num < 1 ? 'Write how long' : ''
      case 'repeat': return b.num < 1 ? 'Write how many times' : ''
      case 'set': return !saves(b) ? 'Name the value' : b.how === 4 && empty ? 'Write what to pick from, one a line' : b.how === 5 && !/[\d{]/.test(b.text) ? 'Write two numbers, like 1 to 100' : ''
      case 'web': return empty ? 'Write the address' : hostOf(plainVars(b.text)) ? '' : 'The address starts with https://'
      case 'code': return empty ? 'Write the code' : ''
    }
    return ''
  }
  // Those that whoever imports it chooses: a file never has them.
  const later = (b) => /^Choose (a chat|a file|a snippet|the header's file|its (image|video))$/.test(missing(b).replace(/^Card \d+: c/, 'C'))

  const link = (f, id, port) => f.links.find((l) => l.from === id && l.port === port)
  const blockOf = (f, id) => f.blocks.find((b) => b.id === id)
  const next = (f, id, port) => { const l = link(f, id, port); return l && blockOf(f, l.to) }

  // Values.
  const names = (text) => [...new Set([...text.matchAll(/\\?\{([\p{L}\p{M}\p{Nd}_]+)\}/gu)].filter((m) => m[0][0] !== '\\').map((m) => m[1].toLowerCase()))]
  const always = ['name', 'first', 'chat', 'me', 'quote', 'greeting', 'date', 'time', 'day', 'text', 'args', 'match', 'sender', 'mention', ...Array.from({ length: 9 }, (_, i) => `arg${i + 1}`)]
  const sometimes = ['button', 'button_id', 'emoji', 'turn', 'lat', 'lng', 'place', 'map']
  const setsVar = (b, name) => b.kind === 'code' && new RegExp(`\\bvars(\\.|\\[["'\`])${name}(?![\\p{L}\\p{M}\\p{Nd}_])`, 'iu').test(b.text)
  // map is a message with f done to each of its texts.
  const mapTexts = (v, f, key = '') => typeof v === 'string' ? ['file', 'status', 'paid', 'account', 'numberkind'].includes(key) ? v : f(v)
    : Array.isArray(v) ? v.map((x) => mapTexts(x, f)) : v && typeof v === 'object' ? Object.fromEntries(Object.entries(v).map(([k, x]) => [k, mapTexts(x, f, k)])) : v
  const texts = (b) => {
    const out = [...b.kind === 'code' ? [] : [b.text], b.body, b.else, ...b.lines]
    if (b.message) mapTexts(b.message, (s) => { out.push(s); return s })
    return out
  }
  const expand = (text, vars) => {
    let out = ''
    for (let i = 0; i < text.length; i++) {
      if (text[i] === '\\' && text[i + 1] === '{') { out += '{'; i++; continue }
      const end = text[i] === '{' ? text.indexOf('}', i + 1) : -1
      const key = end > i + 1 ? text.slice(i + 1, end).toLowerCase() : ''
      if (key && Object.hasOwn(vars, key)) { out += vars[key]; i = end } else out += text[i]
    }
    return out
  }
  // blanks empties the values a block asks for that nothing gave on the way.
  const blanks = (f, b, vars) => {
    const out = []
    for (const n of texts(b).flatMap(names)) {
      if (Object.hasOwn(vars, n) || n === saves(b)) continue
      if (sometimes.includes(n) || f.blocks.some((o) => keeps(o).includes(n) || setsVar(o, n))) { vars[n] = ''; out.push(n) }
    }
    return out
  }
  const two = (n) => String(n).padStart(2, '0')
  const values = (hit, { text = '', sender = '', chat = '', me = '', now = new Date() }) => {
    const h = now.getHours(), long = (o) => new Intl.DateTimeFormat('en-GB', o).format(now)
    const v = { name: sender, first: fields(sender)[0] || sender, chat, me, quote: text, greeting: h >= 4 && h < 12 ? 'Good morning' : h >= 12 && h < 18 ? 'Good afternoon' : 'Good evening',
      date: long({ day: 'numeric', month: 'long', year: 'numeric' }), time: `${two(h)}:${two(now.getMinutes())}`, day: long({ weekday: 'long' }),
      text, args: hit.rest, match: hit.match, sender, mention: `@${sender}` }
    for (let i = 0; i < 9; i++) v[`arg${i + 1}`] = hit.args[i] || ''
    return v
  }

  // matches reads a message as a rule does: {match, args, rest}, or null.
  const matches = (b, text) => {
    text = trim(text)
    const after = (match, rest) => ({ match, rest: trim(rest), args: fields(rest) })
    if (b.match === 'any') return after('', text)
    if (!text) return null
    const same = (x, y) => x.toLowerCase() === y.toLowerCase()
    for (const w of words(b)) {
      const n = [...w].length, chars = [...text]
      if (b.match === 'exact') { if (same(text, w)) return after(text, '') }
      else if (b.match === 'starts') {
        const head = chars.slice(0, n).join('')
        if (same(head, w)) return after(head, text.slice(head.length))
      } else if (b.match === 'command') {
        const [first] = /^[^ \n\t]*/.exec(text)
        if (same(first, w)) return after(first, text.slice(first.length))
      } else if (b.match === 'regex') {
        const m = pattern(w)?.exec(text)
        if (m) return { match: m[0], args: m.slice(1).map((s) => s || ''), rest: m.slice(1).map((s) => s || '').join(' ') }
      } else {
        for (let i = 0; i + n <= chars.length; i++) {
          const here = chars.slice(i, i + n).join('')
          if (same(here, w)) return after(here, chars.slice(i + n).join(''))
        }
      }
    }
    return null
  }

  const number = (s) => {
    s = trim(s)
    if (!s.includes('.')) s = s.replace(',', '.')
    const v = /^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i.test(s = s.replace(/(?<=\d)_(?=\d)/g, '')) ? Number(s) : NaN
    return Math.abs(v) < 1e300 ? v : NaN
  }
  const fits = (b, v, vars) => {
    v = trim(v || '')
    if (b.match === 'empty') return !v
    const c = { ...b, lines: b.match === 'regex' ? b.lines : b.lines.map((w) => expand(w, vars)) }
    if (b.match !== 'more' && b.match !== 'less') return !!matches(c, v)
    const n = number(v)
    return words(c).some((w) => b.match === 'more' ? n > number(w) : n < number(w))
  }
  const choices = (text) => text.split('\n').map(trim).filter(Boolean)
  const any = (n) => Math.floor(Math.random() * n)
  const plain = (n) => {
    let v = String(n)
    if (v.includes('e')) v = Math.abs(n) < 1 ? n.toFixed(20) : String(BigInt(n))
    const i = v.indexOf('.')
    if (i >= 0 && v.length - i > 10) v = n.toFixed(9)
    return v.includes('.') ? v.replace(/\.?0+$/, '') : v
  }
  const between = (text) => {
    const ns = (text.match(/\d{1,9}/g) || []).slice(0, 2).map(Number)
    let [lo, hi] = ns.length === 2 ? ns : [1, ns[0] ?? 1]
    if (lo > hi) [lo, hi] = [hi, lo]
    return lo + any(hi - lo + 1)
  }
  const within = (b, now) => {
    const from = clockTime(b.clock) || 0, to = clockTime(b.until) || 0, at = now.getHours() * 60 + now.getMinutes(), day = now.getDay()
    const on = (d) => !b.days || !!(b.days & 1 << d)
    if (from < to) return at >= from && at < to && on(day)
    return at >= from && on(day) || at < to && on((day + 6) % 7)
  }

  // decide runs a block that only thinks: {port, note}, or null for one that
  // does something else. It sets what it keeps in vars.
  const decide = (b, vars, turns, now = new Date()) => {
    const yes = (is) => is ? { port: 0, note: 'Yes' } : { port: 1, note: 'No' }
    switch (b.kind) {
      case 'if': return yes(fits(b, vars[b.what], vars))
      case 'choose': {
        const i = b.lines.findIndex((s) => fits({ ...b, lines: [s] }, vars[b.what], vars))
        return i < 0 ? { port: b.lines.length, note: 'Otherwise' } : { port: i, note: paths(b)[i] }
      }
      case 'hours': return yes(within(b, now))
      case 'repeat': {
        const n = (turns[b.id] || 0) + 1
        if (n > b.num) { delete turns[b.id]; return { port: 1, note: 'Done' } }
        turns[b.id] = n
        vars.turn = String(n)
        return { port: 0, note: `${n} of ${b.num}` }
      }
      case 'random': { const i = any(Math.max(b.num, 2)); return { port: i, note: paths(b)[i] } }
      case 'set': {
        const k = saves(b), was = vars[k] || '', lines = choices(b.text)
        let v = expand(b.how === 4 ? (lines[any(lines.length)] || '').replaceAll('\\n', '\n') : b.text, vars)
        if (b.how === 1 || b.how === 2) v = plain((number(was) || 0) + (b.how === 1 ? 1 : -1) * (number(v) || 0))
        else if (b.how === 3) v = was + v
        else if (b.how === 5) v = String(between(v))
        vars[k] = v
        return { port: 0, note: `{${k}} is ${v}` }
      }
    }
    return null
  }
  const accepts = (b, text) => {
    text = trim(text)
    switch (b.want) {
      case 1: return !Number.isNaN(number(text))
      case 2: return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(text)
      case 3: return /^\+?[\d\s().-]{6,24}$/.test(text)
      case 4: return hostOf(text) !== ''
    }
    return true
  }
  const wrong = (b, vars) => trim(expand(trim(b.else) ? b.else : ['', 'Please answer with a number.', 'Please answer with an email address.', 'Please answer with a phone number.', 'Please answer with a link.'][b.want] || '', vars))
  // The message a block with buttons sends, and the ways to answer it.
  const draft = (b, vars) => {
    const fill = (s) => expand(s, vars)
    if (b.kind !== 'buttons') {
      const c = structuredClone(b.message)
      if (I.types[c.type] === 'Form') I.nameForm(c.form) // its answers go by the names they have here
      const d = mapTexts(c, fill)
      return { d, ways: I.answers(d) }
    }
    const d = decode(message, null)
    d.body = trim(fill(b.text))
    d.buttons = b.lines.map((s) => ({ ...decode(button, null), label: trim(fill(s)) }))
    return { d, ways: I.answers(d) }
  }

  // Words for the cards.
  const units = ['second', 'minute', 'hour'], every = ['once', 'every day', 'weekdays', 'every week'], days = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
  const patience = ['1 minute', '10 minutes', '1 hour', '1 day']
  const manage = ['Remove them', 'Make them an admin', 'Dismiss them as admin', 'Only admins can send', 'Everyone can send']
  const at = (list, i) => list[Math.min(Math.max(i, 0), list.length - 1)]
  const subject = (s) => ({ text: 'Their message', name: 'Their name', button: 'The button pressed', chat: 'The chat' })[s] || `{${s}}`
  const capital = (s) => s.slice(0, 1).toUpperCase() + s.slice(1)
  const verbs = { exact: 'is exactly ', starts: 'starts with ', regex: 'fits ', command: 'is the command ', more: 'is more than ', less: 'is less than ' }
  // What a block does, as the editor says it on the canvas.
  const about = (b) => {
    const quoted = (verb) => verb + words(b).map((w) => `“${w}”`).join(' or ')
    const verb = verbs[b.match] || '', text = trim(b.text), many = (n, s) => `${n} ${s}${n === 1 ? '' : 's'}`
    switch (b.kind) {
      case 'message': return (b.match === 'any' ? 'Any message' : quoted(capital(verb))) + ({ private: ' in a private chat', groups: ' in a group', chosen: ' in a chat' }[b.where] || '') +
        (b.forMe ? ', for you' : '') + ({ me: ', from you', everyone: ', from anyone' }[b.from] || '')
      case 'joins': case 'leaves': return b.admin ? 'A group you administer' : 'Any group'
      case 'clock': return `${trim(b.clock)}, ${b.every === 3 ? `every ${at(days, b.day)}` : at(every, b.every)}`
      case 'reacted': return text ? `With ${text}` : 'With any emoji'
      case 'send': return { 1: 'In private: ', 2: 'To a chat: ' }[b.to] ? { 1: 'In private: ', 2: 'To a chat: ' }[b.to] + text : text
      case 'interactive': return b.message ? fields(b.message.body).join(' ') || nameOf(b) : ''
      case 'forward': return 'To a chat'
      case 'snippet': return 'A saved message'
      case 'choose': { const s = subject(b.what); return `By ${s.slice(0, 1).toLowerCase()}${s.slice(1)}` }
      case 'hours': return `${trim(b.clock)} to ${trim(b.until)}${days.filter((_, d) => b.days & 1 << d).map((d) => `, ${d}`).join('')}`
      case 'repeat': return many(b.num, 'time')
      case 'random': return `Any of ${Math.max(b.num, 2)} ways`
      case 'set': return `{${saves(b)}}${{ 1: ` + ${text}`, 2: ` − ${text}`, 3: `, then ${text}`, 4: ` = one of ${choices(b.text).length} at random`, 5: ` = a random number, ${text}` }[b.how] || ` = ${text}`}`
      case 'read': return 'Marks the chat as read'
      case 'delete': return "Deletes it for everyone, where you're an admin"
      case 'group': return at(manage, b.how)
      case 'file': return text || 'A file'
      case 'if': return b.match === 'empty' ? `${subject(b.what)} is empty` : `${subject(b.what)} ${quoted(verb || 'contains ')}`
      case 'wait': return many(b.num, at(units, b.unit))
      case 'web': return text.slice(text.indexOf('://') + 3)
    }
    return text
  }

  // Places. Sizes are the editor's, in its dp.
  const size = { w: 200, head: 44, row: 17, path: 26, foot: 11, gap: 60, grid: 20 }
  const pathsTop = (b, tall) => size.head + size.row + 5 + (tall ? size.row : 0)
  const height = (b, tall) => pathsTop(b, tall) + size.foot - 5 + (forks(b) ? paths(b).length * size.path + 2 : 0)
  const outY = (b, i, tall) => forks(b) ? pathsTop(b, tall) + i * size.path + size.path / 2 : size.head / 2
  // stacked: whether the blocks have no places of their own.
  const stacked = (f) => f.blocks.length > 1 && f.blocks.every((b) => b.x === f.blocks[0].x && b.y === f.blocks[0].y)
  // tidy lays the flow out from left to right, each block a column after the
  // last one that leads to it. tall says which take two lines.
  const tidy = (f, tall = () => false) => {
    const out = new Map(f.blocks.map((b) => [b.id, []])), led = new Set(f.links.map((l) => l.to))
    for (const l of f.links) out.get(l.from).push(l)
    for (const ls of out.values()) ls.sort((a, b) => a.port - b.port)
    const rank = (b) => starts(b) ? 0 : led.has(b.id) ? 2 : 1
    const roots = [...f.blocks].sort((a, b) => rank(a) - rank(b) || a.y - b.y || a.id - b.id)
    const back = new Set(), state = {}, order = []
    // Without recursion: a flow may be 2000 blocks long.
    const visit = (id) => {
      const todo = [[id, 0]]
      state[id] = 1
      while (todo.length) {
        const top = todo.at(-1), l = out.get(top[0])[top[1]++]
        if (!l) { state[top[0]] = 2; order.push(top[0]); todo.pop() } else if (!state[l.to]) { state[l.to] = 1; todo.push([l.to, 0]) } else if (state[l.to] === 1) back.add(l)
      }
    }
    for (const b of roots) if (!state[b.id]) visit(b.id)
    const col = {}
    for (const id of order.reverse()) for (const l of out.get(id)) if (!back.has(l)) col[l.to] = Math.max(col[l.to] || 0, (col[id] || 0) + 1)
    const to = new Map(), at = new Map(f.blocks.map((b) => [b.id, b])), g = size.grid
    const place = (id, top) => {
      const todo = [{ id, top, i: 0, row: top }]
      let row = top
      const put = (t) => to.set(t.id, { x: (col[t.id] || 0) * (size.w + size.gap), y: t.top })
      put(todo[0])
      while (todo.length) {
        const t = todo.at(-1), l = out.get(t.id)[t.i++]
        if (l) {
          if (!to.has(l.to) && !back.has(l)) { const n = { id: l.to, top: t.row, i: 0, row: t.row }; put(n); todo.push(n) }
          continue
        }
        todo.pop()
        const b = at.get(t.id)
        row = Math.max(t.top + Math.floor((height(b, tall(b)) + 2 * g - 1) / g) * g + g, t.row)
        if (todo.length) todo.at(-1).row = row
      }
      return row
    }
    let row = 0
    for (const b of roots) if (!to.has(b.id)) row = place(b.id, row)
    return to
  }

  // The blocks that lead to one.
  const before = (f, id) => {
    const seen = new Set(), todo = [id]
    while (todo.length) for (const l of f.links.filter((l) => l.to === todo[0]).concat(todo.shift() && [])) if (!seen.has(l.from)) { seen.add(l.from); todo.push(l.from) }
    return seen
  }

  const list = (a, or = 'and') => a.length < 2 ? a.join('') : `${a.slice(0, -1).join(', ')} ${or} ${a.at(-1)}`
  const options = { match: ['contains', 'exact', 'starts', 'command', 'regex', 'any', 'more', 'less', 'empty'], where: ['private', 'groups', 'chosen'], from: ['everyone', 'me'] }
  const most = { every: 3, day: 6, to: 2, how: { set: 5, group: 4 }, keep: 3, want: 4, unit: { wait: 2, ask: 3, interactive: 3 } }
  // What new blocks have in the editor whatever their kind, so its files too.
  const usual = { match: 'contains', what: 'text', num: 2, unit: 1 }

  // slipIn is what's wrong with code, "" for nothing or where a page may not
  // compile any. It isn't run.
  const Async = (async () => {}).constructor
  const slipIn = (code) => {
    try { new Async(code) } catch (e) { return e instanceof SyntaxError ? e.message : '' }
    return ''
  }

  // review says what's wrong with a flow, or may not be meant: {block, how,
  // text}. how is "stop" for what keeps it from being turned on, "choose"
  // for what's chosen after importing it, "warn" and "note".
  const review = (r) => {
    const f = r.flow, out = []
    const say = (how, block, text) => out.push({ how, block, text })
    // Only what a start leads to has to be ready.
    const live = new Set(), todo = f.blocks.filter((b) => starts(b) && link(f, b.id, 0)).map((b) => b.id)
    for (const id of todo) {
      if (live.has(id)) continue
      live.add(id)
      todo.push(...f.links.filter((l) => l.from === id).map((l) => l.to))
    }
    if (!live.size) say('stop', 0, 'No start leads anywhere. Connect one, such as a “message”, to what it does.')
    for (const x of r.lost) say('warn', x.block, x.text)
    for (const x of r.odd) say('warn', x.block, x.text)
    for (const b of f.blocks) {
      const m = missing(b)
      if (m) say(later(b) ? 'choose' : live.has(b.id) ? 'stop' : 'warn', b.id, `${m}.`)
      if (starts(b) ? !link(f, b.id, 0) : !f.links.some((l) => l.to === b.id)) say('warn', b.id, starts(b) ? 'Nothing happens after it.' : 'Nothing leads to it, so it never runs.')
      const reads = kinds[b.kind][2].split(' ')
      const idle = Object.keys(block).filter((k) => !['id', 'kind', 'x', 'y', 'chat', 'chats', 'path', 'snippet'].includes(k) && !reads.includes(k) && (Array.isArray(b[k]) ? b[k].length : b[k]) && b[k] !== usual[k])
      if (idle.length) say('warn', b.id, `${list(idle.map((k) => `“${k}”`))} ${idle.length > 1 ? 'do' : 'does'} nothing in a “${b.kind}” block.`)
      for (const [k, good] of Object.entries(options)) {
        if (reads.includes(k) && b[k] && !good.includes(b[k])) say('warn', b.id, `“${k}” can't be “${cutTo(b[k], 30)}”: use ${list((k === 'match' && b.kind === 'message' ? good.slice(0, 6) : k === 'where' ? good.slice(0, 2) : good).map((g) => `“${g}”`), 'or')}.`)
      }
      for (const [k, n] of Object.entries(most)) {
        const top = typeof n === 'number' ? n : n[b.kind]
        if (reads.includes(k) && top !== undefined && (b[k] < 0 || b[k] > top)) say('warn', b.id, `“${k}” is ${b[k]}, and goes from 0 to ${top}.`)
      }
      if (b.kind === 'message' && b.match === 'command' && !b.from) say('warn', b.id, 'It answers other people only. Add "from": "everyone" to use the command yourself.')
      if (b.kind === 'message' && b.match === 'command') for (const w of words(b)) if (/\s/.test(w)) say('warn', b.id, `A command is one word, so “${cutTo(w, 40)}” never fits.`)
      if (['if', 'choose'].includes(b.kind) && !b.what) say('warn', b.id, '“what” is empty: write which value it looks at, such as "args".')
      if (b.kind === 'choose' && !b.lines.length) say('warn', b.id, 'It has no “lines”, so it always goes Otherwise.')
      if (b.kind === 'buttons' && !b.lines.length) say('warn', b.id, 'It has no “lines”, so there are no buttons.')
      if (b.kind === 'buttons' && b.lines.length > 3) say('warn', b.id, "WhatsApp Web doesn't show a message with more than 3 such buttons.")
      const slip = b.kind === 'code' && trim(b.text) && slipIn(b.text)
      if (slip) say(live.has(b.id) ? 'stop' : 'warn', b.id, `The code isn't JavaScript: ${slip.replace(/\.$/, '')}.`)
      if (b.kind === 'code' && saves(b) && !/\breturn\b/.test(b.text)) say('warn', b.id, `The code returns nothing, so {${saves(b)}} stays empty.`)
      if (b.kind === 'random' && b.num > 6) say('note', b.id, 'The editor makes at most 6 ways.')
      const past = before(f, b.id)
      const have = f.blocks.filter((o) => past.has(o.id) || !past.size && !starts(b))
      const gives = (o, n) => keeps(o).includes(n) || setsVar(o, n) || o.kind === 'set' && o.keep && saves(o) === n
      // \u{fe0f} is a character, and {2} in a pattern a number of times.
      const inText = (s) => names(s.replace(/\\[upPx]\{\w+\}/g, '').replace(b.match === 'regex' ? /\{\d+\}/g : /$^/, ''))
      const asks = [...new Set([...texts(b).flatMap(inText), ...['if', 'choose'].includes(b.kind) && b.what ? [b.what] : []])]
      for (const n of asks) {
        if (always.includes(n) || sometimes.includes(n) || n === saves(b) || have.some((o) => gives(o, n))) continue
        // A value kept for good is there from an earlier run too.
        if (f.blocks.some((o) => gives(o, n) && o.kind === 'set' && o.keep)) continue
        if (f.blocks.some((o) => gives(o, n))) say('warn', b.id, `No block before it gives {${n}}, so it's empty here.`)
        else if (n === b.what && n !== n.toLowerCase()) say('warn', b.id, `Values are in lowercase: write "${n.toLowerCase()}".`)
        else say('warn', b.id, n === b.what && /[{}]/.test(n) ? '“what” is a name without braces.' : `Nothing gives {${n}}${near(n, [...always.slice(0, 14), ...f.blocks.flatMap(keeps)]) ? `. Did you mean {${near(n, [...always.slice(0, 14), ...f.blocks.flatMap(keeps)])}}?` : `: ${n === b.what ? "it's always empty." : 'it is sent as it is.'}`}`)
      }
      const open = forks(b) && live.has(b.id) ? paths(b).filter((_, i) => !link(f, b.id, i)) : []
      if (open.length) say('note', b.id, `The flow ends at ${list(open.map((p) => `“${p}”`))}.`)
    }
    return out
  }

  // What a flow can do that whoever gets it should know.
  const powers = (f) => {
    const out = new Set(), has = (k, test = () => true) => f.blocks.some((b) => b.kind === k && test(b))
    if (has('code')) out.add('run JavaScript')
    for (const b of f.blocks.filter((b) => b.kind === 'web')) {
      const [, host = ''] = /:\/\/([^/?#]*)/.exec(b.text) || []
      out.add(`open ${hostOf(plainVars(b.text), true) && !host.includes('{') ? hostOf(plainVars(b.text), true) : "a site that depends on what's written"}`)
    }
    for (const b of f.blocks) {
      if (b.kind === 'delete') out.add('delete messages')
      if (b.kind === 'group') out.add(b.how ? 'change groups and their admins' : 'remove people from groups')
    }
    return [...out]
  }

  // The name of the file a flow goes in.
  const fileName = (name) => ((name.toLowerCase().match(/[a-z0-9]+/g) || []).join('-').slice(0, 60).replace(/^-+|-+$/g, '') || 'flow') + '.flow.json'

  return { kinds, size, patience, manage, read, paths, forks, starts, words, saves, keeps, missing, later, link, blockOf, next, names, expand, blanks, values, matches, fits, decide, accepts, wrong, draft,
    nameOf, about, height, pathsTop, outY, stacked, tidy, review, powers, fileName, list }
})()
if (typeof module !== 'undefined') module.exports = Flow
