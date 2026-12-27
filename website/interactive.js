'use strict'
// Interactive messages as the app checks and shows them: a port of
// internal/model/interactive.go and those beside it (interactivereach.go,
// interactiveform.go, interactivepay.go), in their words. Kinds and types are
// numbered as there.
const Interactive = (() => {
  const types = ['Buttons', 'List', 'Carousel', 'Offer', 'Ask location', 'Template', 'Form', 'Payment']
  const [BUTTONS, LIST, CAROUSEL, OFFER, , , FORM, PAYMENT] = types.keys()
  const offered = [BUTTONS, LIST, CAROUSEL, OFFER, FORM, PAYMENT] // the others are in flows saved before
  const kinds = ['Quick reply', 'Link', 'Copy code', 'Call', 'List', 'Location', 'Other']
  const [REPLY, URL_, COPY, CALL, SELECT, PLACE, NATIVE] = kinds.keys()
  const headers = ['None', 'Text', 'Image', 'Video', 'Document', 'Location']
  const [H_NONE, H_TEXT, H_IMAGE, H_VIDEO, H_DOC, H_PLACE] = headers.keys()
  const native = ['quick_reply', 'cta_url', 'cta_copy', 'cta_call', 'single_select', 'send_location']
  const max = { buttons: 10, header: 60, body: 1024, footer: 60, label: 25, sections: 10, rows: 10, rowTitle: 24, rowDesc: 72, cards: 10, cardButtons: 2, cardBody: 160, cta: 3, steps: 3, options: 100, pills: 14, follow: 3, fields: 5, fieldText: 128 }

  // Go's strings.TrimSpace.
  const space = '[\\t-\\r \\x85\\xa0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000]+'
  const ends = new RegExp(`^${space}|${space}$`, 'g')
  const trim = (s) => s.replace(ends, '')
  const long = (s, n) => [...s].length > n
  const base = (path) => path.slice(Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\')) + 1)

  // Go's strconv.ParseFloat, but for hexadecimals.
  const number = (s) => /^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i.test(s = trim(s).replace(/(?<=\d)_(?=\d)/g, '')) ? Number(s) : NaN
  const coords = (h) => Math.abs(number(h.lat)) <= 90 && Math.abs(number(h.lng)) <= 180
  const media = (h) => h.kind === H_IMAGE || h.kind === H_VIDEO || h.kind === H_DOC

  // A native flow's parameters: the object, or null when they aren't one.
  const params = (s) => {
    let v
    try { v = JSON.parse(s) } catch { return null }
    return v === null ? {} : typeof v === 'object' && !Array.isArray(v) ? v : null
  }
  const param = (s, name) => {
    let out = ''
    for (const [k, v] of Object.entries(params(s) || {})) if (k.toLowerCase() === name && typeof v === 'string') out = v
    return out
  }

  const nameOf = (b) => b.kind === NATIVE ? trim(b.flow) : native[b.kind]
  // A button written out by name shows as the kind that flow has of its own.
  const typed = (b) => {
    const k = b.kind === NATIVE ? native.indexOf(nameOf(b)) : -1
    if (k < 0) return b
    return k === COPY ? { ...b, kind: k, label: param(b.params, 'display_text'), code: param(b.params, 'copy_code') } : { ...b, kind: k }
  }
  const webLink = (s) => /^https?:\/\//.test(trim(s))
  const phoneLike = (s) => /^\d{7,15}$/.test(trim(s).replace(/[ ()-]/g, '').replace(/^\+/, ''))

  // What is wrong with a message: {field, text, hard}, the ones that keep
  // it from being sent first. In a flow its {values} are still to be filled
  // in, unless it's being sent.
  const problems = (d, sent = false) => {
    const hard = [], soft = []
    const no = (field, text) => hard.push({ field, text, hard: true })
    const hint = (field, text) => soft.push({ field, text, hard: false })

    const buttons = (prefix, list, ids) => {
      let lists = 0
      list.forEach((b, i) => {
        const f = prefix + i
        if (b.kind === NATIVE || b.kind === PLACE && !trim(b.label)) {
          // Its text, if any, is in its parameters, or the app's own.
        } else if (!trim(b.label)) no(f, 'Give the button its text.')
        else if (long(b.label, max.label)) hint(f, "The button's text is long; WhatsApp may cut it.")
        if (b.kind === REPLY) {
          const id = trim(b.id)
          if (!id) no(f, 'Give the quick reply an ID.')
          else if (ids.has(id)) no(f, `Two buttons have the ID ${id}.`)
          ids.add(id)
        } else if (b.kind === URL_) {
          if (!webLink(b.url)) no(f, 'Give the link, starting with https://.')
        } else if (b.kind === COPY) {
          if (!trim(b.code)) no(f, 'Give the code to copy.')
        } else if (b.kind === CALL) {
          if (!phoneLike(b.phone)) no(f, 'Give the number with its country code, like +62812…')
        } else if (b.kind === NATIVE) {
          if (!trim(b.flow)) no(f, "Give the button's native flow name.")
          else if (!params(trim(b.params) || '{}')) no(f, "The parameters aren't a JSON object.")
        } else if (b.kind === SELECT) {
          lists++
          let rows = 0
          if (b.sections.length > max.sections) no(f, 'A list can have up to 10 sections.')
          for (const s of b.sections) {
            if (b.sections.length > 1 && !trim(s.title)) no(f, 'Give each section a title when there are several.')
            for (const r of s.rows) {
              rows++
              const id = trim(r.id)
              if (!trim(r.title)) no(f, 'Give each row a title.')
              else if (!id) no(f, 'Give each row an ID.')
              else if (ids.has(id)) no(f, `Two choices have the ID ${id}.`)
              ids.add(id)
              if (long(r.title, max.rowTitle) || long(r.desc, max.rowDesc)) hint(f, "A row's title or description is long; WhatsApp may cut it.")
            }
          }
          if (!rows) no(f, 'Add at least one row to the list.')
          else if (rows > max.rows) no(f, 'A list can have up to 10 rows in all.')
        }
      })
      return lists
    }

    const done = () => hard.concat(soft)
    if (!offered.includes(d.type)) {
      no('type', `“${types[d.type] || 'Message'}” messages aren't made any more. Choose another type.`)
      return done()
    }
    if (!trim(d.body)) no('body', d.type === CAROUSEL ? 'Write the text over the cards.' : "Write the message's text.")
    else if (long(d.body, max.body)) hint('body', 'The text is longer than 1024 characters.')

    if (d.type === CAROUSEL) {
      if (d.cards.length < 2) no('cards', 'A carousel needs at least 2 cards.')
      else if (d.cards.length > max.cards) no('cards', 'A carousel can have up to 10 cards.')
      const ids = new Set()
      d.cards.forEach((c, i) => {
        const f = `card:${i}`, n = `Card ${i + 1}: `
        if (c.header.kind !== H_IMAGE && c.header.kind !== H_VIDEO) no(f, `${n}a card is headed by an image or a video.`)
        else if (!c.header.file) no(f, `${n}choose its ${headers[c.header.kind].toLowerCase()}.`)
        if (long(c.body, max.cardBody)) hint(f, `${n}its text is longer than 160 characters; WhatsApp may cut it.`)
        if (long(c.footer, max.footer)) hint(f, `${n}its footer is longer than 60 characters.`)
        if (!c.buttons.length) no(f, `${n}add a button.`)
        else if (c.buttons.length > max.cardButtons) no(f, `${n}a card can have up to 2 buttons.`)
        for (const b of c.buttons) if (b.kind >= SELECT) no(f, `${n}a card has quick replies, links, calls and codes only.`)
        buttons(`${f}:button:`, c.buttons, ids)
        const same = (a, b) => a.length === b.length && a.every((x, j) => x.kind === b[j].kind)
        if (i && !same(c.buttons, d.cards[0].buttons)) hint(f, `${n}its buttons differ from card 1's. WhatsApp's own carousels keep them the same.`)
      })
      return done()
    }

    const h = d.header
    if (h.kind === H_TEXT) {
      if (!trim(h.title)) no('header', "Write the header's text, or choose no header.")
      else if (long(h.title, max.header)) hint('header', 'The header is longer than 60 characters.')
    } else if (media(h)) {
      if (!h.file) no('header', "Choose the header's file.")
    } else if (h.kind === H_PLACE && !coords(h)) no('header', "Give the place's latitude and longitude, like -6.2 and 106.8.")
    if ([LIST, FORM, PAYMENT].includes(d.type) && h.kind > H_TEXT) no('header', 'This type can only have a text header.')
    if (long(d.footer, max.footer)) hint('footer', 'The footer is longer than 60 characters.')
    if (d.type === LIST) {
      buttons('button:', [{ ...d.list, kind: SELECT }], new Set())
      return done()
    }
    if (d.type === FORM || d.type === PAYMENT) {
      if (d.type === FORM) formProblems(d.form, no, hint, !sent)
      else payProblems(d.payment, no, hint, !sent)
      return done()
    }
    if (d.type === OFFER) {
      const o = d.offer, code = trim(o.code), url = trim(o.url)
      if (media(h)) no('header', 'An offer can only have a text header.')
      if (!trim(o.text)) no('offer', "Write the offer's title.")
      if (!code && !url) no('offer', 'Give the offer a code to copy or a link to open.')
      else if (!code && !webLink(url)) no('offer', 'Give the link, starting with https://.')
      else if (code && url) hint('offer', 'The link is ignored: with a code, the offer copies it.')
    } else if (!d.buttons.length) no('buttons', 'Add at least one button.')
    if (d.buttons.length > max.buttons) no('buttons', 'A message can have up to 10 buttons.')
    if (buttons('button:', d.buttons, new Set()) > 1) no('buttons', 'A message can have one list.')
    return done()
  }

  // The ways to answer a message: {id, label, row, place, form}, form being
  // what a form asks. One without an ID gets one, in d too.
  const answers = (d) => {
    const buttons = (list) => list.flatMap((b) => [b, ...b.sections.flatMap((s) => [s, ...s.rows])])
    const texts = [d.body, d.footer, d.header.title, d.header.lat, d.header.lng, d.offer.text, d.offer.code, d.offer.url]
    for (const c of d.cards) texts.push(c.body, c.footer, c.header.title, c.header.lat, c.header.lng)
    for (const o of buttons([...d.buttons, d.list, ...d.cards.flatMap((c) => c.buttons)])) texts.push(...['label', 'id', 'url', 'code', 'phone', 'params', 'title', 'desc'].map((k) => o[k] || ''))
    let n = 0
    for (const t of texts) {
      const made = /^wz(\+?\d+)$/.test(t) ? Number(t.slice(2)) : 0
      if (made <= 1e6) n = Math.max(n, made)
    }
    const id = (o) => trim(o.id) ? o.id : o.id = `wz${++n}`
    const out = []
    const add = (list) => {
      for (const b of list) {
        if (b.kind === REPLY) out.push({ id: id(b), label: trim(b.label), row: false, place: false })
        else if (b.kind === SELECT) for (const s of b.sections) for (const r of s.rows) out.push({ id: id(r), label: trim(r.title), row: true, place: false })
        else if (b.kind === PLACE) out.push({ id: '', label: trim(b.label) || 'Send location', row: false, place: true })
      }
    }
    if (d.type === FORM) return d.form.steps.length ? [{ id: '', label: 'Answered', row: false, place: false, form: questions(d.form) }] : []
    if (d.type !== BUTTONS && d.type !== LIST && d.type !== CAROUSEL && d.type !== OFFER) return []
    if (d.type === LIST) { d.list.kind = SELECT; add([d.list]) }
    else if (d.type === CAROUSEL) for (const c of d.cards) add(c.buttons)
    else add(d.buttons)
    return out
  }

  // The native flows WhatsApp Web knows, besides those with a kind of their
  // own. first: only as a message's first button; phone: it says to open it.
  const flows = [
    ['cta_catalog', 'View catalog', '', 'a business with a catalog'],
    ['catalog_message', 'View catalog', '', 'a business with a catalog'],
    ['galaxy_message', 'Open form', '', 'a WhatsApp Flow published by a business'],
    ['form_message', 'Open form', '', 'the questions of a form, which the Form type sends'],
    ['review_and_pay', 'Review and pay', 'first', 'an order in its parameters'],
    ['payment_info', 'Payment info', 'first', 'payments turned on for the account'],
    ['review_order', 'Order status', 'first', "an order's status in its parameters"],
    ['order_status', 'Order status', '', "an order's status in its parameters"],
    ['payment_status', 'Payment status', 'first', 'payments turned on for the account'],
    ['payment_method', 'Payment method', 'first', 'payments turned on for the account'],
    ['payment_reminder', 'Payment reminder', '', 'payments turned on for the account'],
    ['payment_request', 'Payment request', '', 'payments turned on for the account'],
    ['offer_payment_account', 'Pix key', 'first', 'a Pix key in its parameters (Brazil)'],
    ['br_payment_state', 'Payment', 'first', 'payments in Brazil'],
    ['booking_confirmation', 'Booking', '', 'a booking in its parameters'],
    ['booking_status', 'Booking', 'first', 'a booking in its parameters'],
    ['open_webview', 'Open', 'first', 'a web page WhatsApp allows'],
    ['message_with_link_status', 'Open', 'first', "a link's status in its parameters"],
    ['call_permission_request', 'Allow calls', 'first', 'a business that may call'],
    ['api_signup', 'Sign up', '', 'a signup in its parameters'],
    ['inapp_signup', 'Sign up', '', 'a signup in its parameters'],
    ['cta_app', 'Open app', '', 'an app in its parameters'],
    ['address_message', 'Send address', 'phone', 'a business in a country with addresses (India, Singapore)'],
    ['cta_reminder', 'Set reminder', 'phone', ''],
    ['cta_cancel_reminder', 'Cancel reminder', 'phone', ''],
  ].map(([name, label, only, needs]) => ({ name, label, only, needs }))
  const flowOf = (name) => flows.find((f) => f.name === name)
  const flowLabel = (name, p) => trim(param(p, 'display_text')) || trim(param(p, 'flow_cta')) ||
    (flowOf(name = trim(name)) ? flowOf(name).label : name.replaceAll('_', ' ') || 'Button')

  // Which apps show something, and why some don't.
  const apps = ['Web & Windows', 'Android', 'Android Business', 'iPhone', 'Mac']
  const [WEB, ANDROID, BUSINESS, IPHONE, MAC] = apps.keys(), every = [...apps.keys()]
  const [SHOWS, UNSURE, PARTLY, HIDDEN] = [0, 1, 2, 3]
  const reach = () => ({ apps: [0, 0, 0, 0, 0], notes: [] })
  const limit = (r, show, why, ...on) => {
    for (const a of on) r.apps[a] = Math.max(r.apps[a], show)
    if (why && !r.notes.includes(why)) r.notes.push(why)
  }

  const typeReach = (type) => {
    const r = reach()
    if (type === CAROUSEL) limit(r, HIDDEN, "WhatsApp for Mac shows “This message can't be displayed here” instead of a carousel.", MAC)
    if (type === FORM) {
      limit(r, UNSURE, 'Forms showed on Android and WhatsApp Web. Nobody has checked the other apps.', BUSINESS, IPHONE, MAC)
      limit(r, SHOWS, 'On WhatsApp Web, your own copy of a form has no button. The people you send it to see one.')
    }
    return r
  }

  // Forms and payments: a port of interactiveform.go and interactivepay.go.
  const payKinds = ['Order', 'Pay button', 'Pix key', 'Order update', 'Reminder']
  const [ORDER, REQUEST, PIX, UPDATE, REMIND] = payKinds.keys()
  const wayKinds = ['Link', 'Account', 'Pix key', 'Pix code', 'Boleto']
  const [W_LINK, W_ACCOUNT, W_PIX, W_CODE, W_BOLETO] = wayKinds.keys()
  const accounts = [['bank_account', 'Bank'], ['digital_wallet', 'Wallet'], ['mobile_money', 'Mobile money'], ['qr_code', 'QR code']]
  const numbers = [['account_number', 'Account number'], ['phone_number', 'Phone number'], ['email', 'Email'], ['iban', 'IBAN'], ['clabe', 'CLABE'], ['cbu', 'CBU'], ['cvu', 'CVU'], ['cci', 'CCI'], ['qris', 'QRIS']]
  const statuses = [['pending', 'Pending'], ['confirmed', 'Confirmed'], ['processing', 'Processing'], ['preparing_to_ship', 'Preparing to ship'], ['partially_shipped', 'Partially shipped'], ['shipped', 'Shipped'],
    ['out_for_delivery', 'Out for delivery'], ['delivered', 'Delivered'], ['completed', 'Completed'], ['delayed', 'Delayed'], ['payment_requested', 'Payment requested'], ['canceled', 'Canceled'], ['failed', 'Failed'], ['refunded', 'Refunded']]
  const paids = [['', 'Say nothing'], ['pending', 'Not yet'], ['captured', 'Paid'], ['failed', 'Failed']]
  const wordOf = (all, name) => all.find((n) => n[0] === name)?.[1] ?? trim(name).replaceAll('_', ' ').replace(/^./u, (c) => c.toUpperCase())

  const stepKinds = ['Choice', 'Pills', 'Text']
  const [CHOICE, PILLS, WRITE] = stepKinds.keys()
  // A flow's own values: an answer with one's name would be lost.
  const flowNames = 'name first text args match sender mention chat me quote time date day greeting button button_id emoji turn lat lng place map arg1 arg2 arg3 arg4 arg5 arg6 arg7 arg8 arg9'.split(' ')
  const answerName = (s) => s.toLowerCase().replace(/['’]/g, '').replace(/[^\p{L}\p{Nd}\p{M}]+/gu, '_').replace(/^_+|_+$/g, '')
  const shortName = (s) => {
    const rs = [...s]
    if (rs.length <= 28) return s
    s = rs.slice(0, 28).join('')
    const i = s.lastIndexOf('_')
    return (i > 0 && rs[28] !== '_' ? s.slice(0, i) : s).replace(/_+$/, '')
  }
  const unused = (used, name) => {
    let id = name
    for (let n = 2; used.has(id); n++) id = `${name}_${n}`
    used.add(id)
    return id
  }
  const asksMore = (s) => s.kind === PILLS && !s.multiple
  // nameForm gives each answer without a name one made from its question.
  const nameForm = (f) => {
    const used = new Set(['response', '__proto__']), unnamed = []
    const name = (o, ...from) => {
      if (o.id = answerName(o.id)) used.add(o.id)
      else unnamed.push([o, from])
    }
    for (const s of f.steps) {
      if (s.kind === WRITE) { for (const l of s.fields) name(l, l.label); continue }
      name(s, s.label)
      if (asksMore(s)) for (const o of s.options) for (const q of o.follow) name(q, q.label, o.title)
    }
    for (const [o, from] of unnamed) {
      const made = shortName(from.map(answerName).find(Boolean) || 'answer')
      o.id = unused(used, flowNames.includes(made) ? `form_${made}` : made)
    }
    return f
  }
  // A question's options with the IDs its answers have.
  const rowsOf = (s) => {
    const used = new Set(['__proto__'])
    return s.options.map((o, i) => ({ id: unused(used, answerName(o.title) || `option_${i + 1}`), title: trim(o.title) }))
  }
  const questions = (f) => nameForm(f).steps.flatMap((s) => s.kind === WRITE ? s.fields.map((l) => ({ id: l.id, label: trim(l.label), options: [] }))
    : [s, ...asksMore(s) ? s.options.flatMap((o) => o.follow) : []].map((q) => ({ id: q.id, label: trim(q.label), options: rowsOf(q) })))
  // An answer in the question's words, and all of them.
  const says = (q, answer = []) => answer.map((a) => trim(q.options.find((o) => o.id === a)?.title ?? a)).filter(Boolean).join(', ')
  const formText = (asked, answers) => asked.map((q) => [q, says(q, answers[q.id])]).filter(([, s]) => s).map(([q, s]) => `*${q.label || wordOf([], q.id)}*\n${s}`).join('\n')

  const formProblems = (f, no, hint, vars) => {
    if (!trim(f.button)) no('form', 'Write the text of the button that opens the form.')
    else if (long(f.button, max.label)) hint('form', "The button's text is long; WhatsApp may cut it.")
    if (!f.steps.length) no('form', 'Add a question.')
    else if (f.steps.length > max.steps) no('form', 'A form can have up to 3 steps.')
    const ids = new Set()
    const name = (at, n, id) => {
      if (!(id = answerName(id))) return
      if (id === 'response') no(at, `${n}the answer can't be called response: phones use that name themselves.`)
      else if (vars && flowNames.includes(id)) no(at, `${n}the answer can't be called ${id}: the flow has a {${id}} already.`)
      else if (ids.has(id)) no(at, `${n}another answer is called ${id} too.`)
      ids.add(id)
    }
    const options = (s, at, n, most) => {
      if (!s.options.length) no(at, `${n}add an option.`)
      else if (s.options.length > most) no(at, `${n}it can have up to ${most} options.`)
      for (const o of s.options) if (!trim(o.title)) no(at, `${n}write every option.`)
      if (!s.multiple && s.options.filter((o) => o.default).length > 1) no(at, `${n}only one option can be chosen from the start, unless several answers may be.`)
    }
    f.steps.forEach((s, i) => {
      const at = `step:${i}`, n = `Step ${i + 1}: `
      if (long(s.button, max.label)) hint(at, `${n}its button's text is long; WhatsApp may cut it.`)
      if (!trim(s.label)) no(at, n + (s.kind === WRITE ? 'write its title.' : 'write the question.'))
      if (s.kind === WRITE) {
        if (!s.fields.length) no(at, `${n}add a field.`)
        else if (s.fields.length > max.fields) no(at, `${n}a step can ask for up to 5 texts.`)
        for (const l of s.fields) {
          if (!trim(l.label)) no(at, `${n}name every field.`)
          if (long(trim(l.default), max.fieldText)) no(at, `${n}a field takes up to 128 characters.`)
          name(at, n, l.id)
        }
        return
      }
      name(at, n, s.id)
      options(s, at, n, s.kind === PILLS ? max.pills : max.options)
      if (asksMore(s)) for (const o of s.options) {
        if (o.follow.length > max.follow) no(at, `${n}a pill can ask up to 3 more questions.`)
        for (const q of o.follow) {
          const qn = `${n}“${trim(o.title) || 'A pill'}”: `
          name(at, qn, q.id)
          options(q, at, qn, max.options)
        }
      }
    })
  }

  // Amounts are in hundredths, NaN for what isn't one.
  const maxAmount = 2 ** 53
  const parseAmount = (s) => {
    s = trim(s.replace(/[\u00a0\u202f]/g, ' '))
    const i = s.search(/\d/)
    if (i < 0) return NaN
    let letters = false
    for (const r of s.slice(0, i)) {
      letters ||= /\p{L}/u.test(r)
      if (!/[\p{L}\p{Sc} ]/u.test(r) && (r !== '.' || !letters)) return NaN
    }
    s = s.slice(i).replace(/,-$/, '').replace(/\.-$/, '')
    let whole = s, cents = ''
    const at = Math.max(s.lastIndexOf('.'), s.lastIndexOf(','))
    if (at >= 0 && s.length - at - 1 !== 3) {
      if (s.slice(0, at).includes(s[at])) return NaN
      whole = s.slice(0, at)
      cents = s.slice(at + 1)
      if (cents.length !== 1 && cents.length !== 2) return NaN
    }
    if (/[., ]/.test(whole)) {
      if (!/^[1-9]\d{0,2}([., ]\d{3})+$/.test(whole) || whole.includes('.') && whole.includes(',')) return NaN
      whole = whole.replace(/[., ]/g, '')
    }
    const n = whole + cents.padEnd(2, '0')
    return /^\d+$/.test(n) && Number(n) < maxAmount ? Number(n) : NaN
  }
  const formatAmount = (n, currency) => {
    const mark = { '': '', BRL: 'R$', USD: '$', MXN: '$', ARS: '$', EUR: '€', GBP: '£', INR: '₹', IDR: 'Rp' }[currency] ?? `${currency} `
    const c = n % 100
    return mark + String(Math.floor(n / 100)).replace(/\B(?=(\d{3})+$)/g, ',') + (c || !['IDR', 'JPY', 'KRW', 'VND', 'CLP', 'COP', 'PYG'].includes(currency) ? `.${String(c).padStart(2, '0')}` : '')
  }
  const brazilian = (m) => m.kind >= W_PIX
  const waysOf = (p) => p.kind !== ORDER ? p.methods.slice(0, 1) : p.methods
  const wayOf = (p) => ({ kind: W_LINK, url: '', code: '', key: '', name: '', account: '', number: '', numberkind: '', bank: '', ...p.methods[0], ...p.kind === PIX && { kind: W_PIX } })
  const money = (p) => trim(p.currency).toUpperCase() || (waysOf(p).some(brazilian) ? 'BRL' : '')
  // A payment worked out: {items, total, none, error}, as far as it goes.
  const sumOf = (p) => {
    const s = { items: [], total: 0, none: false, error: '' }
    const amount = (what, text) => {
      const n = parseAmount(text)
      if (Number.isNaN(n)) s.error = `Write ${what} as an amount, like 49.90.`
      return n || 0
    }
    if (p.kind !== ORDER || !p.items.length) {
      if (trim(p.total)) s.total = amount('the total', p.total)
      else if (p.kind === REQUEST) s.none = true
      else s.error = 'Add an item, or write the total.'
      return s
    }
    let all = 0
    for (const [i, it] of p.items.entries()) {
      const n = i + 1, count = trim(it.count)
      if (!trim(it.name)) return { ...s, error: `Name item ${n}.` }
      const l = { name: trim(it.name), price: amount(`item ${n}'s price`, it.price), count: count ? Number(count) : 1 }
      if (s.error) return s
      if (count && (!/^\+?\d+$/.test(count) || BigInt(count.replace('+', '')) >= 2n ** 63n) || l.count < 1) return { ...s, error: `Write how many of item ${n} as a whole number.` }
      if (l.price && l.count >= Math.floor((maxAmount - all) / l.price)) return { ...s, error: 'The order adds up to too much.' }
      s.items.push(l)
      all += l.price * l.count
    }
    for (const [what, text, by] of [['the tax', p.tax, 1], ['the shipping', p.shipping, 1], ['the discount', p.discount, -1]]) {
      if (trim(text)) all += by * amount(what, text)
      if (s.error) return s
    }
    s.total = all
    s.error = all < 0 ? 'The discount is larger than the order.' : all >= maxAmount ? 'The order adds up to too much.' : ''
    return s
  }
  const pixKey = (s) => {
    s = trim(s)
    const digits = s.replace(/[ \-./()]/g, ''), whole = /^\+?\d+$/.test(digits)
    if (/^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i.test(s)) return [s, 'EVP']
    if (s.includes('@')) return [s, 'EMAIL']
    if (whole && digits[0] === '+' && phoneLike(digits)) return [digits, 'PHONE']
    if (whole && digits.length === 11) return [digits, 'CPF']
    return whole && digits.length === 14 ? [digits, 'CNPJ'] : [s, '']
  }
  // The code a bank's app takes, "" for one that can't be made. total is
  // under 0 for none.
  const pixCode = (name, key, total) => {
    const owner = trim(name.normalize('NFD').replace(/[^ -~]/g, '').slice(0, 25))
    if (!(key = trim(key)) || !owner) return ''
    let over = false
    const size = (s) => new TextEncoder().encode(s).length
    const field = (id, v) => { over ||= size(v) > 99; return id + String(size(v)).padStart(2, '0') + v }
    const v = total < 0 ? '' : formatAmount(total, '').replaceAll(',', '')
    const code = `000201${field('26', field('00', 'br.gov.bcb.pix') + field('01', key))}520400005303986${v && field('54', v)}5802BR${field('59', owner)}6001*${field('62', field('05', '***'))}6304`
    if (over || v.length > 13) return ''
    let crc = 0xffff
    for (const c of new TextEncoder().encode(code)) {
      crc ^= c << 8
      for (let i = 0; i < 8; i++) crc = (crc & 0x8000 ? crc << 1 ^ 0x1021 : crc << 1) & 0xffff
    }
    return code + crc.toString(16).toUpperCase().padStart(4, '0')
  }

  const payProblems = (p, no, hint, vars) => {
    const bad = (s) => no('payment', s)
    const open = (s) => vars && /\{[\p{L}\p{M}\p{Nd}_]+\}/u.test(s), link = (s) => webLink(s) || open(s)
    if (p.kind === REQUEST || p.kind === REMIND) {
      if (!trim(p.button)) bad("Write the button's text.")
      else if (long(p.button, max.label)) hint('payment', "The button's text is long; WhatsApp may cut it.")
    }
    const ref = trim(p.ref)
    if ((p.kind === ORDER || p.kind === UPDATE) && ref && !/^[\w.-]+$/.test(ref) && !open(ref)) bad("An order's ID has letters, digits, _, - and . only.")
    if (p.kind === UPDATE) {
      if (!ref) bad("Write the ID of the order it's about.")
      if (!trim(p.status)) bad('Choose how the order is doing.')
      return
    }
    if (p.kind === REMIND) {
      if (!link(p.url)) bad("Give the page's link, starting with https://.")
      return
    }
    const ways = p.kind === PIX ? [wayOf(p)] : waysOf(p)
    if (!ways.length) bad('Add a way to pay.')
    for (const m of ways) {
      if (m.kind === W_LINK) { if (!link(m.url)) bad('Give the link to pay at, starting with https://.') }
      else if (m.kind === W_ACCOUNT) {
        if (!trim(m.number)) bad("Write the account's number.")
        if (!trim(m.name)) bad('Write whose account it is.')
        if (!trim(m.bank)) bad("Write which bank or wallet it's at.")
      } else if (m.kind === W_BOLETO) { if (!trim(m.code)) bad("Write the boleto's number.") }
      else {
        if (m.kind === W_CODE && !trim(m.code)) bad('Paste the Pix code.')
        if (!trim(m.name)) bad('Write whose Pix key it is.')
        if (!trim(m.key)) bad('Write the Pix key.')
        else if (!pixKey(m.key)[1] && !open(m.key)) bad("That isn't a Pix key: it's an email, a CPF, a CNPJ, a random key, or a phone number starting with +55.")
      }
    }
    if (p.kind === PIX) return
    if (ways.some((m) => m.kind === W_ACCOUNT) && ways.some(brazilian)) bad('WhatsApp shows an account beside links and other accounts only.')
    // A {value} in an amount counts as one: what it'll be isn't known.
    const amounts = [p.total, p.tax, p.shipping, p.discount, ...p.items.flatMap((i) => [i.price, i.count])], one = (s) => open(s) ? '1' : s
    const s = sumOf(!amounts.some(open) ? p : { ...p, total: one(p.total), tax: one(p.tax), shipping: one(p.shipping),
      discount: Number.isNaN(parseAmount(one(p.discount))) ? p.discount : '', items: p.items.map((i) => ({ name: i.name, price: one(i.price), count: one(i.count) })) })
    if (s.error) return bad(s.error)
    const cur = money(p)
    if (!s.none) {
      if (!cur) bad('Write the currency, like USD or IDR.')
      else if (!/^[A-Z]{3}$/.test(cur) && !open(cur)) bad('A currency is three letters, like USD or IDR.')
      else if (cur !== 'BRL' && ways.some(brazilian) && !open(cur)) bad('Pix and boletos take the currency BRL only.')
    }
    const m = wayOf(p), [key, kind] = pixKey(m.key)
    if (p.kind === REQUEST && m.kind === W_PIX && !vars && kind && trim(m.name) && !pixCode(m.name, key, s.none ? -1 : s.total)) bad("The Pix key's name or total doesn't fit in a Pix code.")
  }
  const payReach = (p) => {
    const kind = p.kind, status = wordOf(statuses, p.status ?? '')
    const r = reach(), unchecked = 'Nobody has checked the other apps.'
    if (kind === REQUEST) {
      limit(r, PARTLY, 'Android shows only the text, without the button, until WhatsApp turns payment requests on for the person who gets it. Put the link or number in the text too, or use a Link or Copy code button, which everyone sees.', ANDROID)
      limit(r, UNSURE, unchecked, WEB, BUSINESS, IPHONE, MAC)
      return r
    }
    if (kind === PIX) limit(r, SHOWS, "Android shows the Pix key without the message's text.")
    if (kind === PIX || kind === ORDER) limit(r, SHOWS, "WhatsApp may refuse it from an account that can't use payments; it then says it wasn't sent. Buttons with a link or a code always go.")
    if (kind === UPDATE) {
      limit(r, SHOWS, "It shows as a reply to the order with the same ID in this chat. Say in the text too that it was paid: WhatsApp Web doesn't mark the order.")
      if (['confirmed', 'out_for_delivery', 'delayed', 'failed', 'refunded'].includes(p.status)) {
        limit(r, HIDDEN, `Android doesn't show an update that says ${status}, nor its text. Choose another status, or send it as a plain message.`, ANDROID)
        limit(r, UNSURE, 'Nobody has checked this status on the other apps.', WEB, BUSINESS, IPHONE, MAC)
        return r
      }
      if (['shipped', 'delivered', 'completed'].includes(p.status)) limit(r, SHOWS, `Android marks the order as paid when an update says ${status}, even one that says nothing of its payment.`)
    }
    if (kind === REMIND) limit(r, SHOWS, 'Most people see only the text and the button. Write the amount and the date in the text too.')
    limit(r, UNSURE, `This kind showed on Android and WhatsApp Web. ${unchecked}`, BUSINESS, IPHONE, MAC)
    return r
  }
  // m with the card and the button a payment shows.
  const payPreview = (p, m) => {
    const put = (kind, label, value) => { m.buttons = [{ kind, label, value, sections: null }] }
    if (p.kind === UPDATE) {
      if (p.status) m.text = trim(`Status: ${wordOf(statuses, p.status).toLowerCase()}\n${m.text}`)
    } else if (p.kind === REMIND) put(URL_, trim(p.button) || 'Pay now', trim(p.url))
    else if (p.kind === REQUEST) {
      const w = wayOf(p), s = sumOf(p)
      put(w.kind === W_LINK ? URL_ : COPY, trim(p.button) || 'Pay', w.kind === W_LINK ? trim(w.url) : w.kind === W_ACCOUNT ? trim(w.number)
        : w.kind === W_PIX ? s.error ? '' : pixCode(w.name, pixKey(w.key)[0], s.none ? -1 : s.total) : trim(w.code))
    } else if (p.kind === PIX) {
      const w = wayOf(p), [key, kind] = pixKey(w.key), what = { EMAIL: 'Email', PHONE: 'Phone', EVP: 'Random key' }[kind] || kind
      m.pay = { ref: '', title: trim(w.name), detail: what ? `${what}: ${key}` : key, total: '', pix: true }
      put(COPY, 'Copy Pix key', key)
    } else {
      const s = sumOf(p), n = s.items.reduce((n, l) => n + l.count, 0)
      m.pay = { ref: trim(p.ref), title: s.items.map((l) => l.name).join(', '), detail: !s.items.length ? '' : n === 1 ? '1 item' : `${n} items`, total: formatAmount(Math.max(0, s.total), money(p)), pix: false }
      put(NATIVE, 'View order', 'review_and_pay')
    }
    return m
  }

  const flowReach = (name) => {
    const r = reach(), f = flowOf(name)
    if (!name) return r
    if (name === 'menu_options' || name === 'a2ui_reply_action') limit(r, HIDDEN, `No app has a button for ${name}.`, ...every)
    else if (!f || f.only === 'phone') {
      limit(r, PARTLY, f ? `WhatsApp Web says to open the phone for ${name}.` : `WhatsApp Web doesn't know ${name}: it says to open the phone. Phones may show nothing.`, WEB)
      limit(r, UNSURE, '', ANDROID, BUSINESS, IPHONE, MAC)
    } else limit(r, UNSURE, '', ...every)
    if (f && f.needs) limit(r, SHOWS, `${name} needs ${f.needs}, and shows only where WhatsApp turned it on.`)
    return r
  }

  const buttonReach = (d, b, group) => {
    const r = reach()
    b = typed(b)
    if (b.kind === COPY) {
      if (d.type === CAROUSEL) return r
      if (d.mac && (media(d.header) || d.header.kind === H_PLACE)) limit(r, HIDDEN, "In the form WhatsApp for Mac shows, WhatsApp Web can't load a message with a header like this one's.", WEB)
      else if (d.mac) limit(r, PARTLY, 'In the form WhatsApp for Mac shows, WhatsApp Web shows the message without its copy button. Put the code in the text too.', WEB)
      else if (group) limit(r, HIDDEN, 'In a group, iPhones hide the whole message, whatever else is in it, and WhatsApp for Mac hides the copy button. Choose “Phones & Mac” to reach them.', IPHONE, MAC)
      else limit(r, HIDDEN, 'WhatsApp for Mac hides the copy button. Put the code in the text too, or choose “Phones & Mac”.', MAC)
    } else if (b.kind === SELECT) {
      limit(r, HIDDEN, "WhatsApp Web and iPhones don't show a message with a list button, whatever else is in it. The List type shows everywhere.", WEB, IPHONE)
      limit(r, UNSURE, '', BUSINESS, MAC)
    } else if (b.kind === PLACE) {
      limit(r, HIDDEN, "Phones and WhatsApp Web don't show a message with a location button, whatever else is in it.", WEB, ANDROID, IPHONE)
      limit(r, UNSURE, '', BUSINESS, MAC)
    } else if (b.kind === NATIVE) return flowReach(nameOf(b))
    return r
  }

  const buttonsReach = (r, d, list, group) => {
    let replies = 0, ctas = 0, codes = 0
    list.forEach((b, i) => {
      b = typed(b)
      const o = buttonReach(d, b, group), name = nameOf(b), f = flowOf(name)
      o.apps.forEach((show, a) => limit(r, show, '', a))
      for (const n of o.notes) limit(r, SHOWS, n)
      if (b.kind === REPLY) replies++
      else ctas++
      if (b.kind === COPY) codes++
      if (i && name && b.kind > CALL && !(f && !f.only)) limit(r, HIDDEN, `WhatsApp Web refuses a message with ${name} after another button. Make it the first, or the only one.`, WEB)
    })
    if (codes > 1 && !group && d.type !== CAROUSEL) limit(r, UNSURE, 'Phones turn one code into an offer card; nobody has checked what they do with a second.', ANDROID, BUSINESS, IPHONE)
    if (replies && ctas && d.type === CAROUSEL) limit(r, UNSURE, 'WhatsApp Web refuses a message that mixes quick replies with other buttons, and nobody has checked a card that does.', WEB)
    else if (replies && ctas) limit(r, HIDDEN, 'WhatsApp Web refuses a message that mixes quick replies with other buttons.', WEB)
    if (ctas > max.cta) limit(r, HIDDEN, 'WhatsApp Web refuses a message with more than 3 links, calls and codes.', WEB)
  }

  const reachOf = (d, group = false) => {
    const r = typeReach(d.type)
    if (d.type === PAYMENT) return payReach(d.payment)
    if (d.type === FORM && group) limit(r, SHOWS, "In a group, answers from phones come to you in private. Those from WhatsApp Web go to the group, where everyone sees them.")
    if (d.type === LIST || d.type === FORM || !offered.includes(d.type)) return r
    if (d.type === CAROUSEL) {
      for (const c of d.cards) buttonsReach(r, d, c.buttons, group)
      return r
    }
    if (d.type === OFFER) {
      if (group || d.mac) limit(r, PARTLY, "WhatsApp Web doesn't show the offer, only the message's text. Put the code or link in it too.", WEB)
      else if (d.buttons.some((b) => typed(b).kind === REPLY) || d.buttons.length >= max.cta) limit(r, PARTLY, "WhatsApp Web doesn't show offers. It gets the code or link in the text instead, since there's no room for a button.", WEB)
      else if (trim(d.offer.code)) {
        limit(r, SHOWS, "WhatsApp Web doesn't show offers, so it gets a copy button instead.")
        limit(r, HIDDEN, 'WhatsApp for Mac hides that copy button. Choose “Phones & Mac” to show the offer there.', MAC)
      } else limit(r, SHOWS, "WhatsApp Web doesn't show offers, so it gets a link button instead.")
    }
    if (d.header.kind === H_PLACE) limit(r, PARTLY, 'WhatsApp Web leaves a location header out; the text and buttons still show.', WEB)
    buttonsReach(r, d, d.buttons, group)
    return r
  }

  // The message as a bubble shows it. now is when it's sent, in ms.
  const previewButtons = (list) => list.map((b) => {
    let label = trim(b.label), value = '', sections = null
    if (b.kind === REPLY) value = b.id
    else if (b.kind === URL_) value = b.url
    else if (b.kind === COPY) value = b.code
    else if (b.kind === CALL) value = `tel:${b.phone}`
    else if (b.kind === SELECT) { sections = b.sections; label ||= 'Select' }
    else if (b.kind === NATIVE) { value = nameOf(b); label = flowLabel(b.flow, b.params) }
    else { value = nameOf(b); label ||= 'Send location' }
    return { kind: b.kind, label: label || kinds[b.kind], value, sections }
  })
  const preview = (d, now) => {
    const h = d.header, m = { text: '', footer: trim(d.footer), media: media(h) ? h.kind : 0, name: h.kind === H_DOC ? base(h.file) || 'Document' : '', offer: null, pay: null, buttons: [] }
    let body = d.body.replace(/[ \n]+$/, ''), title = h.kind === H_NONE ? '' : trim(h.title)
    if (h.kind === H_PLACE) { body = `📍 ${title || 'Location'}\n${body}`; title = '' }
    m.text = title && body ? `*${title}*\n${body}` : title ? `*${title}*` : body
    if (d.type === LIST) { m.buttons = previewButtons([{ ...d.list, kind: SELECT }]); return m }
    if (d.type === FORM) { m.buttons = [{ kind: NATIVE, label: trim(d.form.button) || 'Open form', value: 'form_message', sections: null }]; return m }
    if (d.type === PAYMENT) return payPreview(d.payment, m)
    if (d.type === OFFER) {
      const o = d.offer, code = trim(o.code)
      m.offer = { text: trim(o.text), code, url: code ? '' : trim(o.url), ends: o.for ? now + o.for : 0 }
    }
    let list = d.buttons
    const i = d.mac && d.type === BUTTONS && !media(h) && h.kind !== H_PLACE ? list.findIndex((b) => nameOf(b) === 'cta_copy') : -1
    if (i >= 0 && trim(typed(list[i]).code)) {
      const code = typed(list[i])
      m.offer = { text: title || trim(code.label) || 'Copy code', code: trim(code.code), url: '', ends: 0 }
      m.text = body
      list = list.filter((_, j) => j !== i)
    }
    m.buttons = previewButtons(list)
    return m
  }
  // A carousel: the message over the cards, and the cards.
  const carousel = (d) => ({
    top: { text: d.body.replace(/[ \n]+$/, ''), footer: '', media: 0, name: '', offer: null, pay: null, buttons: [] },
    cards: d.cards.map((c) => preview({ type: BUTTONS, header: c.header, body: c.body, footer: c.footer, buttons: c.buttons, mac: false }, 0)),
  })

  // Whether the form of a copied code differs between apps (d.mac).
  const copies = (d) => d.type === OFFER || d.type === BUTTONS && d.buttons.some((b) => nameOf(b) === 'cta_copy')

  return { types, offered, kinds, headers, flows, apps, max, payKinds, wayKinds, accounts, numbers, statuses, paids, stepKinds, wordOf, trim, base, coords, nameForm, rowsOf, asksMore, says, formText, parseAmount, formatAmount, sumOf, pixCode,
    problems, answers, typeReach, buttonReach, reachOf, preview, carousel, copies }
})()
if (typeof module !== 'undefined') module.exports = Interactive
