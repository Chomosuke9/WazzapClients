'use strict'
// Interactive messages as the app checks and shows them: a port of
// internal/model/interactive.go and interactivereach.go, in their words.
// Kinds and types are numbered as there.
const Interactive = (() => {
  const types = ['Buttons', 'List', 'Carousel', 'Offer', 'Ask location', 'Template']
  const [BUTTONS, LIST, CAROUSEL, OFFER, LOCATION, TEMPLATE] = types.keys()
  const kinds = ['Quick reply', 'Link', 'Copy code', 'Call', 'List', 'Location', 'Other']
  const [REPLY, URL_, COPY, CALL, SELECT, PLACE, NATIVE] = kinds.keys()
  const headers = ['None', 'Text', 'Image', 'Video', 'Document', 'Location']
  const [H_NONE, H_TEXT, H_IMAGE, H_VIDEO, H_DOC, H_PLACE] = headers.keys()
  const native = ['quick_reply', 'cta_url', 'cta_copy', 'cta_call', 'single_select', 'send_location']
  const max = { buttons: 10, header: 60, body: 1024, footer: 60, label: 25, sections: 10, rows: 10, rowTitle: 24, rowDesc: 72, cards: 10, cardButtons: 2, cardBody: 160, cta: 3 }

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
  // it from being sent first.
  const problems = (d) => {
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
    if (d.type === LOCATION) return done() // it holds nothing: apps word it themselves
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
    if ((d.type === LIST || d.type === TEMPLATE) && h.kind > H_TEXT) no('header', 'This type can only have a text header.')
    if (long(d.footer, max.footer)) hint('footer', 'The footer is longer than 60 characters.')
    if (d.type === LIST) {
      buttons('button:', [{ ...d.list, kind: SELECT }], new Set())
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
    if (d.type === TEMPLATE) d.buttons.forEach((b, i) => {
      if (b.kind !== REPLY && b.kind !== URL_ && b.kind !== CALL) no(`button:${i}`, 'A template has quick replies, links and calls only.')
    })
    if (d.buttons.length > max.buttons) no('buttons', 'A message can have up to 10 buttons.')
    if (buttons('button:', d.buttons, new Set()) > 1) no('buttons', 'A message can have one list.')
    return done()
  }

  // The ways to answer a message: {id, label, row, place}. One without an
  // ID gets one, in d too.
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
    if (d.type === LOCATION) return [{ id: '', label: 'Send location', row: false, place: true }]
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
    ['form_message', 'Open form', '', 'a form in its parameters'],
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
    if (type === LOCATION) {
      limit(r, HIDDEN, "WhatsApp Web doesn't show a location request. Phones do.", WEB)
      limit(r, UNSURE, '', BUSINESS, MAC)
    }
    if (type === TEMPLATE) limit(r, HIDDEN, "No app shows a template from this account: WhatsApp's server takes them only from the official Business API. It's sent, but recipients see nothing. Use Buttons instead.", ...every)
    return r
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
      if (d.type === CAROUSEL || d.type === TEMPLATE) return r
      if (d.mac && (media(d.header) || d.header.kind === H_PLACE)) limit(r, HIDDEN, "In the form WhatsApp for Mac shows, WhatsApp Web can't load a message with a header like this one's.", WEB)
      else if (d.mac) limit(r, PARTLY, 'In the form WhatsApp for Mac shows, WhatsApp Web shows the message without its copy button. Put the code in the text too.', WEB)
      else if (group) limit(r, HIDDEN, 'In a group, iPhones hide the whole message, whatever else is in it, and WhatsApp for Mac hides the copy button. Choose “Phones & Mac” to reach them.', IPHONE, MAC)
      else limit(r, HIDDEN, 'WhatsApp for Mac hides the copy button. Put the code in the text too, or choose “Phones & Mac”.', MAC)
    } else if (b.kind === SELECT) {
      limit(r, HIDDEN, "WhatsApp Web and iPhones don't show a message with a list button, whatever else is in it. The List type shows everywhere.", WEB, IPHONE)
      limit(r, UNSURE, '', BUSINESS, MAC)
    } else if (b.kind === PLACE) {
      limit(r, HIDDEN, "Phones and WhatsApp Web don't show a message with a location button, whatever else is in it. Use the Ask location type, which phones show.", WEB, ANDROID, IPHONE)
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
    if (d.type === LIST || d.type === LOCATION || d.type === TEMPLATE) return r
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
    const h = d.header, m = { text: '', footer: trim(d.footer), media: media(h) ? h.kind : 0, name: h.kind === H_DOC ? base(h.file) || 'Document' : '', offer: null, place: false, buttons: [] }
    if (d.type === LOCATION) return { ...m, footer: '', place: true }
    let body = d.body.replace(/[ \n]+$/, ''), title = h.kind === H_NONE ? '' : trim(h.title)
    if (h.kind === H_PLACE) { body = `📍 ${title || 'Location'}\n${body}`; title = '' }
    m.text = title && body ? `*${title}*\n${body}` : title ? `*${title}*` : body
    if (d.type === LIST) { m.buttons = previewButtons([{ ...d.list, kind: SELECT }]); return m }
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
    top: { text: d.body.replace(/[ \n]+$/, ''), footer: '', media: 0, name: '', offer: null, place: false, buttons: [] },
    cards: d.cards.map((c) => preview({ type: BUTTONS, header: c.header, body: c.body, footer: c.footer, buttons: c.buttons, mac: false }, 0)),
  })

  // Whether the form of a copied code differs between apps (d.mac).
  const copies = (d) => d.type === OFFER || d.type === BUTTONS && d.buttons.some((b) => nameOf(b) === 'cta_copy')

  return { types, kinds, headers, flows, apps, max, trim, base, coords, problems, answers, typeReach, buttonReach, reachOf, preview, carousel, copies }
})()
if (typeof module !== 'undefined') module.exports = Interactive
