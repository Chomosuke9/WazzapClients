'use strict'
// What moves on the showcase as it comes into sight. Without this script
// everything is in its place already, and it does nothing for who asked for
// less motion. The window and the palettes, seen first, are style.css's.
if (!matchMedia('(prefers-reduced-motion:reduce)').matches && 'IntersectionObserver' in window) {
  const $ = (id) => document.getElementById(id)
  const all = (q, from = document) => [...from.querySelectorAll(q)]
  const wait = (ms) => new Promise((r) => setTimeout(r, ms))
  const spring = 'linear(0,.36 9%,.86 21%,1.07 33%,1.045 45%,.988 62%,1.003 80%,1)'
  const settle = 'cubic-bezier(.16,1,.3,1)'

  // hold keeps an element at the start of its animation, until it's played.
  const held = new Set()
  const hold = (el, frames, options) => {
    const a = el.animate(frames, { fill: 'backwards', ...options })
    a.pause()
    held.add(a)
    a.finished.then(() => held.delete(a), () => {})
    return a
  }
  const pop = (el, delay = 0, from = '0 100%') => hold(el, [
    { opacity: 0, scale: .55, translate: '0 .7em', transformOrigin: from },
    { opacity: 1, offset: .3 },
    { opacity: 1, scale: 1, translate: '0 0', transformOrigin: from },
  ], { duration: 620, delay, easing: spring })
  const play = (...some) => some.flat().forEach((a) => a.play())
  // On paper nothing comes into sight.
  addEventListener('beforeprint', () => held.forEach((a) => a.finish()))

  // when runs once, as this much of an element is in sight, or any of it for
  // who comes back up to it.
  const when = (el, part, run) => {
    if (!el) return
    new IntersectionObserver((seen, watch) => {
      const { isIntersecting, intersectionRatio, boundingClientRect } = seen.at(-1)
      if (!isIntersecting || intersectionRatio < part && boundingClientRect.top > 0) return
      watch.disconnect()
      run()
    }, { rootMargin: '0px 0px -14%', threshold: [0, part] }).observe(el)
  }

  // Where the window and the palettes are further down, as on a phone, they wait too.
  const below = (box) => box.getBoundingClientRect().top > innerHeight * .8
  const win = document.querySelector('.win'), pals = all('#pals label')
  // Not the window itself: it's up in the air by now.
  if (below(win.parentElement)) {
    win.style.animation = 'none'
    const falls = hold(win, [{ opacity: 0, translate: '0 -100vh', rotate: '-7deg' }, { opacity: 1, offset: .08 }, { opacity: 1, translate: '0 0', rotate: '0deg' }], { duration: 900, easing: 'cubic-bezier(.22,1.15,.36,1)' })
    when(win.parentElement, .3, () => play(falls))
  }
  if (below($('pals'))) {
    pals.forEach((el) => { el.style.animation = 'none' })
    const come = pals.map((el, i) => pop(el, i * 70))
    when($('pals'), .4, () => play(come))
  }

  // The digits of a number roll up to it from 0.
  const roll = (el) => {
    const text = el.textContent, turns = []
    const row = (x) => Object.assign(document.createElement('span'), { textContent: x })
    const parts = text.split(/(\d)/).filter(Boolean).map((x) => {
      if (!/^\d$/.test(x)) return Object.assign(row(x), { ariaHidden: 'true' })
      const box = Object.assign(row(''), { className: 'dg', ariaHidden: 'true' }), strip = row(''), n = +x || 10
      strip.append(...Array.from({ length: n + 1 }, (_, d) => row(d % 10)))
      box.append(row(x), strip)
      turns.push(hold(strip, [{ translate: '0 0' }, { translate: `0 ${-n / (n + 1) * 100}%` }],
        { duration: 1000, delay: turns.length * 70, easing: 'cubic-bezier(.2,.85,.25,1)', fill: 'both' }))
      return box
    })
    el.replaceChildren(Object.assign(row(text), { className: 'aloud' }), ...parts)
    Promise.all(turns.map((a) => a.finished)).then(() => { el.textContent = text })
    return turns
  }
  for (const p of all('.facts p')) {
    const turns = roll(p.querySelector('b'))
    when(p, .6, () => play(turns))
  }
  const table = document.querySelector('#light table')
  if (table) {
    const turns = all('td b', table).flatMap(roll)
    when(table, .3, () => play(turns))
  }

  // The memory of each app is drawn as it was measured, from left to right.
  const area = document.querySelector('#light .area')
  if (area) {
    const line = hold(area.querySelector('svg'), [{ clipPath: 'inset(-9px 100% -9px -9px)' }, { clipPath: 'inset(-9px -9px -9px -9px)' }], { duration: 1700, easing: 'cubic-bezier(.45,0,.25,1)' })
    const ends = all(':scope>s,:scope>b', area).map((el) => hold(el, [{ opacity: 0, scale: .4, transformOrigin: el.matches('b') ? '100% 100%' : '50% 50%' }, { opacity: 1, offset: .3 }, { opacity: 1, scale: 1, transformOrigin: el.matches('b') ? '100% 100%' : '50% 50%' }], { duration: 560, delay: 1450, easing: spring }))
    when(area, .5, () => play(line, ends))
  }

  // The flow is put together: each block, and the wires that lead to it.
  const plot = document.querySelector('#flow .plot')
  if (plot) {
    const at = (el) => [parseFloat(el.style.left), parseFloat(el.style.top)]
    const nodes = all('.node', plot).map((el) => [el, ...at(el)]).sort((a, b) => a[1] - b[1] || a[2] - b[2])
    const last = nodes.at(-1)[1] || 1
    const blocks = nodes.map(([el, x, y], i) => pop(el, i * 85, '0 24px'))
    const wires = all('path', plot).map((p) => {
      const x = parseFloat(p.getAttribute('d').slice(1))
      p.setAttribute('pathLength', 1)
      const a = hold(p, [{ strokeDasharray: '1 2', strokeDashoffset: 1.01 }, { strokeDasharray: '1 2', strokeDashoffset: 0 }], { duration: 520, delay: 260 + x / last * 760, easing: settle })
      a.finished.then(() => p.removeAttribute('pathLength'))
      return a
    })
    when($('flow'), .3, () => play(blocks, wires))
  }
  // Messages come one after the other, each from its own side.
  for (const [chat, part] of [[document.querySelector('#flow .talk'), .3], [$('talk'), .5]]) {
    if (!chat) continue
    const said = [...chat.children].map((el, i) => pop(el, 200 + i * 340, el.matches('.mine') ? '100% 100%' : el.matches('.sys') ? '50% 50%' : '0 100%'))
    when(chat, part, () => play(said))
  }
  const sent = document.querySelector('#ix .seen .bub')
  if (sent) {
    const comes = pop(sent)
    when(sent, .4, () => play(comes))
  }

  // Ctrl, Shift and P go down, and the chats in the picture are covered.
  const peek = $('peek'), keys = all('#features kbd')
  {
    const cover = hold(peek.lastElementChild, [{ opacity: 1, clipPath: 'inset(0 0 0 0)' }, { opacity: 1, clipPath: 'inset(100% 0 0 0)' }], { duration: 520, easing: 'cubic-bezier(.6,0,.2,1)' })
    when(peek, .5, async () => {
      await wait(1100)
      const down = []
      for (const k of keys) {
        down.push(k.animate([{}, { translate: '0 .16em', boxShadow: '0 0 0 var(--under)' }], { duration: 90, fill: 'forwards', easing: 'ease-out' }))
        await wait(210)
      }
      play(cover)
      await wait(160)
      down.forEach((a) => a.reverse())
    })
  }

  // Bima's message as it came, until it turns over into what the picture
  // shows. Drawn over the picture, in its own 1080 by 330.
  const words = document.querySelector('#more .topleft')
  if (words) {
    words.insertAdjacentHTML('afterend', `<svg class="turns" viewBox="0 0 1080 330" preserveAspectRatio="xMinYMin slice" aria-hidden="true">
      <clipPath id="line"><path d="M104 91h956v40H104z"/></clipPath><path fill="#fff" d="M104 91h956v40H104z"/>
      <g><text x="108" y="118" font-size="25.3" fill="#0a0a0a">Rapat hari ini ditunda sampai minggu depan karena bos lagi sakit.</text><text x="1056" y="125" font-size="19.2" fill="#5c5c5c" text-anchor="end">09:34</text></g>
      <g><image href="${words.getAttribute('src')}" width="1080" height="330" clip-path="url(#line)"/></g></svg>`)
    const svg = words.nextElementSibling, [was, now] = all('g', svg)
    now.style.visibility = 'hidden'
    when(words, .6, async () => {
      await wait(1300)
      await was.animate([{ scale: '1 1' }, { scale: '1 .04' }], { duration: 130, easing: 'ease-in', fill: 'forwards' }).finished
      was.style.visibility = 'hidden'
      now.style.visibility = ''
      await now.animate([{ scale: '1 .04' }, { scale: '1 1' }], { duration: 560, easing: spring }).finished
      svg.remove()
    })
  }

  // The header takes the color of what's under it.
  const top = document.querySelector('.top'), sections = all('#showcase>section')
  const wears = { bench: 'chat', facts: 'chat', extras: 'chat', bots: 'night', band: 'page', usual: 'page' }
  let due = false
  const dress = () => {
    due = false
    const edge = top.offsetHeight + 2
    const under = document.documentElement.dataset.view !== 'docs' && sections.find((el) => el.getBoundingClientRect().bottom > edge)
    top.dataset.on = under && wears[under.classList[0]] || ''
  }
  const soon = () => { if (!due) { due = true; requestAnimationFrame(dress) } }
  for (const what of ['scroll', 'resize', 'hashchange']) addEventListener(what, soon, { passive: true })
  dress()
}
