'use strict'
// What the builder and the flows share: making elements, and messages with
// buttons as WhatsApp shows them (interactive.js says what one has).
const Chat = (() => {
  const I = Interactive
  const [, H_TEXT, H_IMAGE, H_VIDEO, H_DOC] = I.headers.keys()

  const el = (tag, props, ...kids) => {
    const e = document.createElement(tag)
    if (tag === 'button') e.type = 'button'
    for (const [k, v] of Object.entries(props || {})) {
      if (k in e) e[k] = v
      else if (v !== undefined) e.setAttribute(k, v)
    }
    e.append(...kids.flat(Infinity).filter((k) => k || k === ''))
    return e
  }
  const icon = (name) => {
    const t = document.createElement('template')
    t.innerHTML = `<svg aria-hidden="true"><use href="#i-${name}"/></svg>`
    return t.content.firstChild
  }

  // *bold*, _italic_, ~struck~ and `code` show as such.
  const rich = (to, s) => {
    let plain = ''
    const flush = () => { if (plain) to.append(plain); plain = '' }
    const word = /[\p{L}\p{N}]/u
    for (let i = 0; i < s.length; i++) {
      const c = s[i], tag = { '*': 'b', _: 'i', '~': 's', '`': 'code' }[c]
      if (tag && !word.test(s[i - 1] || ' ') && /[^\s]/.test(s[i + 1] || ' ') && s[i + 1] !== c) {
        let j = i + 1
        do j = s.indexOf(c, j + 1)
        while (j > 0 && (/\s/.test(s[j - 1]) || word.test(s[j + 1] || ' ')))
        if (j > 0 && !s.slice(i, j).includes('\n')) {
          flush()
          const inside = el(tag)
          if (tag === 'code') inside.textContent = s.slice(i + 1, j)
          else rich(inside, s.slice(i + 1, j))
          to.append(inside)
          i = j
          continue
        }
      }
      plain += c
    }
    flush()
    return to
  }
  const hm = (t) => `${String(t.getHours()).padStart(2, '0')}:${String(t.getMinutes()).padStart(2, '0')}`
  const endsAt = (ms) => {
    const t = new Date(ms), now = new Date(), next = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1)
    const day = t.toDateString() === now.toDateString() ? 'today' : t.toDateString() === next.toDateString() ? 'tomorrow'
      : t.toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short', year: t.getFullYear() === now.getFullYear() ? undefined : 'numeric' }).replaceAll(',', '')
    return `Ends ${day} at ${hm(t)}`
  }

  const icons = ['reply', 'open', 'copy', 'call', 'list']
  const picture = (h) => {
    // The same element each time, or it would blink as you type.
    if (!h.pic) return el('div', { className: 'pic' }, icon(h.kind === H_VIDEO ? 'video' : 'image'))
    if (!h.pic.node) {
      const media = h.kind === H_VIDEO ? el('video', { src: `${h.pic.url}#t=0.1`, muted: true, playsInline: true, preload: 'metadata' }) : el('img', { src: h.pic.url, alt: '' })
      h.pic.node = el('div', { className: 'pic' }, media, h.kind === H_VIDEO && icon('play'))
      media.onerror = () => { h.pic.node.replaceChildren(icon(h.kind === H_VIDEO ? 'video' : 'image')) }
    }
    return h.pic.node
  }
  // An order's card, or a Pix key's (internal/ui/paycard.go).
  const card = (o) => o.pix ? el('div', { className: 'pay pix' }, el('i', {}, icon('tag')), el('span', {}, el('b', {}, o.title || 'Name'), el('small', {}, o.detail || 'Pix key')))
    : el('div', { className: 'pay' }, el('small', { className: 'ref' }, o.ref ? `Charge #${o.ref}` : 'Charge'), o.title && el('div', {}, el('b', {}, o.title), el('small', {}, o.detail)),
      el('div', { className: o.title ? 'sum' : 'sum alone' }, o.title && 'Total', el('b', {}, o.total)))

  // sheet is a form as it opens in the chat, one step at a time
  // (internal/ui/ixform.go). done gets the answers by their questions' names,
  // and close, if any, its ✕.
  let sheets = 0
  const sheet = (form, done, close) => {
    const f = I.nameForm(structuredClone(form)), made = `sheet${++sheets}`, picked = Object.create(null), texts = Object.create(null) // an answer may be named constructor
    let at = 0
    const begin = (s) => {
      const rows = I.rowsOf(s)
      picked[s.id] = rows.filter((_, i) => s.options[i].default).map((r) => r.id)
      for (const l of s.fields) texts[l.id] = l.default
      for (const o of s.options) o.follow.forEach(begin)
    }
    f.steps.forEach(begin)
    const asked = (s) => I.asksMore(s) ? [s, ...I.rowsOf(s).flatMap((r, i) => picked[s.id].includes(r.id) ? s.options[i].follow : [])] : [s]
    const answers = () => {
      const out = Object.create(null)
      for (const s of f.steps.flatMap(asked)) {
        const own = s.custom ? I.trim(texts[s.id] || '') : '', a = [...own && !s.multiple ? [] : picked[s.id], ...own ? [own] : []]
        if (a.length && s.kind !== 2) out[s.id] = a
        for (const l of s.fields) if (I.trim(texts[l.id])) out[l.id] = [I.trim(texts[l.id])]
      }
      return out
    }
    const box = el('div', { className: 'sheet', role: 'group', 'aria-label': 'The form' })
    const field = (id, label, more) => el('input', { type: 'text', maxLength: I.max.fieldText, value: texts[id] || '', placeholder: label, 'aria-label': label, autocomplete: 'off', oninput: (e) => { texts[id] = e.target.value; more?.(e.target.value) } })
    const question = (q, i) => {
      const key = `${made}-${at}-${q.id}`, out = [el(i ? 'h5' : 'h4', {}, I.trim(q.label) || 'Your question')]
      if (q.kind === 2) return [...out, q.fields.map((l, j) => field(l.id, (I.trim(l.label) || `Field ${j + 1}`) + (l.required ? ' *' : '')))]
      const boxes = I.rowsOf(q).map((r, j) => el('label', {}, el('span', {}, r.title || `Option ${j + 1}`), el('input', { type: q.multiple ? 'checkbox' : 'radio', name: key, id: `${key}-${j}`, checked: picked[q.id].includes(r.id), onchange: (e) => {
        picked[q.id] = !q.multiple ? [r.id] : e.target.checked ? [...picked[q.id], r.id] : picked[q.id].filter((x) => x !== r.id)
        if (!q.multiple) texts[q.id] = ''
        draw(`${key}-${j}`)
      } })))
      out.push(el('div', { className: q.kind === 1 ? 'pick' : 'all' }, boxes))
      if (q.custom) out.push(field(q.id, 'Your own answer', (s) => { if (!q.multiple && I.trim(s)) { picked[q.id] = []; boxes.forEach((b) => { b.lastChild.checked = false }) } }))
      return out
    }
    const draw = (focus) => {
      const s = f.steps[at], last = at === f.steps.length - 1
      const says = el('p', { className: 'bad', role: 'alert', hidden: true })
      const go = () => {
        const want = s.fields.find((l) => l.required && !I.trim(texts[l.id]))
        if (want) { says.textContent = `Fill in “${want.label}” first.`; says.hidden = false } else if (last) done(answers())
        else { at++; draw('') }
      }
      box.replaceChildren(el('div', { className: 'step' }, at ? el('button', { 'aria-label': 'Back', onclick: () => { at--; draw('') } }, icon('left')) : el('span'), el('span', {}, f.steps.length > 1 ? `${at + 1} of ${f.steps.length}` : ''),
        close ? el('button', { 'aria-label': 'Close the form', onclick: close }, icon('close')) : el('span')),
      ...asked(s).flatMap(question).flat(), says, el('button', { className: 'next', onclick: go }, I.trim(s.button) || (last ? 'Submit' : 'Next')))
      if (focus !== undefined) (focus ? document.getElementById(focus) : box.querySelector('input,.next'))?.focus({ preventScroll: true })
    }
    draw()
    return box
  }
  // bubble is a message m (Interactive.preview's) with the header h. act does
  // what its buttons do: press(b, k), code(text) and link(url).
  const bubble = (m, h, k, act, sent = true) => {
    const buttons = m.buttons.map((b, i) => el('button', { 'data-p': `${k}${i}`, onclick: () => act.press(b, `${k}${i}`) }, !(b.kind && ['form_message', 'review_and_pay'].includes(b.value)) && icon(icons[b.kind] || (b.value === 'send_location' ? 'place' : 'info')), el('span', {}, b.label)))
    const top = el('div', { className: 'top-half' })
    let text = m.text
    if (m.media === H_IMAGE || m.media === H_VIDEO) top.append(picture(h))
    if (m.media === H_DOC) top.append(el('div', { className: 'doc' }, icon('doc'), el('span', {}, m.name)))
    if (m.offer) {
      const o = m.offer
      const head = h.kind === H_TEXT && `*${I.trim(h.title)}*` // over the offer's card
      if (head && text.startsWith(head)) {
        top.append(rich(el('p'), head))
        text = text.slice(head.length + 1)
      }
      top.append(el('button', { className: 'offer', onclick: () => o.code ? act.code(o.code) : act.link(o.url) }, el('i', {}, icon('tag')),
        el('span', {}, el('b', {}, o.text || 'Offer'), o.ends ? el('span', {}, endsAt(o.ends)) : '', (o.code || o.url) && el('small', {}, o.code ? `Code: ${o.code}` : o.url))))
    }
    if (m.pay) top.append(card(m.pay))
    if (text) top.append(rich(el('p'), text))
    top.append(el('div', { className: 'last' }, m.footer && el('small', {}, m.footer), sent && el('time', {}, hm(new Date()), icon('ticks'))))
    return el('div', { className: 'bub mine' }, top, buttons.length ? el('div', { className: 'taps' }, buttons) : '')
  }

  return { el, icon, rich, hm, bubble, sheet }
})()
