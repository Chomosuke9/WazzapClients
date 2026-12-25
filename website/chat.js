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
  // bubble is a message m (Interactive.preview's) with the header h. act does
  // what its buttons do: press(b, k), code(text) and link(url).
  const bubble = (m, h, k, act, sent = true) => {
    const buttons = m.buttons.map((b, i) => el('button', { 'data-p': `${k}${i}`, onclick: () => act.press(b, `${k}${i}`) }, icon(icons[b.kind] || (b.value === 'send_location' ? 'place' : 'info')), el('span', {}, b.label)))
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
    if (m.place) top.append(el('p', { className: 'place' }, icon('place'), 'You requested a location'))
    if (text) top.append(rich(el('p'), text))
    top.append(el('div', { className: 'last' }, m.footer && el('small', {}, m.footer), sent && el('time', {}, hm(new Date()), icon('ticks'))))
    return el('div', { className: 'bub mine' }, top, buttons.length ? el('div', { className: 'taps' }, buttons) : '')
  }

  return { el, icon, rich, hm, bubble }
})()
