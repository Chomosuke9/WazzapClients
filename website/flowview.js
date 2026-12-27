'use strict'
// Flows on the page: the showcase's, and the ones in the docs drawn over their
// files, as the app's editor draws them, with its Try it; and the page that
// checks a file. flow.js does the thinking.
const FlowView = (() => {
  const I = Interactive, F = Flow, { el, icon, hm, bubble } = Chat
  const [REPLY, LINK, COPY, CALL, SELECT] = I.kinds.keys()
  const S = F.size, K = 1.1 // the editor's sizes, a bit bigger
  const who = 'Rina Kartika'
  const still = matchMedia('(prefers-reduced-motion:reduce)')
  const tile = (kind) => el('i', { className: `tile ${F.kinds[kind][1]}` }, icon(`f-${kind}`))
  const oneLine = (s) => s.split(/\s+/).filter(Boolean).join(' ')

  // How wide a card's text is, to know which take two lines.
  const pen = document.createElement('canvas').getContext('2d')
  const long = (text) => {
    pen.font = '14px "Roboto Flex",Roboto,"Segoe UI",sans-serif'
    return text.includes('\n') || pen.measureText(text).width > S.w * K - 24
  }

  // The way of a wire between two points, around the blocks when it leads
  // back to the left. low is how high the way around is.
  const wire = (x, y, tx, ty, low) => {
    if (tx - x >= 30 * K) {
      const d = Math.max((tx - x) / 2, 28 * K)
      return `M${x} ${y}C${x + d} ${y} ${tx - d} ${ty} ${tx} ${ty}`
    }
    const g = 22 * K, pts = [[x, y], [x + g, y], [x + g, low], [tx - g, low], [tx - g, ty], [tx, ty]]
    let d = `M${x} ${y}`
    for (let i = 1; i < pts.length - 1; i++) {
      const [p, q, n] = [pts[i - 1], pts[i], pts[i + 1]]
      const li = Math.abs(q[0] - p[0]) + Math.abs(q[1] - p[1]), lo = Math.abs(n[0] - q[0]) + Math.abs(n[1] - q[1])
      const r = Math.min(14 * K, li / 2, lo / 2)
      if (!r) continue
      const a = q.map((v, k) => v - (v - p[k]) / li * r), b = q.map((v, k) => v + (n[k] - v) / lo * r)
      d += `L${a[0]} ${a[1]}Q${q[0]} ${q[1]} ${b[0]} ${b[1]}`
    }
    return `${d}L${tx} ${ty}`
  }

  // draw is a flow on its canvas: the element, and what moves on it. One that
  // roams shows all of it, and goes close to each block as it runs.
  const draw = (r, roam = false) => {
    const f = r.flow, cards = new Map(), wires = new Map()
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
    const inside = el('div', { className: 'board' }, svg), sheet = el('div', { className: 'plot', 'aria-hidden': 'true' }, inside)
    for (const b of f.blocks) {
      const need = F.missing(b), ways = F.paths(b)
      const card = el('div', { className: `node ${F.starts(b) ? 'first' : ''}` }, tile(b.kind), el('b', {}, F.nameOf(b)), el('small', {}, String(b.id)),
        el('p', { className: need && !F.later(b) ? 'need' : '' }, need || F.about(b)),
        F.forks(b) && el('ul', {}, ways.map((w, i) => el('li', { className: F.link(f, b.id, i) ? '' : 'open' }, el('span', {}, w), el('small', {}, String(i))))),
        !F.starts(b) && el('u', { className: 'dot to' }), !F.forks(b) && el('u', { className: `dot from ${F.link(f, b.id, 0) ? '' : 'open'}` }))
      cards.set(b.id, card)
      inside.append(card)
    }
    for (const l of f.links) {
      const p = document.createElementNS('http://www.w3.org/2000/svg', 'path')
      wires.set(l, p)
      svg.append(p)
    }
    // What the drawing says, for who can't see it.
    const goes = (b) => F.paths(b).map((w, i) => {
      const n = F.next(f, b.id, i), to = n ? `goes to ${n.id}` : 'ends here'
      return w ? `${w}: ${to}` : to
    }).join('; ')
    const told = el('ol', { className: 'aloud' }, f.blocks.map((b) => el('li', { value: b.id }, `${F.nameOf(b)}: ${F.missing(b) || F.about(b)}. ${goes(b)}.`)))
    const view = el('div', { className: 'canvas', tabIndex: 0, role: 'region', 'aria-label': `The flow ${r.name}, drawn` }, sheet, told)
    const all = el('button', { className: 'fit', hidden: true, onclick: () => {
      mode = all.textContent === 'Full size' ? 'near' : 'whole'
      kept = mode === 'whole'
      if (roam) go(lit); else fit()
    } })
    const box = el('div', { className: `drawn ${roam ? 'roams' : ''}` }, view, all)

    // mode is how much of it shows: "rest" and "whole" all of it, but at rest
    // never too small to read, and "near" its real size. kept is that whoever
    // looks chose it, lit the block that runs and moving the camera's frame.
    let size = [0, 0], mode = roam ? 'rest' : 'near', kept = false, scale = 1, lit = 0, moving = 0
    const place = () => {
      const tall = new Set(f.blocks.filter((b) => long(F.missing(b) || F.about(b))).map((b) => b.id))
      const tidy = F.stacked(f) && F.tidy(f, (b) => tall.has(b.id))
      const at = new Map(f.blocks.map((b) => [b.id, tidy ? tidy.get(b.id) : b]))
      const left = Math.min(...[...at.values()].map((p) => p.x)), top = Math.min(...[...at.values()].map((p) => p.y))
      const box = new Map()
      let w = 0, h = 0
      for (const b of f.blocks) {
        const p = at.get(b.id), t = tall.has(b.id), k = { x: (p.x - left) * K + 30, y: (p.y - top) * K + 26, h: F.height(b, t) * K }
        box.set(b.id, k)
        const card = cards.get(b.id)
        card.style.cssText = `left:${k.x}px;top:${k.y}px;height:${k.h}px`
        card.classList.toggle('two', t)
        card.querySelectorAll('li').forEach((li, i) => { li.style.top = `${F.outY(b, i, t) * K}px` })
        w = Math.max(w, k.x + S.w * K)
        h = Math.max(h, k.y + k.h)
      }
      for (const [l, path] of wires) {
        const a = box.get(l.from), b = box.get(l.to), from = F.blockOf(f, l.from)
        const x = a.x + S.w * K, y = a.y + F.outY(from, l.port, tall.has(l.from)) * K, tx = b.x, ty = b.y + S.head / 2 * K
        const endA = a.y + a.h, endB = b.y + b.h
        const low = b.y - endA >= 40 * K ? (endA + b.y) / 2 : a.y - endB >= 40 * K ? (endB + a.y) / 2 : Math.max(endA, endB) + 24 * K
        if (tx - x < 30 * K) h = Math.max(h, low)
        path.setAttribute('d', wire(x, y, tx, ty, low))
        taken.get(l)?.setAttribute('d', path.getAttribute('d'))
      }
      size = [w + 34, h + 26]
      inside.style.width = `${size[0]}px`
      inside.style.height = `${size[1]}px`
      fit()
    }
    // A flow that nearly fits is drawn a little smaller, and one that doesn't
    // scrolls, unless it's asked for whole.
    const least = () => Math.min(1, view.clientWidth / size[0], roam || mode === 'whole' ? view.clientHeight / size[1] : 1)
    const wanted = (l = least()) => mode === 'whole' || l >= 0.85 ? l : mode === 'rest' ? l >= 0.5 ? l : 0.6 : 1
    const fit = () => {
      if (!view.clientWidth) return
      cancelAnimationFrame(moving)
      zoom(wanted())
    }
    const zoom = (to) => {
      scale = to
      inside.style.transform = scale < 1 ? `scale(${scale})` : ''
      sheet.style.width = `${size[0] * scale}px`
      sheet.style.height = `${size[1] * scale}px`
      const l = least()
      all.hidden = l >= 0.85 && mode !== 'whole'
      all.textContent = wanted(l) === l ? 'Full size' : 'Show all of it'
      box.classList.toggle('drags', view.scrollWidth > view.clientWidth || view.scrollHeight > view.clientHeight)
    }
    // go moves the camera to a block, or to where the flow begins.
    const go = (id) => {
      cancelAnimationFrame(moving)
      const w = view.clientWidth, h = view.clientHeight, c = cards.get(id)
      if (!w) return
      const a = sheet.getBoundingClientRect(), v = view.getBoundingClientRect(), from = scale, to = wanted()
      const now = [(v.left + w / 2 - a.left) / from, (v.top + h / 2 - a.top) / from]
      // A bit to the right of the block, where it goes on.
      const at = c ? [c.offsetLeft + c.offsetWidth / 2 + 40, c.offsetTop + c.offsetHeight / 2] : [0, 0]
      const end = [w, h].map((room, i) => size[i] * to <= room ? size[i] / 2 : Math.min(Math.max(at[i], room / 2 / to), size[i] - room / 2 / to))
      const began = performance.now()
      const step = (t) => {
        const p = still.matches ? 1 : Math.min(Math.max((t - began) / 650, 0), 1), k = 1 - (1 - p) ** 3, s = from * (to / from) ** k
        zoom(s)
        view.scrollTo({ left: (now[0] + (end[0] - now[0]) * k) * s - w / 2, top: (now[1] + (end[1] - now[1]) * k) * s - h / 2, behavior: 'instant' })
        if (p < 1) moving = requestAnimationFrame(step)
      }
      step(began)
    }
    const taken = new Map() // the wires the flow took, drawn over the others
    place()
    document.fonts?.ready.then(place)
    new ResizeObserver(() => requestAnimationFrame(() => { fit(); if (roam && lit) go(lit) })).observe(view)
    for (const e of ['wheel', 'pointerdown']) view.addEventListener(e, () => cancelAnimationFrame(moving), { passive: true })

    // Drag it with the mouse; touch and the wheel scroll it as they do.
    let held = null
    view.addEventListener('pointerdown', (e) => {
      const r = view.getBoundingClientRect()
      if (e.button || e.pointerType !== 'mouse' || e.clientX > r.left + view.clientWidth || e.clientY > r.top + view.clientHeight) return // or its scrollbars
      held = [e.clientX + view.scrollLeft, e.clientY + view.scrollTop]
      view.setPointerCapture(e.pointerId)
      box.classList.add('held')
    })
    view.addEventListener('pointermove', (e) => { if (held) view.scrollTo({ left: held[0] - e.clientX, top: held[1] - e.clientY, behavior: 'instant' }) })
    view.addEventListener('lostpointercapture', () => { held = null; box.classList.remove('held') })

    // reveal scrolls the canvas, never the page, until a block shows.
    const reveal = (id) => {
      const c = cards.get(id)
      if (!c) return
      const x = c.offsetLeft * scale, y = c.offsetTop * scale, w = c.offsetWidth * scale, h = c.offsetHeight * scale
      const by = (lo, len, at, room) => lo - 24 < at || len + 48 > room ? lo - 24 : lo + len + 24 > at + room ? lo + len + 24 - room : at
      view.scrollTo({ left: by(x, w, view.scrollLeft, view.clientWidth), top: by(y, h, view.scrollTop, view.clientHeight), behavior: still.matches ? 'instant' : 'smooth' })
    }
    const light = (id) => {
      for (const [k, c] of cards) c.classList.toggle('lit', k === id)
      if (!id) return
      lit = id
      if (!roam) return reveal(id)
      if (!kept) mode = 'near'
      go(id)
    }
    const take = (l) => {
      if (!wires.has(l)) return
      taken.get(l)?.remove()
      const p = wires.get(l).cloneNode()
      p.setAttribute('class', 'on')
      p.setAttribute('pathLength', 1)
      taken.set(l, p)
      svg.append(p)
    }
    const clear = () => {
      light(0)
      taken.forEach((p) => p.remove())
      taken.clear()
      lit = 0
      if (!roam) return
      mode = 'rest'
      kept = false
      go(0)
    }
    return { box, light, take, clear, reveal, place }
  }

  // A flow's code runs in a worker, away from the page, with what a script is
  // given most: ctx, db and a little of sock, around a made-up chat. What
  // isn't there throws Away. Nothing is stored or fetched from there.
  const inWorker = () => {
    const away = (name) => { throw Object.assign(new Error(`${name} isn't here`), { away: name }) }
    const g = globalThis
    for (const k of ['fetch', 'XMLHttpRequest', 'WebSocket', 'EventSource', 'WebTransport', 'importScripts', 'indexedDB', 'caches', 'BroadcastChannel', 'Worker', 'navigator', 'require']) {
      const value = ['fetch', 'require', 'importScripts'].includes(k) ? () => away(k) : undefined
      for (let o = g; o; o = Object.getPrototypeOf(o)) if (o === g || Object.hasOwn(o, k)) try { Object.defineProperty(o, k, { value, configurable: true }) } catch {}
    }
    const only = (o, name) => new Proxy(o, { get: (o, k) => k in o || typeof k !== 'string' ? o[k] : (...a) => away(`${name}.${k}`) })
    const post = g.postMessage.bind(g)
    const print = (v) => typeof v === 'object' && v !== null ? JSON.stringify(v, null, 2) : String(v)
    g.onmessage = async ({ data: { code, vars, chat, people, id, store } }) => {
      const [you, them] = people, kept = new Map(store)
      const send = (to, x) => {
        const text = typeof x === 'string' ? x : x?.text ?? x?.caption, what = typeof x === 'object' && x ? Object.keys(x).find((k) => !['text', 'mentions', 'caption'].includes(k)) : ''
        if (x?.react) post({ note: `Reacts with ${x.react.text ?? x.react}` })
        else {
          if (to !== chat.id) post({ note: 'Writes in another chat:' })
          if (what) post({ note: `Sends ${/^[aeiou]/.test(what) ? 'an' : 'a'} ${what}` })
          if (text !== undefined) post({ say: String(text) })
        }
        return { key: { id: `sent${Math.random()}`, remoteJid: to, fromMe: true } }
      }
      const said = vars.text || '', at = people.find((p) => said.toLowerCase().includes(`@${p.name.toLowerCase()}`))
      const key = { id, remoteJid: chat.id, fromMe: false, participant: them.id }
      const ctx = {
        vars, text: said, rest: vars.args || '', args: (vars.args || '').split(/\s+/).filter(Boolean), key, chat, sender: { id: them.id, name: them.name, me: false }, quoted: null,
        message: { key, media: '', text: said, pushName: them.name, message: at ? { extendedTextMessage: { text: said, contextInfo: { mentionedJid: [at.id] } } } : { conversation: said } },
        reply: async (x) => send(chat.id, x), send: async (x) => send(chat.id, x), react: async (e) => send(chat.id, { react: e }),
      }
      const sock = {
        sendMessage: async (to, x) => send(to, x), readMessages: async () => {}, sendPresenceUpdate: async () => {}, user: { id: you.id, name: you.name },
        groupMetadata: async () => ({ id: chat.id, subject: chat.name, participants: structuredClone(people), size: people.length }),
      }
      const db = {
        get: (k, or) => kept.has(k) ? JSON.parse(kept.get(k)) : or, set: (k, v) => { kept.set(k, JSON.stringify(v)) }, delete: (k) => kept.delete(k), has: (k) => kept.has(k), keys: () => [...kept.keys()],
      }
      const log = (...a) => post({ note: a.map(print).join(' ') })
      try {
        const run = new (async () => {}).constructor('ctx', 'sock', 'db', 'console', code)
        const v = await run(only(ctx, 'ctx'), only(sock, 'sock'), only(db, 'db'), { log, info: log, warn: log, error: log, debug: log })
        post({ done: true, given: v !== undefined && v !== null, value: v === undefined || v === null ? '' : print(v), vars: Object.fromEntries(Object.entries(vars).map(([k, v]) => [k, v === undefined || v === null ? '' : print(v)])), store: [...kept] })
      } catch (e) {
        post(e?.away ? { away: e.away } : { error: e instanceof Error ? `${e.name}: ${e.message}` : print(e) })
      }
    }
    post({ ready: true })
  }
  const longestRun = 5000
  // work runs code on data, and gives what it said last to done; tell hears the rest.
  const work = (data, tell, done) => {
    const url = URL.createObjectURL(new Blob([`(${inWorker})()`], { type: 'text/javascript' }))
    let w = null, timer = 0
    const end = (out) => {
      if (!done) return
      clearTimeout(timer)
      w?.terminate()
      URL.revokeObjectURL(url)
      const f = done
      done = null
      if (out) f(out)
    }
    try {
      w = new Worker(url)
      w.onmessage = ({ data: m }) => {
        if (!done) return
        if (m.ready) w.postMessage(data)
        else if (m.done || m.error || m.away) end(m)
        else tell(m)
      }
      w.onerror = (e) => { e.preventDefault(); end({ away: 'JavaScript in a worker' }) }
      timer = setTimeout(() => end({ error: "it was still running after 5 seconds. This page stops it then, and the app doesn't." }), longestRun)
    } catch { setTimeout(() => end({ away: 'JavaScript in a worker' })) }
    return () => end()
  }

  // What the pages the docs' flows open answer, to begin with.
  const pages = {
    'https://wttr.in/{args}?format=j1': '{"temp_C":"11","FeelsLikeC":"9","humidity":"82","windspeedKmph":"15","weatherDesc":[{"value":"Light rain"}]}',
    'https://api.example.com/countries?name={args}': '123800000',
  }

  // tryOut is the chat to try a flow in, as the editor's Try it. Nothing is
  // sent and no page opened: it asks what one would answer.
  const pace = 550, longest = 100, tries = 3
  const tryOut = (r, board) => {
    const f = r.flow
    let at = 0, going = 0, runs = 0, wrong = 0, vars = {}, turns = {}, kept = {}, ways = [], form = null, card = null, halt = null, store = []
    const chat = f.blocks.some((b) => b.where === 'groups' || b.kind === 'group') ? { id: '120363000000000000@g.us', name: 'Your group', group: true } : { id: '1009@lid', name: who, group: false }
    const people = [['1000@lid', 'You'], ['1009@lid', who], ['1010@lid', 'Budi Santoso']].map(([id, name], i) => ({ id, lid: id, name, me: !i, admin: i ? null : 'superadmin' }))
    const log = el('div', { className: 'talk', role: 'log', tabIndex: 0, 'aria-label': 'The chat' })
    const pills = el('div', { className: 'pills' })
    const input = el('input', { type: 'text', autocomplete: 'off', 'aria-label': `Write as ${who}` })
    const box = el('div', { className: 'trial' }, el('div', { className: 'who' }, el('b', {}, who), el('span', {}, `A made-up chat. Nothing is sent${f.blocks.some((b) => b.kind === 'code') ? ', and code runs on this page alone' : ''}.`), el('button', { onclick: () => { reset(); refocus() } }, 'Start over')),
      log, pills, el('form', { className: 'pen', onsubmit: (e) => { e.preventDefault(); const s = input.value.trim() || (input.placeholder === sample ? sample : ''); input.value = ''; say(s) } },
        input, el('button', { type: 'submit', 'aria-label': 'Send' }, icon('send'))))

    // What had the focus may be gone: the field takes it, but not where that
    // brings up a keyboard.
    const refocus = () => { if (matchMedia('(hover:hover)').matches) input.focus({ preventScroll: true }) }
    const add = (e) => { log.append(e); log.scrollTo({ top: log.scrollHeight, behavior: 'instant' }) }
    const note = (text, bad) => add(el('p', { className: `sys ${bad ? 'bad' : ''}` }, text))
    const bub = (mine, text, quote) => {
      const body = el('p', {})
      if (quote) body.before(quote)
      add(el('div', { className: `bub ${mine ? 'mine' : ''}` }, quote && el('blockquote', {}, el('b', {}, who), el('span', {}, quote)), Chat.rich(body, text), el('time', {}, hm(new Date()))))
    }
    const start = f.blocks.filter((b) => F.starts(b) && b.kind !== 'message')
    const first = f.blocks.find((b) => b.kind === 'message' && !F.missing(b) && !['any', 'regex'].includes(b.match))
    const sample = first ? F.words(first)[0] : ''

    // What can be done besides writing.
    const offer = () => {
      const b = !going && F.blockOf(f, at), out = []
      if (b && !card && !halt) {
        if (b.kind === 'ask' || b.kind === 'interactive') out.push(['Don\'t answer', () => { note(`No answer after ${F.patience[Math.min(Math.max(b.unit, 0), 3)]}`); runs = 0; follow(b, F.paths(b).length - 1) }])
        ways.forEach((w, i) => { if (w.row || w.place) out.push([w.label || `Choice ${i + 1}`, () => answer(b, i)]); if (w.form) out.push(['Fill in the form', () => fillIn(b)]) })
      }
      if (!at && !going && sample) out.push([`Write “${sample}”`, () => say(sample), true])
      for (const s of start) {
        const e = s.text.trim() || '❤️'
        const [label, did, more] = {
          joins: ['Someone joins', `${who} joins your group`, { chat: 'Your group' }],
          leaves: ['Someone leaves', `${who} leaves your group`, { chat: 'Your group' }],
          reacted: [`Reacts ${e}`, `${who} reacts with ${e}`, { emoji: e, text: 'Hello!' }],
          clock: [`It's ${s.clock.trim()}`, `It's ${s.clock.trim()}`, { name: '', first: '', chat: '' }],
        }[s.kind]
        if (!F.missing(s) || F.later(s)) out.push([label, () => { note(did); begin(s, { ...F.values({ match: '', args: [], rest: '' }, { sender: who, chat: who, me: 'You' }), ...more }) }])
      }
      pills.replaceChildren(...out.map(([label, run, go]) => el('button', { className: go ? 'go' : '', onclick: () => { run(); refocus() } }, label)))
      pills.hidden = !out.length
      log.scrollTo({ top: log.scrollHeight, behavior: 'instant' }) // the row of buttons changes its height
      input.placeholder = b && b.kind === 'ask' ? 'Type an answer' : !at && sample || 'Type a message'
    }
    const stop = () => {
      clearTimeout(going)
      going = 0
      card?.querySelectorAll('button,input,textarea').forEach((e) => { e.disabled = true })
      card = null
      halt?.()
      halt = null
      ways = []
    }
    const begin = (b, v) => {
      stop()
      board.clear()
      Object.assign(vars = v, kept)
      turns = {}
      runs = 0
      follow(b, 0)
    }
    const follow = (b, port) => {
      const l = F.link(f, b.id, port)
      ways = []
      card = null
      if (!l || ++runs > longest) {
        at = 0
        board.light(0)
        note(l ? 'It leads back to itself without waiting for anyone, so it stops here. In the app it goes on until you turn it off.'
          : F.forks(b) ? `Nothing is connected to “${F.paths(b)[port]}”, so it ends here.` : 'The flow ends here.')
        return offer()
      }
      at = l.to
      wrong = 0
      board.take(l)
      board.light(at)
      going = setTimeout(() => { going = 0; run(F.blockOf(f, at)); offer() }, pace)
      offer()
    }
    const answer = (b, i) => {
      const w = ways[i]
      if (w.place) note(`${who} sends a location`)
      else bub(false, w.label)
      picked(b, i)
    }
    const picked = (b, i) => {
      if (!ways[i].form) Object.assign(vars, { button: ways[i].label, button_id: ways[i].id })
      if (ways[i].place) Object.assign(vars, { lat: '-6.1754', lng: '106.8272', place: 'Monas', map: 'https://maps.google.com/maps?q=-6.1754,106.8272' })
      runs = 0
      follow(b, i)
    }
    // The form the flow waits for, open in the chat.
    const fillIn = (b) => {
      const i = ways.findIndex((w) => w.form), asked = ways[i].form
      const shut = () => { const c = card; card = null; c.remove(); offer(); refocus() }
      card = Chat.sheet(form, (said) => {
        shut()
        const text = I.formText(asked, said)
        bub(false, text || 'Sent the form without any answers')
        vars.text = text
        for (const q of asked) vars[q.id] = I.says(q, said[q.id])
        picked(b, i)
      }, shut)
      add(card)
      offer()
      card.querySelector('input,.next').focus({ preventScroll: true })
    }
    // A message with buttons: its quick replies answer it, and a list's rows
    // are under the chat.
    const show = (b, d) => {
      const tap = (x) => {
        const v = x.value || ''
        if (x.kind === SELECT) { note('Pick one of its rows under the chat.'); pills.querySelector('button')?.focus() }
        else if (x.kind === LINK) note(v ? `Opens ${v}` : 'There is no link yet.')
        else if (x.kind === COPY) note(v ? `Copies ${v}` : 'There is no code yet.')
        else if (x.kind === CALL) note(`Calls ${v.replace('tel:', '')}`)
        else if (v === 'review_and_pay' && I.types[d.type] === 'Payment') note('Opens the order, with its ways to pay.')
        else if (v === 'form_message' && I.types[d.type] === 'Form') {
          if (at === b.id && !going && !card) fillIn(b)
          else if (!card) note('This form was answered already.')
        }
        else {
          const place = v === 'send_location', i = ways.findIndex((w) => place ? w.place : w.id === v || w.label.toLowerCase() === (x.label || '').toLowerCase())
          if (at === b.id && !going && i >= 0) answer(b, i)
          else if (x.kind === REPLY || place) note('This one was answered already. In the app it can be pressed again, for 24 hours.')
        }
      }
      const act = { press: tap, code: (c) => note(`Copies ${c}`), link: (u) => note(u ? `Opens ${u}` : 'There is no link yet.') }
      if (I.types[d.type] === 'Carousel') {
        const c = I.carousel(d)
        add(bubble(c.top, d.header, 'p:', act))
        add(el('div', { className: 'strip', tabIndex: 0, role: 'group', 'aria-label': 'The cards' }, c.cards.map((x, i) => bubble(x, d.cards[i].header, `c${i}:`, act, false))))
      } else add(bubble(I.preview(d, Date.now()), d.header, 'p:', act))
    }
    // A script, run in its worker.
    const compute = (b) => {
      const k = F.saves(b), name = F.nameOf(b)
      halt = work({ code: b.text, vars: { ...vars }, chat, people, id: `try${log.children.length}`, store }, (m) => m.say === undefined ? note(m.note) : bub(true, m.say), (m) => {
        halt = null
        if (m.away) { ask(b, m.away); return offer() }
        if (m.error) {
          at = 0
          note(`${name}: ${m.error}`, true)
          note('The flow stops here.')
          return offer()
        }
        store = m.store
        for (const [n, v] of Object.entries(m.vars)) vars[n.toLowerCase()] = v
        if (k && m.given) vars[k] = m.value
        else if (k && !Object.hasOwn(vars, k)) {
          vars[k] = ''
          note(`${name}: it returned nothing, so {${k}} is empty.`, true)
        }
        note(k ? `${name}: {${k}} is ${oneLine(vars[k]) || 'empty'}` : name)
        follow(b, 0)
      })
    }
    // What a page would give, or a script that needs more than is here, to
    // write in.
    const ask = (b, lacks) => {
      const web = b.kind === 'web', keep = F.saves(b), out = web ? [] : [...new Set([...b.text.matchAll(/\breturn\s+(["'`])((?:\\.|(?!\1).)*)\1\s*;?\s*$/gm)].map((m) => m[2]).filter((s) => !s.includes('${')))]
      const sets = [...new Set([...web ? [] : b.text.matchAll(/\bvars(?:\.([\p{L}\p{M}\p{Nd}_]+)|\[["'`]([\p{L}\p{M}\p{Nd}_]+)["'`]\])\s*[-+]?=(?!=)/gu)].map((m) => (m[1] || m[2]).toLowerCase()))]
      const fields = [...keep ? [keep] : [], ...sets.filter((n) => n !== keep)].map((n) => el('label', {}, el('span', {}, `{${n}}`), el('textarea', { rows: 1, name: n, spellcheck: false, value: web && pages[b.text] || '' })))
      const go = (port, value) => {
        if (value !== undefined && fields[0]) fields[0].querySelector('textarea').value = value
        for (const x of fields) { const t = x.querySelector('textarea'); if (port === 0) vars[t.name] = t.value }
        const done = card
        done.querySelectorAll('button,textarea').forEach((e) => { e.disabled = true })
        runs = 0
        if (!web && port) { at = 0; card = null; board.light(0); note('Run JavaScript: an error stops the flow, with its line in the log.', true); offer() } else follow(b, port)
        refocus()
      }
      card = el('div', { className: 'only' }, el('b', { className: 'title' }, icon(`f-${b.kind}`), F.nameOf(b)),
        el('p', {}, web ? `The app ${b.post ? 'sends to' : 'reads'} ${F.about({ ...b, text: F.expand(b.text, vars) })} here.` : `This page can't run its code: it uses ${lacks}.`, fields.length ? ` ${web && pages[b.text] ? 'Here is an example of what it answers:' : `Write what ${web ? 'it answers' : 'it gives'} to go on:`}` : ''),
        fields, el('div', { className: 'pick' }, out.slice(0, 6).map((s) => el('button', { onclick: () => go(0, s.replaceAll('\\n', '\n')) }, oneLine(s.replaceAll('\\n', ' ')) || 'Nothing')),
          el('button', { className: 'go', onclick: () => go(0) }, web ? 'It worked' : 'Go on'), el('button', { onclick: () => go(1) }, web ? "It didn't work" : 'It fails')))
      add(card)
      card.querySelector('textarea,button').focus({ preventScroll: true })
    }
    const run = (b) => {
      const need = F.missing(b), name = F.nameOf(b)
      if (need) {
        note(F.later(b) ? `${name}: ${need.slice(0, 1).toLowerCase()}${need.slice(1)} in the app first.` : `${name} isn't ready: ${need.slice(0, 1).toLowerCase()}${need.slice(1)}.`, !F.later(b))
        if (!F.forks(b)) return follow(b, 0)
        at = 0
        return board.light(0)
      }
      const none = F.blanks(f, b, vars)
      if (none.length) note(`${name}: nothing gave {${none.join('}, {')}} a value on the way here, so it's empty.`, true)
      const d = F.decide(b, vars, turns)
      if (d) {
        if (b.kind === 'set' && b.keep) kept[F.saves(b)] = vars[F.saves(b)]
        note(b.kind === 'set' ? d.note : `${b.kind === 'if' || b.kind === 'hours' ? `${F.about(b)}?` : `${name}:`} ${d.note}`)
        return follow(b, d.port)
      }
      const text = F.expand(b.text, vars).trim()
      switch (b.kind) {
        case 'send':
          if (b.to) note(b.to === 1 ? 'Writes to them in private:' : 'Writes in another chat:')
          bub(true, text, b.quote && !b.to ? vars.text : '')
          break
        case 'buttons': case 'interactive': {
          const x = F.draft(b, vars), [p] = b.kind === 'interactive' ? I.problems(x.d, true) : []
          if (p?.hard) { // what its values made of it
            note(`${name}: the message wasn't sent. ${p.text}`, true)
            note('The flow stops here.')
            at = 0
            return board.light(0)
          }
          show(b, x.d)
          ways = x.ways
          form = x.d.form // as it was sent, whatever its {values} become
          if (ways.length) return
          break
        }
        case 'ask': return bub(true, text)
        case 'poll':
          add(el('div', { className: 'bub mine poll' }, el('p', {}, el('b', {}, text)), el('p', {}, el('small', {}, b.multi ? 'Select one or more' : 'Select one')), el('ul', {}, b.lines.map((o) => el('li', {}, F.expand(o, vars)))), el('time', {}, hm(new Date()))))
          break
        case 'react': note(`Reacts with ${text}`); break
        case 'wait': note(`Waits ${F.about(b)}`); break
        case 'code': return compute(b)
        case 'web': return ask(b)
        default: note(F.about(b))
      }
      follow(b, 0)
    }
    const say = (text) => {
      if (!(text = text.trim())) return
      bub(false, text)
      const b = !going && !card && !halt && F.blockOf(f, at)
      if (b) {
        vars.text = text
        if (b.kind === 'ask') {
          const port = F.accepts(b, text) ? 0 : 1
          if (port && ++wrong < tries) return bub(true, F.wrong(b, vars))
          if (port) note(`Asked ${tries} times, it goes on along No answer`)
          else if (F.saves(b)) vars[F.saves(b)] = text
          runs = 0
          return follow(b, port)
        }
        const i = ways.findIndex((w) => !w.place && !w.form && w.label.toLowerCase() === text.toLowerCase())
        if (i >= 0) return picked(b, i)
      }
      for (const s of f.blocks) {
        const hit = s.kind === 'message' && !F.missing(s) && F.matches(s, text)
        if (hit) return begin(s, F.values(hit, { text, sender: who, chat: who, me: 'You' }))
      }
      note('Nothing happens: no Message block fits this.')
    }
    const reset = () => {
      stop()
      at = 0
      kept = {}
      store = []
      board.clear()
      log.replaceChildren(el('p', { className: 'sys' }, sample ? `Write “${sample}”, as someone would, and see what the flow does.` : f.blocks.some((b) => b.kind === 'message') ? 'Write a message, as someone would, and see what the flow does.' : 'Pick what happens below, and see what the flow does.'))
      offer()
    }
    reset()
    return { box, focus: refocus, end: () => { stop(); at = 0; board.clear() } }
  }

  // save gives a flow as a file of the app's.
  const save = (name, text) => {
    const url = URL.createObjectURL(new Blob([text], { type: 'application/json' }))
    el('a', { href: url, download: F.fileName(name) }).click()
    setTimeout(() => URL.revokeObjectURL(url), 1e4)
  }
  // whole is a recipe's text with what makes it a file.
  const whole = (text, name) => /"wazzapFlow"/i.test(text) ? text : `{\n  "wazzapFlow": 1,\n  "name": ${JSON.stringify(name)},${text.trim().slice(1)}\n`

  // box is a flow with what's done with it: trying it, and its file. The
  // showcase's is always being tried.
  const box = (r, text, play = true, always = false) => {
    const board = draw(r, always), said = el('p', { className: 'aloud', role: 'status' })
    let trial = null
    const btn = play && !always && el('button', { 'aria-expanded': 'false', onclick: () => {
      if (trial) { trial.end(); trial.box.remove(); trial = null } else { trial = tryOut(r, board); out.append(trial.box); trial.focus() }
      out.classList.toggle('trying', !!trial)
      btn.textContent = trial ? 'Stop trying' : 'Try it'
      btn.setAttribute('aria-expanded', !!trial)
    } }, 'Try it')
    const n = r.flow.blocks.length
    const out = el('div', { className: 'ix fv' }, el('div', { className: 'bar' }, el('b', {}, r.name), el('span', {}, `${n} block${n === 1 ? '' : 's'}`), btn,
      text && el('button', { onclick: () => { save(r.name, whole(text, r.name)); said.textContent = `Saved ${F.fileName(r.name)}` } }, always ? 'Download this flow' : 'Download')), board.box, always && tryOut(r, board).box, said)
    return { out, board }
  }

  // The showcase's.
  const home = document.querySelector('#flow script')
  if (home) {
    const text = home.textContent.trim()
    home.parentElement.replaceChildren(box(F.read(text), text, true, true).out)
  }

  // The flows in the docs: each JSON with blocks, under its drawing.
  for (const code of document.querySelectorAll('article pre>code.language-json')) {
    const text = code.textContent, one = /^\s*\{\s*"id"/.test(text)
    const r = F.read(one ? `{"blocks":[${text}]}` : text, true)
    if (r.error || one && r.flow.blocks[0].kind !== 'interactive') continue
    const pre = code.parentElement, from = pre.closest('details') || pre
    // A recipe is called what's in bold over it.
    let p = from.previousElementSibling
    while (p && !(p.tagName === 'P' && p.firstChild?.tagName === 'STRONG') && !/^H[1-4]$/.test(p.tagName)) p = p.previousElementSibling
    if (r.name === 'Flow') r.name = one ? 'The block' : (p?.firstChild?.textContent || 'Flow').replace(/[.:]$/, '')
    from.before(box(r, !one && text, !one).out)
  }

  // The page that checks a file.
  const check = document.getElementById('check')
  if (check) {
    const area = check.querySelector('textarea'), out = document.getElementById('checked'), pick = check.querySelector('input'), hush = check.querySelector('[role=status]')
    let timer = 0
    const look = (scroll) => {
      const text = area.value
      out.replaceChildren()
      hush.textContent = ''
      if (!text.trim()) return
      // An AI's answer often comes as a block of Markdown.
      const bare = text.replace(/^\s*```\w*\n([^]*?)\n?```\s*$/, '$1'), r = F.read(bare)
      const line = (cls, name, ...what) => el('p', { className: `verdict ${cls}` }, icon(name), el('span', {}, ...what))
      if (r.error) {
        out.append(line('bad', 'no', el('b', {}, "The app won't import this. "), r.error))
        hush.textContent = `The app won't import this. ${r.error}`
        return
      }
      const all = F.review(r), of = (how) => all.filter((n) => n.how === how), stops = of('stop').length, later = of('choose').length
      const powers = F.powers(r.flow), it = box(r, bare)
      const verdict = stops ? ['part', 'info', "The app imports this, but can't turn it on yet.", ` ${stops === 1 ? 'One thing is' : `${stops} things are`} in the way.`]
        : later ? ['good', 'check', 'The app imports this.', ` ${later === 1 ? 'One choice is' : `${later} choices are`} left to make in the editor before it can be turned on.`]
          : ['good', 'check', 'The app imports this, and it can be turned on.', '']
      const off = of('warn').length
      if (off) verdict[3] += ` ${off === 1 ? 'One thing looks' : `${off} things look`} off, though: see below.`
      const kinds = [['stop', 'no', 'In the way', 'bad'], ['choose', 'list', 'To choose after importing it', ''], ['warn', 'info', 'Maybe not what was meant', 'part'], ['note', 'info', 'Good to know', '']]
      const notes = kinds.flatMap(([how, name, title, cls]) => {
        const list = of(how)
        return list.length ? [el('h3', {}, title), el('ul', { className: 'found' }, list.map((n) => el('li', { className: cls }, icon(name), el('span', {}, n.block ? [el('button', { onclick: () => {
          it.out.scrollIntoView({ block: 'center', behavior: still.matches ? 'instant' : 'smooth' })
          it.board.light(n.block)
        } }, `Block ${n.block}`), ' '] : '', n.text))))] : []
      })
      out.append(line(verdict[0], verdict[1], el('b', {}, verdict[2]), verdict[3]),
        powers.length ? line('', 'info', `It can ${F.list(powers)}. The app says so too before importing it.`) : '', it.out, ...notes)
      hush.textContent = verdict[2] + verdict[3]
      if (scroll) out.scrollIntoView({ block: 'start', behavior: still.matches ? 'instant' : 'smooth' })
    }
    const take = async (file) => {
      if (!file) return
      if (/\.zip$/i.test(file.name)) { out.replaceChildren(el('p', {}, 'That\'s a zip. Open the .flow.json files in it one at a time.')); return }
      area.value = await file.text()
      look(true)
    }
    area.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(look, 300) })
    pick.addEventListener('change', () => { take(pick.files[0]); pick.value = '' })
    check.querySelector('[data-do=open]').addEventListener('click', () => pick.click())
    check.querySelector('[data-do=clear]').addEventListener('click', () => { area.value = ''; look(); area.focus() })
    check.querySelector('[data-do=example]').addEventListener('click', () => { area.value = check.querySelector('script').textContent.trim(); look(true) })
    check.addEventListener('dragover', (e) => { e.preventDefault(); check.classList.add('over') })
    check.addEventListener('dragleave', (e) => { if (!check.contains(e.relatedTarget)) check.classList.remove('over') })
    check.addEventListener('drop', (e) => { e.preventDefault(); check.classList.remove('over'); e.dataTransfer.files.length ? take(e.dataTransfer.files[0]) : (area.value = e.dataTransfer.getData('text'), look(true)) })
    check.hidden = false
  }
  return { box }
})()
