'use strict'
// The message box to type slash commands in, as the app reads them
// (internal/command, internal/ui/slash.go), in a group of made-up people.
{
  const $ = (id) => document.getElementById(id)
  const say = $('slash'), talk = $('talk'), sheet = $('sheet'), rows = $('rows'), head = $('head')
  const add = (to, tag, text = '', cls = '') => {
    const el = document.createElement(tag)
    el.textContent = text
    if (cls) el.className = cls
    if (tag === 'button') el.type = 'button'
    to.append(el)
    return el
  }
  const icon = (to, name) => to.insertAdjacentHTML('beforeend', `<svg aria-hidden="true"><use href="#i-${name}"/></svg>`)

  // The commands of the app that this chat can play, in its order and words.
  const text = (name, about, more) => ({ name, about, kind: 'text', ...more })
  const cmds = [
    { name: 'lockdown', about: 'Lets only admins send messages, or everyone again',
      opts: [{ name: 'mode', about: 'on: only admins send; off: everyone sends', kind: 'choice', of: ['on', 'off'] }] },
    { name: 'sticker', about: 'Turns the photo you pick into a sticker',
      opts: [text('top', 'Text along the top; a new line (Shift+Enter) starts the bottom text', { until: '\n' }),
        text('bottom', 'Text along the bottom')] },
    { name: 'raffle', about: 'Draws members of the group at random and announces them',
      opts: [{ name: 'winners', about: 'How many to draw (1 if you leave it out)', kind: 'number', min: 1, max: 50 }] },
    { name: 'calc', about: 'Works out a sum as you type, and sends it with the answer',
      opts: [text('sum', '', { need: true })] },
    { name: 'afk', about: "Replies for you while you're away, until you send a message",
      opts: [text('reason', "Why you're away, shown in the reply")] },
    { name: 'snippet', about: 'Sends a saved message, or saves the message you reply to',
      opts: [{ name: 'action', about: 'send a saved message, or save the message you reply to', kind: 'choice', of: ['send', 'save'], need: true },
        text('snippet', 'the snippet to send, or the name to save it under (made up when empty)', { snippets: true })] },
  ]
  const others = 'add kick promote demote link description purge ghost whisper catch'.split(' ')
  const snippets = [
    ['Greeting', '{greeting} {first}! Thanks for reaching out. How can I help?'],
    ['Office hours', "We're available Monday to Friday, 09:00–17:00."],
    ['Payment details', 'Here are the payment details for your order.'],
  ]
  const members = ['Andre', 'Bima', 'Clara', 'Dewi']
  const lines = ['Lady Luck smiles on', 'The dice have spoken', 'And the lucky ones are', 'Drumroll, please',
    'The wheel stopped on', 'Winner winner, chicken dinner', 'Picked from a very fancy hat', 'The hamster on the wheel chose']

  let reply = null // the message replied to; given is one the page chose
  let sel = -1, moved = false, shownFor = '', dismissed = null, problem = null, problemAt = ''
  let ans = 0, more = false, locked = false, away = null, visitor = 0
  let q = null

  // Reads a command as Parse does: its name, or its options' values and
  // the one the caret is in.
  const parse = (s, caret) => {
    if (s[0] !== '/') return null
    let at = s.search(/\s|$/)
    const name = s.slice(1, at).toLowerCase(), cmd = cmds.find((c) => c.name === name)
    if (at === s.length || caret <= at) {
      const list = cmds.filter((c) => c.name.startsWith(name))
      return list.length ? { naming: true, name, cmd, rows: list, from: 0, to: at } : null
    }
    if (!cmd) return null
    const vals = cmd.opts.map(() => null)
    let ended = false // an option's separator ended the last one
    cmd.opts.forEach((o, i) => {
      const from = at + s.slice(at).search(/\S|$/)
      if (o.kind === 'text') {
        if (from === s.length && !ended && !(o.until && s.includes(o.until, at))) return
        const cut = o.until ? s.indexOf(o.until, at) : -1, stop = cut < 0 ? s.length : cut
        const start = Math.min(from, stop)
        vals[i] = { text: s.slice(start, stop).trimEnd(), from: start, to: stop, done: true }
        ended = cut >= 0
        at = ended ? cut + o.until.length : stop
        return
      }
      if (from === s.length) return
      const word = /^\S+/.exec(s.slice(from))[0], v = { text: word, from, to: from + word.length, done: true }
      if (o.kind === 'choice') {
        const c = o.of.find((x) => x === word.toLowerCase())
        if (c) v.text = c
        else if (o.need) Object.assign(v, { done: false, err: `pick ${o.of.join(' or ')}` })
        else return
      } else if (!/^[+-]?\d+$/.test(word)) return
      else if (+word < o.min || +word > o.max) Object.assign(v, { done: false, err: `type a number from ${o.min} to ${o.max}` })
      vals[i] = v
      at = v.to
    })
    const p = { cmd, vals, extra: /\S+/.exec(s.slice(at))?.[0], from: caret, to: caret, word: '', rows: [] }
    p.at = vals.findIndex((v) => v && caret >= v.from && caret <= v.to)
    if (p.at >= 0) Object.assign(p, { from: vals[p.at].from, to: vals[p.at].to, word: s.slice(vals[p.at].from, caret) })
    else p.at = vals.findIndex((v, i) => !v && i >= vals.findLastIndex((w) => w && w.to < caret))
    const o = cmd.opts[p.at], w = p.word.trim().toLowerCase()
    if (o?.of) p.rows = o.of.filter((x) => x.startsWith(w)).map((x) => ({ value: x }))
    if (o?.snippets && vals[0]?.text === 'send') {
      p.rows = snippets.filter((x) => x.join('\n').toLowerCase().includes(w))
        .sort((a, b) => b[0].toLowerCase().startsWith(w) - a[0].toLowerCase().startsWith(w)).map(([value, sub]) => ({ value, sub }))
    }
    if (cmd.name === 'calc' && vals[0]) {
      try { p.value = Calculator.calc(vals[0].text, ans) } catch (e) {
        if (!e.unfinished) p.wrong = e.message[0].toUpperCase() + e.message.slice(1)
      }
    }
    return p
  }
  const missing = (p) => p.cmd.opts.filter((o, i) => o.need && !p.vals[i])
  const problemOf = (p) => {
    if (!p.cmd) return `/${p.name} isn't a command.`
    if (p.naming) p = parse(`/${p.name} `, p.name.length + 2)
    if (p.extra) return `"${p.extra}" doesn't fit any option of /${p.cmd.name}.`
    const i = p.vals.findIndex((v) => v?.err)
    if (i >= 0) return `${p.cmd.opts[i].name}: ${p.vals[i].err}`
    const m = missing(p)
    return m.length ? `Fill in ${m.map((o) => o.name).join(' and ')}.` : ''
  }
  const shown = () => q && say.value !== dismissed
  const isPad = () => q && !q.naming && q.cmd.name === 'calc'
  // Whether Enter picks the lit row instead of running the command.
  const picks = () => {
    if (!shown() || !q.rows.length) return false
    if (q.naming || moved) return true
    const o = q.cmd.opts[q.at], v = q.vals[q.at]
    if (o.snippets) return !snippets.some(([n]) => n.toLowerCase() === v?.text.toLowerCase())
    if (q.word) return !v?.done
    return !!o.need && !v
  }

  const usage = (to, c, p) => {
    const box = add(to, 'span', '', 'usage')
    add(box, 'b', '/' + c.name)
    c.opts.forEach((o, i) => add(box, 'i', o.need ? o.name : `${o.name} (optional)`, p?.at === i ? 'cur' : ''))
  }
  const row = (to, c, p) => {
    icon(add(to, 'span', '', 'disc'), c.name)
    const box = add(to, 'span', '', 'names')
    usage(box, c, p)
    add(box, 'small', c.about)
  }
  const light = () => {
    [...rows.children].forEach((li, i) => li.setAttribute('aria-selected', i === sel))
    const on = rows.children[sel]
    if (on) {
      say.setAttribute('aria-activedescendant', on.id)
      if (on.offsetTop < rows.scrollTop) rows.scrollTop = on.offsetTop
      else if (on.offsetTop + on.offsetHeight > rows.scrollTop + rows.clientHeight) rows.scrollTop = on.offsetTop + on.offsetHeight - rows.clientHeight
    } else say.removeAttribute('aria-activedescendant')
  }
  const drawPicks = () => {
    head.replaceChildren()
    const o = q.cmd?.opts[q.at]
    if (problem && problemAt === say.value) add(head, 'p', problem, 'bad')
    else if (q.naming) add(head, 'p', q.name ? `Commands matching /${q.name}` : 'Commands')
    else if (o) add(add(head, 'p'), 'b', o.name).after(' ', o.about)
    else add(head, 'p', 'Press Enter to run')
    if (!q.naming) row(add(head, 'div', '', 'cmd'), q.cmd, q)
    rows.hidden = !q.rows.length
    rows.replaceChildren()
    q.rows.forEach((r, i) => {
      const li = add(rows, 'li')
      li.id = 'pick-' + i
      li.setAttribute('role', 'option')
      if (q.naming) row(li, r)
      else {
        const box = add(li, 'span', '', 'names')
        add(box, 'span', r.value)
        if (r.sub) add(box, 'small', r.sub)
      }
      li.addEventListener('click', () => pick(i))
    })
  }

  // The keypad is made once: what has the focus stays.
  const spoken = { C: 'Clear', '%': 'percent', '⌫': 'Delete', '÷': 'divided by', xʸ: 'to the power of', '×': 'times', '√': 'square root of', '−': 'minus',
    '+': 'plus', ans: 'last answer', '.': 'point', '()': 'bracket', '⋯': 'More keys', '!': 'factorial', π: 'pi', ',': 'comma' }
  const drawKeys = () => {
    for (const k of [...Calculator.more, ...Calculator.keys].flat()) {
      const b = add($('keys'), 'button', k === '⌫' ? '' : k)
      if (k === '⌫') icon(b, 'back')
      if (spoken[k]) b.setAttribute('aria-label', spoken[k])
      b.className = k === 'C' ? 'bad' : /^[\d.]+$/.test(k) ? 'num' : k.length > 2 ? 'fn' : ''
      if (Calculator.more.some((r) => r.includes(k))) b.dataset.more = ''
      b.addEventListener('click', (e) => {
        if (k === '⋯') {
          more = !more
          update()
        } else {
          const start = q.cmd.name.length + 2
          type(Calculator.press(say.value, start, say.selectionStart, k))
        }
        focusBox(e)
      })
      if (k === '⋯') b.id = 'keys-more'
    }
  }
  const plain = (n) => n.toLocaleString('en-US', { useGrouping: false, maximumFractionDigits: 12 })
  const drawPad = () => {
    const ok = q.value !== undefined, sum = q.vals[0]?.text || '', out = $('ans')
    $('keys-more').setAttribute('aria-expanded', more)
    for (const b of $('keys').querySelectorAll('[data-more]')) b.hidden = !more
    $('sum').textContent = sum || 'Type a sum, or use the keys'
    $('sum').classList.toggle('none', !sum)
    const bad = problem && problemAt === say.value ? problem : q.wrong
    const answer = bad || (ok ? `= ${Calculator.format(q.value)}` : '= …')
    if (out.textContent !== answer) out.textContent = answer
    out.className = bad ? 'ans bad' : ok ? 'ans' : 'ans none'
    for (const b of sheet.querySelectorAll('.acts button')) b.disabled = !ok
    const chips = $('chips'), nums = reply ? Calculator.numbers(reply.text) : [], key = nums.join()
    if (chips.dataset.of === key) return
    chips.dataset.of = key
    chips.replaceChildren()
    const chip = (label, s, cls) => add(chips, 'button', label, cls).addEventListener('click', (e) => {
      type(Calculator.insert(say.value, q.cmd.name.length + 2, say.selectionStart, s))
      focusBox(e)
    })
    if (nums.length) add(chips, 'p', 'From the message')
    for (const n of nums) chip(Calculator.format(n), plain(n))
    if (nums.length > 1) chip(`Σ ${Calculator.format(nums.reduce((a, b) => a + b))}`, `(${nums.map(plain).join(' + ')})`, 'all')
  }

  // What goes after the text, faded: the answer, or the options left.
  const hint = () => {
    if (!q || q.naming || say.selectionStart !== say.value.length) return ''
    if (q.value !== undefined) return `  = ${Calculator.format(q.value)}`
    const typed = q.vals.findLastIndex(Boolean)
    const left = q.cmd.opts.map((o, i) => {
      if (i < typed || q.vals[i]) return ''
      const name = o.need ? o.name : `[${o.name}]`
      return q.cmd.opts[i - 1]?.until ? `(new line) ${name}` : name
    }).filter(Boolean).join(' ')
    return left && (/\s$/.test(say.value) ? left : ' ' + left)
  }
  const update = () => {
    q = parse(say.value, say.selectionStart)
    const key = q ? [q.name, q.word, q.at, q.rows.length, q.naming].join('\0') : ''
    if (key !== shownFor) {
      shownFor = key
      moved = false
      sel = picks() ? 0 : -1
    }
    const on = !!shown(), was = talk.clientHeight
    sheet.hidden = !on
    $('picks').hidden = !on || isPad()
    $('pad').hidden = !on || !isPad()
    if (on && isPad()) drawPad()
    else if (on) drawPicks()
    light()
    const echo = $('echo'), name = q ? say.value.slice(0, q.naming ? say.value.length : q.cmd.name.length + 1) : ''
    echo.replaceChildren()
    if (name) add(echo, 'mark', name)
    echo.append(say.value.slice(name.length))
    add(echo, 'i', hint() || '\u200b')
    $('send').disabled = !say.value.trim()
    if (talk.clientHeight !== was) talk.scrollTop = talk.scrollHeight
  }
  // Mouse and keyboard go on in the box; a tap mustn't bring up a phone's
  // keyboard over the keys, nor a key pressed with Enter lose the focus.
  const focusBox = (e) => { if (e?.detail !== 0 && matchMedia('(hover:hover)').matches) say.focus({ preventScroll: true }) }
  const type = (edit) => {
    if (!edit) return
    const [from, to, s] = edit
    say.setRangeText(s, from, to, 'end')
    update()
  }
  const set = (s) => type([0, say.value.length, s])
  const pick = (i) => {
    const r = q.rows[i]
    if (q.naming) type([0, q.to, '/' + r.name + (/\s/.test(say.value[q.to] || '') ? '' : ' ')])
    else type([q.from, q.to, r.value + ' '])
    focusBox()
  }

  // The chat.
  const clock = (ms = 0) => new Date(Date.now() + ms).toTimeString().slice(0, 5)
  const put = (el) => {
    talk.append(el)
    talk.scrollTop = talk.scrollHeight
    return el
  }
  // *bold*, _italic_ and @mentions, in the messages the commands write.
  const rich = (to, s) => {
    for (const part of s.split(/(\*[^*\n]+\*|_[^_\n]+_|@\p{L}+)/u)) {
      if (/^[*_]/.test(part)) add(to, part[0] === '*' ? 'b' : 'em', part.slice(1, -1))
      else if (part[0] === '@') add(to, 'b', part, 'at')
      else to.append(part)
    }
  }
  const quote = (to, m) => {
    const box = add(to, 'blockquote')
    add(box, 'b', m.who || 'You')
    add(box, 'span', m.text)
  }
  const message = (m, { when = 0, to, plainly } = {}) => {
    const el = document.createElement('div')
    el.className = m.who ? 'bub' : 'bub mine'
    if (m.who) add(el, 'b', m.who, 'name')
    if (to) quote(el, to)
    if (m.canvas) el.append(m.canvas)
    const p = add(el, 'p')
    if (plainly) p.textContent = m.text
    else if (!m.canvas) rich(p, m.text)
    add(p, 'time', clock(when))
    if (m.who) {
      const b = add(el, 'button', '', 'answer')
      b.setAttribute('aria-label', `Reply to ${m.who}`)
      icon(b, 'reply')
      b.addEventListener('click', (e) => {
        answer(m)
        focusBox(e)
      })
    }
    return put(el)
  }
  const system = (s) => put(add(document.createElement('div'), 'p', s, 'sys'))
  const answer = (m, given = false) => {
    reply = m && { ...m, given }
    const bar = $('quoted')
    bar.hidden = !m
    bar.replaceChildren()
    if (m) {
      quote(bar, m)
      const x = add(bar, 'button')
      x.setAttribute('aria-label', 'Cancel reply')
      icon(x, 'close')
      x.addEventListener('click', () => {
        answer(null)
        say.focus({ preventScroll: true })
      })
    }
    update()
  }
  const welcome = () => {
    const n = away.told
    away = null
    clearTimeout(visitor)
    return `Welcome back! ${n ? 'The AFK reply went to 1 person.' : "You're no longer AFK."}`
  }
  // Whatever you send ends AFK.
  const send = (m, how) => {
    message(m, how)
    if (away) system(welcome())
  }
  const note = (title, s, buttons = []) => {
    const el = document.createElement('div')
    el.className = 'only'
    const t = add(el, 'b', '', 'title')
    icon(t, 'term')
    t.append(title)
    const n = { el, body: add(el, 'p', s), fail: (why) => { n.body.textContent = why; n.body.className = 'bad' } }
    for (const [label, run] of buttons) {
      const b = add(el, 'button', label)
      b.addEventListener('click', () => {
        b.remove()
        run(n)
        say.focus({ preventScroll: true })
      })
    }
    const foot = add(el, 'small', 'Only you can see this · ')
    add(foot, 'button', 'Dismiss').addEventListener('click', () => {
      el.remove()
      say.focus({ preventScroll: true })
    })
    put(el)
    return n
  }

  const run = {
    calc: (title, [sum], to) => {
      try { ans = Calculator.calc(sum, ans) } catch (e) { return note(title).fail(`Couldn't work that out: ${e.message}.`) }
      send({ text: `${sum} = ${Calculator.format(ans)}` }, { to, plainly: true })
    },
    raffle: (title, [n]) => {
      const count = +(n || 1), pool = [...members]
      if (count > pool.length) return note(title).fail(`The group has only ${pool.length} other members to draw from.`)
      const won = Array.from({ length: count }, (_, i) => `${i + 1}. @${pool.splice(Math.random() * pool.length, 1)[0]}`)
      send({ text: `🎲 *Raffle*\n${lines[Math.floor(Math.random() * lines.length)]}:\n${won.join('\n')}\n_Drawn at random from ${members.length} members._` })
    },
    afk: (title, [reason]) => {
      const since = `Away since ${clock()}`, why = reason ? `: ${reason}` : ''
      const mine = away = { told: 0 }
      note(title, `You're AFK until you send a message. Whoever messages you, or mentions you in a group, gets this reply once:\n💤 AFK${why}\n${since}`,
        [["I'm back", (n) => { n.body.textContent = away === mine ? welcome() : 'You were back already.' }]])
      clearTimeout(visitor)
      visitor = setTimeout(() => {
        const m = { who: 'Andre', text: '@You are the release notes ready?' }
        message(m)
        visitor = setTimeout(() => {
          away.told = 1
          message({ text: `💤 *AFK*${why}\n_${since}_` }, { to: m })
        }, 900)
      }, 2200)
    },
    lockdown: (title, [mode]) => {
      locked = mode ? mode === 'on' : !locked
      const on = locked, n = note(title, on ? 'Locking the group…' : 'Unlocking the group…')
      setTimeout(() => {
        n.body.textContent = on ? 'Only admins can send messages now. /lockdown off lets everyone send again.' : 'Everyone can send messages again.'
        system(`You changed this group's settings to allow ${on ? 'only admins' : 'all members'} to send messages to this group`)
      }, 500)
    },
    snippet: (title, [action, name], to) => {
      const known = snippets.find(([n]) => n.toLowerCase() === (name || '').toLowerCase())
      if (action === 'save') {
        if (!to) return note(title).fail('Reply to a message, then use /snippet save.')
        if (known) return note(title).fail('A snippet with that name already exists.')
        const as = name || `Snippet ${snippets.length + 1}`
        snippets.push([as, to.text])
        return note(title, `Saved as ${as}. Send it with /snippet send ${as}.`)
      }
      if (!name) return note(title).fail('Pick a snippet to send.')
      if (!known) return note(title).fail(`There's no snippet called ${name}.`)
      const h = new Date().getHours(), greeting = `Good ${h < 4 || h >= 18 ? 'evening' : h < 12 ? 'morning' : 'afternoon'}`
      send({ text: known[1].replace('{greeting}', greeting).replace('{first}', to?.who || 'Product') }, { to, plainly: true })
    },
    sticker: (title, [top, bottom], to) => {
      if (to && !to.given) return note(title).fail('Reply to a photo, video, GIF or sticker, or run /sticker without replying to pick one.')
      const file = $('pic')
      file.value = ''
      file.onchange = async () => {
        try { send({ canvas: await sticker(file.files[0], top, bottom), text: 'Sticker' }) } catch { note(title).fail("That picture couldn't be opened.") }
      }
      file.click()
    },
  }
  // A picture fitted in 512x512, with its text as internal/sticker writes it.
  const sticker = async (file, ...texts) => {
    const img = await createImageBitmap(file)
    await document.fonts.load('64px Anton').catch(() => {})
    const c = document.createElement('canvas'), g = c.getContext('2d')
    c.width = c.height = 512
    c.setAttribute('role', 'img')
    c.setAttribute('aria-label', ['Sticker', ...texts.filter(Boolean)].join(', '))
    const k = 512 / Math.max(img.width, img.height), w = img.width * k, h = img.height * k, y0 = (512 - h) / 2
    g.imageSmoothingQuality = 'high'
    g.drawImage(img, (512 - w) / 2, y0, w, h)
    const pad = Math.max(4, Math.min(w, h) / 25), share = texts.every(Boolean) ? 0.4 : 0.8
    Object.assign(g, { textAlign: 'center', textBaseline: 'alphabetic', lineJoin: 'round', fillStyle: '#fff', strokeStyle: '#000' })
    texts.forEach((t, i) => {
      if (!t) return
      let size = 66, out
      do {
        size -= 2
        g.font = `${size}px Anton, Impact, sans-serif`
        out = ['']
        for (const word of t.toUpperCase().split(/\s+/)) {
          const next = `${out.at(-1)} ${word}`.trim()
          if (out.at(-1) && g.measureText(next).width > w - 2 * pad) out.push(word)
          else out[out.length - 1] = next
        }
      } while (size > 16 && (out.length * size * 1.1 > (h - 2 * pad) * share || out.some((l) => g.measureText(l).width > w - 2 * pad)))
      const line = size * 1.1
      g.lineWidth = Math.max(4, size / 5)
      out.forEach((l, n) => {
        const y = (i ? y0 + h - pad - line * (out.length - 1 - n) : y0 + pad + line * (n + 1)) - size * 0.16
        g.strokeText(l, 256, y)
        g.fillText(l, 256, y)
      })
    })
    return c
  }

  const submit = () => {
    const s = say.value.trim()
    if (!s) return
    if (picks()) return pick(Math.max(sel, 0))
    const other = /^\/(\w+)/.exec(s)?.[1].toLowerCase()
    const to = reply
    if (q) {
      problem = problemOf(q)
      problemAt = say.value
      if (problem) {
        dismissed = null
        return update()
      }
    }
    const cmd = q?.cmd, vals = cmd && (q.vals || []).map((v) => v?.text)
    say.value = ''
    answer(null)
    if (cmd) run[cmd.name](s, vals, to)
    else if (others.includes(other)) note(s, `/${other} is in the app, but this page can't play it.`)
    else send({ text: s }, { to: to?.given ? null : to, plainly: true })
  }

  say.addEventListener('keydown', (e) => {
    if (e.isComposing) return
    const n = shown() ? q.rows.length : 0
    if (n && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      sel = e.key === 'ArrowDown' ? (sel + 1) % n : (Math.max(sel, 0) - 1 + n) % n
      moved = true
      light()
    } else if (n && e.key === 'Tab' && !e.shiftKey) pick(Math.max(sel, 0))
    else if (e.key === 'Enter' && !e.shiftKey) submit()
    else return
    e.preventDefault()
  })
  $('demo').addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !shown()) return
    e.stopPropagation()
    dismissed = say.value
    if (sheet.contains(document.activeElement)) say.focus({ preventScroll: true })
    update()
  })
  say.addEventListener('input', () => {
    dismissed = null
    update()
  })
  for (const ev of ['keyup', 'click']) {
    say.addEventListener(ev, (e) => { if (!/^(ArrowUp|ArrowDown|Tab|Enter|Escape|Shift)$/.test(e.key)) update() })
  }
  sheet.addEventListener('mousedown', (e) => e.preventDefault()) // the caret stays in the box
  $('box').addEventListener('submit', (e) => {
    e.preventDefault()
    submit()
    focusBox()
  })
  $('copy').addEventListener('click', async (e) => {
    const label = $('copy').lastElementChild
    try {
      await navigator.clipboard.writeText(Calculator.format(q.value).replaceAll('\u202f', ''))
      label.textContent = 'Copied'
    } catch { label.textContent = "Couldn't copy" }
    setTimeout(() => { label.textContent = 'Copy answer' }, 1500)
  })

  // The list beside it types them.
  const bill = { who: 'Dewi', text: 'Fried rice 25,000, iced tea 8K, parking 5,000' }
  for (const code of document.querySelectorAll('.cmds code')) {
    const b = document.createElement('button')
    b.type = 'button'
    b.textContent = code.textContent
    code.replaceChildren(b)
    b.addEventListener('click', () => {
      dismissed = null
      if (/calc|snippet/.test(b.textContent)) answer(bill, true)
      else if (reply?.given) answer(null)
      set(b.textContent + ' ')
      $('demo').scrollIntoView({ block: 'nearest' })
      focusBox()
    })
  }

  drawKeys()
  $('calc-still').hidden = true
  $('demo').hidden = $('slash-help').hidden = false
  message(bill, { when: -24e4 })
  message({ who: 'Bima', text: "Let's split it three ways" }, { when: -18e4 })
  answer(bill, true)
  set('/calc ceil((25000 + 8000 + 5000) ÷ 3)')
}
