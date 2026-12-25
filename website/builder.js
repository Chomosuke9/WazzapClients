'use strict'
// The Interactive message builder, as the app draws it over a flow
// (internal/ui/interactivenew.go): the form, the message as its reader sees
// it, and which WhatsApp apps show it. interactive.js does the thinking.
{
  const I = Interactive, box = document.getElementById('ix')
  const [BUTTONS, LIST, CAROUSEL, OFFER, LOCATION, TEMPLATE] = I.types.keys()
  const [REPLY, LINK, COPY, CALL, SELECT, PLACE, NATIVE] = I.kinds.keys()
  const [H_NONE, H_TEXT, H_IMAGE, H_VIDEO, H_DOC, H_PLACE] = I.headers.keys()
  const { el, icon, hm, bubble } = Chat

  // The message being written.
  const row = (title = '', desc = '') => ({ id: '', title, desc })
  const section = (title = '', rows = [row()]) => ({ title, rows })
  const button = (kind, label = '', more) => ({ kind, label, id: '', url: '', code: '', phone: '', flow: '', params: '', sections: kind === SELECT ? [section()] : [], ...more })
  const header = (kind, file = '', pic = null) => ({ kind, title: '', file, pic, lat: '', lng: '' })
  const card = (buttons = [button(REPLY)]) => ({ header: header(H_IMAGE), body: '', footer: '', buttons })
  // The example cards' pictures.
  const cup = (back, side, drink) => 'data:image/svg+xml,' + encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 520 300"><path fill="${back}" d="M0 0h520v300H0z"/><path fill="none" stroke="${side}" stroke-width="16" d="M330 128h26a34 34 0 0 1 0 68h-34"/><path fill="${side}" d="M168 104h168v72a68 68 0 0 1-68 68h-32a68 68 0 0 1-68-68z"/><ellipse cx="252" cy="104" rx="84" ry="19" fill="${drink}"/><path fill="${side}" d="M146 254h212v10a12 12 0 0 1-12 12H158a12 12 0 0 1-12-12z"/></svg>`)
  const example = () => ({
    type: LIST,
    header: header(H_NONE),
    body: '{greeting}, {first}! What would you like?',
    footer: 'Open every day, 9 to 5',
    buttons: [button(REPLY, 'Order'), button(REPLY, 'Opening hours'), button(REPLY, 'Talk to us')],
    list: button(SELECT, 'See the menu', { sections: [section('Drinks', [row('Coffee', '$3'), row('Tea', '$2'), row('Something else')])] }),
    cards: [
      { header: header(H_IMAGE, 'coffee.png', { url: cup('#d9b48f', '#fff8ef', '#4b2c1a') }), body: '*Coffee*\nFrom Gayo, roasted on Mondays', footer: '$3', buttons: [button(REPLY, 'Order coffee')] },
      { header: header(H_IMAGE, 'tea.png', { url: cup('#a9c6a0', '#f7fbf3', '#b5651d') }), body: '*Tea*\nJasmine, hot or iced', footer: '$2', buttons: [button(REPLY, 'Order tea')] },
    ],
    offer: { text: '20% off any drink', code: 'RAINY20', url: '', for: 864e5 },
    mac: false,
  })
  let it = example()

  // What the form holds, as the message it makes (ixState.draft).
  const draft = () => {
    const bare = (h) => ({ kind: h.kind, title: h.title, file: h.file, lat: h.lat, lng: h.lng })
    const copy = (v) => JSON.parse(JSON.stringify(v))
    const d = {
      type: it.type, header: bare(it.type === BUTTONS || it.header.kind <= H_TEXT ? it.header : header(H_NONE)), body: it.body, footer: it.footer,
      buttons: copy(it.buttons), list: copy(it.list), offer: { ...it.offer }, mac: false,
      cards: it.type === CAROUSEL ? it.cards.map((c) => ({ header: bare(c.header), body: c.body, footer: c.footer, buttons: copy(c.buttons) })) : [],
    }
    if (it.type === CAROUSEL) Object.assign(d, { header: header(H_NONE), footer: '', buttons: [] })
    d.mac = it.mac && I.copies(d)
    return d
  }

  // The parts that stay: the form, the preview, and what's under them.
  const form = el('div', { className: 'form' })
  const seen = el('div', { className: 'seen' })
  const reach = el('div', { className: 'reach' })
  const ways = el('div', { className: 'exits' })
  const live = el('p', { className: 'aloud', role: 'status' })
  const over = el('button', { onclick: () => { it = example(); draw('type') } }, 'Start over')
  box.append(el('div', { className: 'bar' }, el('b', {}, 'Interactive message'), over),
    el('div', { className: 'panes' }, form, el('div', { className: 'right' }, seen, reach)), ways, live)

  // The form. k names each control, so the focus stays when it's redrawn.
  const line = (o, key, hint, k) => el('input', {
    type: 'text', value: o[key], placeholder: hint, 'aria-label': hint, 'data-k': k, autocomplete: 'off', spellcheck: false,
    oninput: (e) => { o[key] = e.target.value; show() },
  })
  const pills = (label, k, names, on, pick, cls = '') => el('div', { className: `pick ${cls}`, role: 'radiogroup', 'aria-label': label },
    names.map((name, i) => el('label', {}, el('input', { type: 'radio', name: `ix-${k}`, checked: i === on, 'data-k': `${k}:${i}`, onchange: () => { pick(i); draw() } }), name)))
  const title = (text, aside = '') => el('h3', {}, text, aside && el('small', {}, aside))
  const small = (name, label, k, on) => el('button', { className: 'small', 'aria-label': label, title: label, 'data-k': k, onclick: on }, icon(name))
  const more = (text, k, on) => el('button', { className: 'more', 'data-k': k, onclick: on }, icon('add'), text)
  const limits = (r) => el('div', { className: 'limits' }, r.notes.map((n) => el('p', {}, icon('info'), n)))
  let watch = [] // what each keystroke redraws in the form

  const move = (list, i, by) => { [list[i], list[i + by]] = [list[i + by], list[i]] }
  const chosen = async (h, file) => {
    if (h.pic?.made) URL.revokeObjectURL(h.pic.url)
    h.file = file.name
    h.pic = { url: URL.createObjectURL(file), made: true }
    draw()
  }
  const file = (h, k) => {
    const what = I.headers[h.kind].toLowerCase()
    const input = el('input', { type: 'file', hidden: true, accept: h.kind === H_DOC ? '' : `${what}/*`, onchange: (e) => { if (e.target.files[0]) chosen(h, e.target.files[0]) } })
    return el('div', {}, input, el('button', { className: 'file', 'data-k': k, onclick: () => input.click() },
      icon({ [H_VIDEO]: 'video', [H_DOC]: 'doc' }[h.kind] || 'image'), I.base(h.file) || `Choose ${what}…`))
  }
  const setKind = (h, kind) => {
    if (h.kind === kind) return
    if (h.pic?.made) URL.revokeObjectURL(h.pic.url)
    Object.assign(h, { kind, file: '', pic: null })
  }

  // A button's card: its kind, its fields, and for a list its rows.
  const buttonCard = (d, list, i, k, kinds, field) => {
    const b = list[i], key = `${k}${i}:`, n = i + 1, parts = []
    if (kinds) {
      parts.push(el('div', { className: 'kind' }, el('span', {}, String(n)),
        pills(`What button ${n} does`, `${key}k`, kinds.map((x) => I.kinds[x]), kinds.indexOf(b.kind), (j) => {
          b.kind = kinds[j]
          if (b.kind === SELECT && !b.sections.length) b.sections = [section()]
        }),
        el('div', { className: 'moves' },
          small('up', `Move button ${n} up`, `${key}up`, () => { if (i) { move(list, i, -1); draw(`${k}${i - 1}:up`) } }),
          small('down', `Move button ${n} down`, `${key}down`, () => { if (list[i + 1]) { move(list, i, 1); draw(`${k}${i + 1}:down`) } }),
          small('delete', `Delete button ${n}`, `${key}del`, () => { list.splice(i, 1); draw(list[i] ? `${key}del` : `${k}add`) }))))
    }
    const pair = (a, c) => el('div', { className: 'pair' }, a, c)
    const label = (hint = 'Button text') => line(b, 'label', hint, `${key}label`)
    if (b.kind === REPLY) parts.push(pair(label(), line(b, 'id', 'Reply ID (optional)', `${key}id`)))
    else if (b.kind === LINK) parts.push(pair(label(), line(b, 'url', 'https://…', `${key}url`)))
    else if (b.kind === COPY) parts.push(pair(label(), line(b, 'code', 'Code to copy', `${key}code`)))
    else if (b.kind === CALL) parts.push(pair(label(), line(b, 'phone', '+62 812…', `${key}phone`)))
    else if (b.kind === PLACE) parts.push(label('Button text (optional)'))
    else if (b.kind === NATIVE) {
      const flow = line(b, 'flow', 'Native flow name, like cta_catalog', `${key}flow`)
      parts.push(flow, line(b, 'params', 'Parameters as JSON, like {"display_text":"Open"}', `${key}params`),
        pills('Native flows', `${key}f`, I.flows.map((f) => f.name), I.flows.findIndex((f) => f.name === I.trim(b.flow)), (j) => { b.flow = I.flows[j].name }, 'tiny'))
    } else {
      parts.push(label('List button text, like Select'))
      b.sections.forEach((s, si) => {
        const sk = `${key}s:${si}:`
        parts.push(el('div', { className: 'sec' }, icon('list'), line(s, 'title', `Section ${si + 1} title`, `${sk}title`),
          b.sections.length > 1 && small('close', `Delete section ${si + 1}`, `${sk}del`, () => { b.sections.splice(si, 1); draw(`${key}addsec`) })))
        s.rows.forEach((r, ri) => {
          const rk = `${sk}r:${ri}:`
          parts.push(el('div', { className: 'trio', role: 'group', 'aria-label': `Row ${ri + 1}` },
            line(r, 'title', 'Row title', `${rk}title`), line(r, 'id', 'ID (optional)', `${rk}id`), line(r, 'desc', 'Description (optional)', `${rk}desc`),
            s.rows.length > 1 && small('close', `Delete row ${ri + 1}`, `${rk}del`, () => { s.rows.splice(ri, 1); draw(s.rows[ri] && s.rows.length > 1 ? `${rk}del` : `${sk}addrow`) })))
        })
        parts.push(el('div', { className: 'in' }, more('Add row', `${sk}addrow`, () => { s.rows.push(row()); draw(`${sk}r:${s.rows.length - 1}:title`) })))
      })
      if (b.sections.length < I.max.sections) parts.push(more('Add section', `${key}addsec`, () => { b.sections.push(section()); draw(`${key}s:${b.sections.length - 1}:title`) }))
    }
    const says = el('div')
    watch.push((now, problems) => {
      const p = problems.find((x) => x.field === field + i)
      says.replaceChildren(...kinds ? [limits(I.buttonReach(now, b, false))] : [], ...p ? [el('p', { className: p.hard ? 'bad' : 'hint' }, p.text)] : [])
    })
    return el('div', { className: 'card', role: 'group', 'aria-label': kinds ? `Button ${n}` : 'The list' }, parts, says)
  }

  const emojis = '😀 😂 😍 🥳 😎 🤔 🙏 👍 👋 🔥 ✨ 🎉 ❤️ ✅ ⏰ 📍 📦 💳 ☕ 🍵 🍜 🍕 🛍️ 🎁'.split(' ')
  const vars = ['name', 'first', 'text', 'args', 'mention', 'chat', 'time', 'date', 'greeting']
  const bodyField = (hint) => {
    const area = el('textarea', { value: it.body, rows: 3, placeholder: hint, 'aria-label': hint, 'data-k': 'body', oninput: (e) => { it.body = e.target.value; show() } })
    const put = (text) => {
      area.focus({ preventScroll: true })
      area.setRangeText(text, area.selectionStart, area.selectionEnd, 'end')
      it.body = area.value
      show()
    }
    const sheet = el('div', { className: 'emojis', hidden: true, onkeydown: (e) => { if (e.key === 'Escape') { e.stopPropagation(); open(false); smile.focus() } } },
      emojis.map((c) => el('button', { 'aria-label': `Add ${c}`, onclick: () => { open(false); put(c) } }, c)))
    const open = (on) => { sheet.hidden = !on; smile.setAttribute('aria-expanded', on) }
    const smile = small('emoji', 'Add an emoji', 'emoji', () => { open(sheet.hidden); if (!sheet.hidden) sheet.firstChild.focus({ preventScroll: true }) })
    smile.setAttribute('aria-expanded', false)
    return [el('div', { className: 'body' }, area, smile), sheet,
      el('div', { className: 'pick tiny' }, vars.map((v) => el('button', { onclick: () => put(`{${v}}`) }, `{${v}}`)))]
  }

  const cardBlock = (d, i) => {
    const c = it.cards[i], n = i + 1, key = `c:${i}:`
    const says = el('div')
    watch.push((now, problems) => {
      const p = problems.find((x) => x.field === `card:${i}`)
      says.replaceChildren(...p ? [el('p', { className: p.hard ? 'bad' : 'hint' }, p.text)] : [])
    })
    return el('div', { className: 'card whole', role: 'group', 'aria-label': `Card ${n}` },
      el('div', { className: 'kind' }, el('b', {}, `Card ${n}`),
        pills(`What heads card ${n}`, `${key}hk`, ['Image', 'Video'], c.header.kind === H_VIDEO ? 1 : 0, (j) => setKind(c.header, j ? H_VIDEO : H_IMAGE)),
        el('div', { className: 'moves' },
          small('left', `Move card ${n} left`, `${key}left`, () => { if (i) { move(it.cards, i, -1); draw(`c:${i - 1}:left`) } }),
          small('right', `Move card ${n} right`, `${key}right`, () => { if (it.cards[i + 1]) { move(it.cards, i, 1); draw(`c:${i + 1}:right`) } }),
          small('delete', `Delete card ${n}`, `${key}del`, () => { it.cards.splice(i, 1); draw(it.cards[i] ? `${key}del` : 'addcard') }))),
      file(c.header, `${key}file`),
      el('textarea', { value: c.body, rows: 2, placeholder: 'Card text', 'aria-label': `Card ${n} text`, 'data-k': `${key}body`, className: 'plain', oninput: (e) => { c.body = e.target.value; show() } }),
      line(c, 'footer', 'Footer (optional)', `${key}footer`),
      c.buttons.map((_, j) => buttonCard(d, c.buttons, j, `${key}b:`, [REPLY, LINK, COPY, CALL], `card:${i}:button:`)),
      c.buttons.length < I.max.cardButtons && more('Add button', `${key}b:add`, () => { c.buttons.push(button(LINK)); draw(`${key}b:${c.buttons.length - 1}:label`) }), says)
  }

  const rows = (d) => {
    const out = [pills('Type of message', 'type', I.types, it.type, (i) => {
      it.type = i
      if (i === TEMPLATE) for (const b of it.buttons) if (![REPLY, LINK, CALL].includes(b.kind)) b.kind = REPLY
    }), limits(I.typeReach(it.type))]
    if (it.type === LOCATION) return [...out, el('p', { className: 'about' }, 'Asks the chat for a location, with a button to send it. WhatsApp words the message itself, so there is nothing to write.')]
    if (it.type === CAROUSEL) {
      out.push(title('Body'), ...bodyField('Text over the cards (*bold*, _italic_ work)'), title('Cards', `${it.cards.length} / ${I.max.cards}`), ...it.cards.map((_, i) => cardBlock(d, i)))
      // The same buttons as the first card's, as carousels have.
      if (it.cards.length < I.max.cards) out.push(more('Add card', 'addcard', () => { it.cards.push(card(it.cards[0]?.buttons.map((b) => button(b.kind)))); draw(`c:${it.cards.length - 1}:file`) }))
      return out
    }
    const kinds = it.type === BUTTONS ? I.headers : I.headers.slice(0, 2), h = it.header
    out.push(title('Header', 'optional'), pills('Header', 'header', kinds, Math.max(0, d.header.kind), (i) => setKind(h, i)))
    if (d.header.kind === H_TEXT) out.push(line(h, 'title', 'Header text', 'htitle'))
    else if (d.header.kind === H_PLACE) {
      out.push(line(h, 'title', "Place's name", 'htitle'), el('div', { className: 'pair' }, line(h, 'lat', 'Latitude, like -6.1754', 'lat'), line(h, 'lng', 'Longitude, like 106.8272', 'lng')),
        limits(I.reachOf({ ...d, type: BUTTONS, buttons: [] })))
    } else if (d.header.kind) out.push(file(h, 'file'))
    out.push(title('Body'), ...bodyField('Message text (*bold*, _italic_ work)'), title('Footer', 'optional'), line(it, 'footer', 'Small grey text under the message', 'footer'))
    if (it.type === LIST) return [...out, title('List'), buttonCard(d, [it.list], 0, 'l:', null, 'button:')]
    if (it.type === OFFER) {
      const ends = [['No end', 0], ['1 hour', 36e5], ['1 day', 864e5], ['3 days', 2592e5], ['7 days', 6048e5]]
      out.push(title('Offer'), line(it.offer, 'text', "Offer's title, like 20% off", 'offer'), line(it.offer, 'code', 'Code to copy', 'offercode'), line(it.offer, 'url', 'or a link to open, https://…', 'offerurl'),
        pills('How long the offer lasts', 'for', ends.map((e) => e[0]), ends.findIndex((e) => e[1] === it.offer.for), (i) => { it.offer.for = ends[i][1] }))
    }
    if (I.copies(d)) out.push(title('Show the code on'), pills('Show the code on', 'mac', ['Phones & Web', 'Phones & Mac'], it.mac ? 1 : 0, (i) => { it.mac = !!i }))
    out.push(title('Buttons', `${it.type === OFFER ? 'optional · ' : ''}${it.buttons.length} / ${I.max.buttons}`),
      ...it.buttons.map((_, i) => buttonCard(d, it.buttons, i, 'b:', it.type === TEMPLATE ? [REPLY, LINK, CALL] : [...I.kinds.keys()], 'button:')))
    if (it.buttons.length < I.max.buttons) out.push(more('Add button', 'b:add', () => { it.buttons.push(button(REPLY)); draw(`b:${it.buttons.length - 1}:label`) }))
    return out
  }

  // What happened since: the answers tried, under the message.
  let after = []
  const tell = (text) => { live.textContent = ''; requestAnimationFrame(() => { live.textContent = text }) }
  const note = (text) => { after = [el('p', { className: 'sys' }, text)]; tell(text); afterwards() }
  const answer = (label, place) => {
    const said = I.trim(draft().body).split('\n')[0]
    after = [el('div', { className: 'bub' }, el('blockquote', {}, el('b', {}, 'You'), el('span', {}, place && it.type === LOCATION ? 'You requested a location' : said)), el('p', {}, place ? icon('place') : '', place ? 'Location' : label), el('time', {}, hm(new Date()))),
      el('p', { className: 'sys' }, `A flow goes on from here along “${label}”.`)]
    tell(`They answer ${place ? 'with a location' : label}. A flow goes on from here along “${label}”.`)
    afterwards()
  }
  const copyCode = (code) => navigator.clipboard.writeText(code).then(() => note('Code copied'), () => note(`Couldn't copy ${code}`))
  const afterwards = () => {
    const at = seen.querySelector('.after')
    if (!at) return
    at.replaceChildren(...after)
    if (after.length) at.lastChild.scrollIntoView({ block: 'nearest', container: 'nearest' })
  }

  // The list a list button opens: pick a row, then Send.
  const openList = (b, from) => {
    const rows = b.sections.flatMap((s) => s.rows)
    if (!rows.length) return
    const send = el('button', { className: 'pickit', disabled: true, onclick: () => { const r = rows[picked]; close(); answer(I.trim(r.title) || 'Row') } }, 'Send')
    let picked = -1, n = 0
    const close = () => { sheet.remove(); seen.inert = false; box.querySelector(`[data-p="${from}"]`)?.focus({ preventScroll: true }) }
    const sheet = el('div', { className: 'rows', role: 'dialog', 'aria-label': b.label, onkeydown: (e) => { if (e.key === 'Escape') { e.stopPropagation(); close() } } }, el('b', {}, b.label),
      el('div', { className: 'all' }, b.sections.map((s) => [I.trim(s.title) && el('h4', {}, s.title), s.rows.map((r) => {
        const i = n++
        return el('label', {}, el('span', {}, I.trim(r.title) || 'Row', I.trim(r.desc) && el('small', {}, r.desc)), el('input', { type: 'radio', name: 'ix-row', onchange: () => { picked = i; send.disabled = false } }))
      })])),
      el('div', { className: 'ends' }, el('button', { onclick: close }, 'Cancel'), send))
    seen.inert = true
    seen.after(sheet)
    sheet.querySelector('input').focus({ preventScroll: true })
  }
  const press = (b, k) => {
    const v = I.trim(b.value)
    if (b.kind === REPLY) answer(b.label)
    else if (b.kind === SELECT) openList(b, k)
    else if (b.kind === COPY) v ? copyCode(v) : note('There is no code yet.')
    else if (b.kind === LINK) note(v ? `Opens ${v}` : 'There is no link yet.')
    else if (b.kind === CALL) note(v === 'tel:' ? 'There is no number yet.' : `Calls ${v.slice(4)}`)
    else if (v === 'send_location') answer(b.label, true)
    else note(v ? `Starts WhatsApp's ${v}` : 'There is no flow yet.')
  }

  const act = { press, code: copyCode, link: (url) => note(url ? `Opens ${url}` : 'There is no link yet.') }

  const status = [['check', 'good', 'Shows'], ['help', 'hint', 'Not sure'], ['info', 'part', 'Only partly'], ['close', 'bad', 'Hidden']]
  let strip = null
  const show = (keep) => {
    const d = draft()
    const answers = I.answers(d), problems = I.problems(d)
    for (const f of watch) f(d, problems)
    if (!keep) after = []

    const slid = strip?.scrollLeft || 0, scrolled = seen.scrollTop
    const parts = [el('h4', {}, 'Preview')]
    let m, listed = []
    strip = null
    if (d.type === CAROUSEL) {
      const c = I.carousel(d)
      m = c.top
      if (!I.trim(m.text)) m.text = "Your message's text shows here."
      strip = el('div', { className: 'strip', tabIndex: 0, role: 'group', 'aria-label': 'The cards' }, c.cards.map((x, i) => bubble(x, it.cards[i].header, `c${i}:`, act, false)))
      parts.push(bubble(m, d.header, 'p:', act), c.cards.length ? strip : '')
      listed = c.cards.flatMap((x) => x.buttons)
    } else {
      m = I.preview(d, Date.now())
      if (!I.trim(d.body) && !m.place && !m.media && !m.text.includes('*')) m.text = "Your message's text shows here."
      parts.push(bubble(m, it.header, 'p:', act))
      listed = m.buttons
    }
    parts.push(el('div', { className: 'after' }, after))
    const n = listed.reduce((n, b) => n + (b.sections || []).reduce((n, s) => n + s.rows.length, 0), 0)
    if (n) parts.push(el('p', { className: 'tip' }, icon('list'), `The list opens with ${n} row${n === 1 ? '' : 's'}.`))
    for (const p of problems) parts.push(el('p', { className: `tip ${p.hard ? 'bad' : ''}` }, icon(p.hard ? 'no' : 'info'), p.text))
    seen.replaceChildren(...parts.filter((p) => p))
    if (strip) strip.scrollLeft = slid
    seen.scrollTop = scrolled

    const r = I.reachOf(d), worst = Math.max(...r.apps)
    reach.replaceChildren(el('b', {}, worst > 1 ? "Doesn't show on every WhatsApp app" : worst ? 'May not show on every WhatsApp app' : 'Shows on every WhatsApp app'),
      el('ul', {}, r.apps.map((s, a) => el('li', { className: status[s][1] }, icon(status[s][0]), el('span', {}, I.apps[a]), el('em', {}, status[s][2])))), limits(r))
    ways.replaceChildren(el('p', {}, answers.length ? 'In a flow, each answer gets a way on of its own:' : 'Nothing in it can be answered, so a flow goes on at once. Quick replies, lists and location requests can.'),
      answers.length ? el('ul', {}, [...answers.map((a) => a.label || 'No text yet'), 'No answer'].map((w) => el('li', {}, w))) : '')
  }

  const draw = (focus = document.activeElement?.dataset?.k) => {
    const had = form.contains(document.activeElement) || document.activeElement === over, at = form.scrollTop
    watch = []
    box.querySelector('.rows')?.remove()
    seen.inert = false
    form.replaceChildren(...rows(draft()).filter((e) => e))
    show()
    form.scrollTop = at
    if (!had || !focus) return
    const to = form.querySelector(`[data-k="${focus}"]`) || form.querySelector(`[data-k^="${focus}:"]:checked`)
    if (!to) return
    to.focus({ preventScroll: true })
    // Into sight, scrolling the form and never the page.
    const a = form.getBoundingClientRect(), b = to.getBoundingClientRect()
    if (b.bottom > a.bottom - 12) form.scrollTop += b.bottom - a.bottom + 60
    else if (b.top < a.top + 12) form.scrollTop -= a.top - b.top + 60
  }
  draw()
  document.getElementById('ix-still').hidden = true
  box.hidden = document.getElementById('ix-help').hidden = false
}
