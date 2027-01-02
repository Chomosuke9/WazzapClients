'use strict'
{
  const $ = (id) => document.getElementById(id)
  const root = document.documentElement

  // The palettes: the page's colors are in style.css, the pictures in img/.
  // The dots are each one's bubble accent and chat, as in the dark theme.
  const palettes = [
    ['default', 'Standard', '#21c063', '#161717'],
    ['catppuccin', 'Catppuccin', '#cba6f7', '#1e1e2e'],
    ['tokyonight', 'Tokyo Night', '#7aa2f7', '#1a1b26'],
    ['gruvbox', 'Gruvbox', '#fe8019', '#282828'],
    ['everforest', 'Everforest', '#a7c080', '#2d353b'],
    ['solarized', 'Solarized', '#2aa198', '#002b36'],
    ['ayu', 'Ayu', '#e6b450', '#0d1017'],
  ]
  let picked = 0, worn = 'default'
  const night = matchMedia('(prefers-color-scheme:dark)')
  const wear = async (id) => {
    const turn = ++picked
    worn = id
    const theme = root.dataset.theme || (night.matches ? 'dark' : 'light')
    // Wait for the pictures, so the window and the page change together.
    const load = (src) => {
      const img = new Image()
      img.src = src
      return img.decode().then(() => src, () => src)
    }
    // WhatsApp Web has no palettes: it stays as it is.
    const [app, web] = await Promise.all([load(`img/app-${id}-${theme}.webp`), load(`img/web-${theme}.webp`)])
    if (turn !== picked) return
    document.querySelectorAll('.win source').forEach((s) => s.remove())
    $('shot-app').src = app
    $('shot-web').src = web
    if (id === 'default') delete root.dataset.pal
    else root.dataset.pal = id
    try { localStorage.setItem('palette', id) } catch {}
  }
  let saved = 'default'
  try { saved = localStorage.getItem('palette') || saved } catch {}
  if (!palettes.some(([id]) => id === saved)) saved = 'default'
  $('pals').insertAdjacentHTML('beforeend', palettes.map(([id, name, acc, chat], i) =>
    `<label style="--i:${i}"><input type="radio" name="pal" id="pal-${id}" value="${id}"${id === saved ? ' checked' : ''}>` +
    `<i style="background:linear-gradient(115deg,${acc} 50%,${chat} 50%)"></i>${name}</label>`).join(''))
  $('pals').addEventListener('change', (e) => wear(e.target.value))
  if (saved !== 'default' || root.dataset.theme) wear(saved)
  night.addEventListener('change', () => wear(worn))
  new MutationObserver(() => wear(worn)).observe(root, { attributes: true, attributeFilter: ['data-theme'] })

  // The edge between the app and WhatsApp Web, to drag along the picture.
  {
    const split = $('split'), win = split.parentElement
    let at = 55, grab = null
    // In pixels: the picture's width, how much of it is in sight (it can go on
    // past the window's side), and how far the edge goes. It leans by a sixth
    // of the width and straightens at the borders, so either app can take all
    // of what's in sight.
    const size = () => {
      const box = win.getBoundingClientRect(), w = box.width || 1, seen = Math.min(w, root.clientWidth - box.left)
      return { left: box.left, w, seen, most: seen < w * .84 ? seen + w * .08 : (w + seen) / 2 }
    }
    // The grip is on the edge, except near the borders: there it stays in
    // sight while the edge goes on. Each stretch is where grip and edge part,
    // the edge's end and the grip's.
    const near = 26
    const ends = ({ w, seen, most }) => [[Math.min(110, w * .2), 0, near], [Math.max(seen - 110, w * .2), most, seen - near]]
    const between = (x, a, b, c, d) => c + (x - a) / (b - a) * (d - c)
    const gripAt = (x, s) => {
      const [l, r] = ends(s)
      return x < l[0] ? between(x, l[1], l[0], l[2], l[0]) : x > r[0] ? between(x, r[0], r[1], r[0], r[2]) : x
    }
    const edgeAt = (x, s) => {
      const [l, r] = ends(s)
      return x < l[0] ? between(x, l[2], l[0], l[1], l[0]) : x > r[0] ? between(x, r[0], r[2], r[0], r[1]) : x
    }
    const move = (to) => {
      const s = size(), most = s.most / s.w * 100
      at = Math.max(0, Math.min(most, to))
      const x = at / 100 * s.w, top = x + Math.min(16, at * 2, (100 - at) * 2) / 200 * s.w
      win.style.setProperty('--at', at)
      split.style.setProperty('--grip', `${gripAt(x, s) - x}px`)
      split.style.setProperty('--name', `${Math.min(0, s.seen - top)}px`)
      split.classList.toggle('end', at === 0 || at === most)
      const share = Math.round(at / most * 100)
      split.setAttribute('aria-valuenow', share)
      split.setAttribute('aria-valuetext', `${share}% WazzapClients`)
    }
    split.addEventListener('pointerdown', (e) => {
      if (e.button) return
      const s = size()
      grab = e.clientX - s.left - gripAt(at / 100 * s.w, s)
      split.setPointerCapture(e.pointerId)
    })
    split.addEventListener('pointermove', (e) => {
      if (grab === null) return
      const s = size()
      move(edgeAt(Math.max(near, Math.min(s.seen - near, e.clientX - s.left - grab)), s) / s.w * 100)
    })
    // Or Chrome drags the picture under the edge, and cancels the pointer.
    win.addEventListener('dragstart', (e) => e.preventDefault())
    split.addEventListener('lostpointercapture', () => { grab = null })
    split.addEventListener('keydown', (e) => {
      const to = { ArrowLeft: at - 2, ArrowDown: at - 2, ArrowRight: at + 2, ArrowUp: at + 2, PageDown: at - 10, PageUp: at + 10, Home: 0, End: 100 }[e.key]
      if (to === undefined || e.ctrlKey || e.altKey || e.metaKey) return
      e.preventDefault()
      move(to)
    })
    addEventListener('resize', () => move(at))
    split.hidden = false
    // On a phone most of the picture is past the side: leave room for both names.
    {
      const s = size()
      move(Math.min(at, (s.seen - 134) / s.w * 100 - 8))
    }
  }

  // The hash says what shows: an element of the docs, or of the showcase.
  const articles = [...document.querySelectorAll('article')]
  const show = () => {
    const el = $(decodeURIComponent(location.hash.slice(1)))
    const art = el?.closest('article')
    root.dataset.view = art ? 'docs' : 'showcase'
    for (const a of articles) a.classList.toggle('on', a === art)
    for (const a of document.querySelectorAll('.pages a')) {
      const id = a.hash.slice(1)
      if (a.parentElement.tagName === 'DIV') a.parentElement.classList.toggle('on', id === art?.id)
      a.classList.toggle('here', id === el?.id)
      const now = id === el?.id ? 'location' : id === art?.id ? 'page' : ''
      if (now) a.setAttribute('aria-current', now)
      else a.removeAttribute('aria-current')
    }
    document.title = art ? `${art.querySelector('h1').textContent} · WazzapClients` : 'WazzapClients'
    if (!el || el.id === 'top' || el === art) scrollTo({ top: 0, behavior: 'instant' })
    else el.scrollIntoView({ behavior: 'instant' })
  }
  addEventListener('hashchange', show)
  // A link to where the page already is changes no hash, but still goes there.
  addEventListener('click', (e) => {
    const a = e.target.closest('a[href^="#"]')
    if (!a) return
    // Skipping to the content of a page of the docs stays there.
    if (a.hash === '#main') {
      e.preventDefault()
      const to = articles.find((x) => x.classList.contains('on')) || $('main')
      to.tabIndex = -1
      to.focus({ preventScroll: true })
      to.scrollIntoView({ behavior: 'instant' })
    } else if (a.hash === location.hash) show()
  })
  show()

  // Search: every heading of the docs with the text under it.
  const index = articles.flatMap((art) => {
    const page = art.querySelector('h1').textContent
    const parts = [{ id: art.id, page, title: page, text: '' }]
    for (const el of art.children) {
      if (/^H[2-4]$/.test(el.tagName)) parts.push({ id: el.id, page, title: el.textContent, text: '' })
      else if (!/^(H1|SCRIPT)$/.test(el.tagName) && !el.matches('.fv,.give')) parts.at(-1).text += ' ' + el.textContent.replace(/\s+/g, ' ')
    }
    return parts
  })
  const add = (to, tag, text) => {
    const el = document.createElement(tag)
    el.textContent = text
    to.append(el)
    return el
  }
  const search = () => {
    const words = $('find').value.toLowerCase().split(/\s+/).filter(Boolean)
    const out = $('found')
    out.replaceChildren()
    if (!words.length) return
    const hits = index.map((p) => {
      const title = p.title.toLowerCase(), text = p.text.toLowerCase()
      if (!words.every((w) => title.includes(w) || text.includes(w))) return null
      return { p, at: text.indexOf(words[0]), rank: words.filter((w) => title.includes(w)).length }
    }).filter(Boolean).sort((a, b) => b.rank - a.rank).slice(0, 12)
    if (!hits.length) add(out, 'p', 'Nothing in the docs says that. Try one word of it.')
    for (const { p, at } of hits) {
      const a = add(out, 'a', p.title)
      a.href = '#' + p.id
      const from = Math.max(0, at - 30)
      const sub = add(a, 'small', p.title === p.page ? '' : p.page + ': ')
      if (at < 0) sub.append(p.text.trim().slice(0, 80))
      else {
        sub.append((from ? '…' : '') + p.text.slice(from, at))
        add(sub, 'mark', p.text.slice(at, at + words[0].length))
        sub.append(p.text.slice(at + words[0].length, at + 60) + '…')
      }
    }
  }
  $('find').addEventListener('input', search)
  $('found').addEventListener('click', (e) => {
    if (!e.target.closest('a')) return
    $('find').value = ''
    search()
  })

  // Privacy mode's picture shows the row or message the pointer is on.
  {
    // x, y, width and height, in the picture's 1440x960.
    const rows = [[20, 342, 596, 114], [20, 456, 596, 120], [20, 576, 596, 152], [20, 728, 596, 122], [20, 850, 596, 110],
      [656, 0, 784, 96], [732, 98, 676, 28], [1104, 136, 336, 92], [732, 304, 516, 434], [732, 738, 244, 114]]
    const peek = $('peek')
    const look = (e) => {
      const box = peek.getBoundingClientRect(), k = 1440 / box.width
      const x = (e.clientX - box.left) * k, y = (e.clientY - box.top) * k
      const r = rows.find(([l, t, w, h]) => x >= l && x < l + w && y >= t && y < t + h)
      peek.classList.toggle('on', !!r)
      if (r) peek.lastElementChild.style.clipPath = `inset(${r[1] / 9.6}% ${(1440 - r[0] - r[2]) / 14.4}% ${(960 - r[1] - r[3]) / 9.6}% ${r[0] / 14.4}%)`
    }
    peek.addEventListener('pointermove', look)
    peek.addEventListener('pointerdown', look)
    peek.addEventListener('pointerleave', (e) => { if (e.pointerType === 'mouse') peek.classList.remove('on') })
  }

  // And the page can do the same.
  {
    const btn = $('hide'), toast = $('toast')
    const touch = () => matchMedia('(hover:none)').matches
    const set = (on) => {
      root.toggleAttribute('data-hide', on)
      btn.textContent = on ? 'Show the page again' : 'Try it on this page'
      toast.replaceChildren()
      if (!on) return
      add(toast, 'span', `Privacy mode is on. ${touch() ? 'Tap' : 'Point at'} something to see it.`)
      add(toast, 'button', 'Turn off').addEventListener('click', () => {
        set(false)
        if (root.dataset.view === 'showcase') btn.focus({ preventScroll: true })
      })
    }
    btn.hidden = false
    btn.addEventListener('click', () => set(!root.hasAttribute('data-hide')))
    addEventListener('keydown', (e) => { if (e.key === 'Escape' && root.hasAttribute('data-hide')) set(false) })
    addEventListener('pointerdown', (e) => {
      if (!root.hasAttribute('data-hide') || e.pointerType === 'mouse') return
      document.querySelector('.see')?.classList.remove('see')
      e.target.closest('h1,h2,h3,h4,p,li,dt,dd,th,td,pre,legend,img')?.classList.add('see')
    })
  }

  // What an AI needs to write a flow, with room for what it should do.
  for (const p of document.querySelectorAll('.give')) {
    const b = p.firstElementChild, name = b.textContent
    b.addEventListener('click', async () => {
      const said = await navigator.clipboard.writeText('Write a flow for WazzapClients, a WhatsApp client. Answer with one whole .flow.json file, made as the page below says. What the flow should do:\n\n(describe it here)\n\n---\n\n' + $('flows-md').textContent)
        .then(() => "Copied: paste it, and say what you'd like", () => "This browser didn't let it be copied")
      b.textContent = said
      setTimeout(() => { b.textContent = name }, 3500)
    })
    p.hidden = false
  }

  for (const pre of document.querySelectorAll('pre')) {
    const box = document.createElement('div')
    box.className = 'code'
    pre.replaceWith(box)
    box.append(pre)
    const b = add(box, 'button', 'Copy')
    b.className = 'copy'
    b.type = 'button'
    b.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(pre.textContent.trimEnd())
        b.textContent = 'Copied'
      } catch {
        getSelection().selectAllChildren(pre)
        b.textContent = 'Selected'
      }
      setTimeout(() => { b.textContent = 'Copy' }, 1500)
    })
  }
}
