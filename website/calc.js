'use strict'
// The app's calculator, as internal/command/calc.go works sums out and
// internal/ui/calcpad.go types them. slash.js draws it.
const Calculator = (() => {
  class Problem extends Error {
    constructor(text, unfinished = false) {
      super(text)
      this.unfinished = unfinished // it only needs more typed
    }
  }
  const suffixes = { k: 1e3, m: 1e6, b: 1e9, t: 1e12 }
  const letter = (r) => !!r && /\p{L}/u.test(r)
  const digit = (r) => !!r && /[0-9.]/.test(r)
  // Half away from zero, as Go rounds.
  const round = (x) => {
    const t = Math.trunc(x)
    return Math.abs(x - t) >= 0.5 ? t + Math.sign(x) : t
  }
  const pow = (a, b) => (Math.abs(a) === 1 && !Number.isFinite(b) && !Number.isNaN(b) ? 1 : a ** b)

  const calc = (expr, ans) => {
    const s = Array.from(expr)
    let i = 0
    const next = () => {
      while (i < s.length && /\s/.test(s[i])) i++
      return s[i] || ''
    }
    const wrong = (r) => new Problem(`"${r}" doesn't belong there`)
    const sum = () => {
      let v = product()
      for (;;) {
        const op = next()
        if (op === '+') { i++; v += product() }
        else if (op === '-' || op === '−') { i++; v -= product() }
        else return v
      }
    }
    const product = () => {
      let v = unary()
      for (;;) {
        let op = next()
        if (s.slice(i, i + 3).join('').toLowerCase() === 'mod' && !letter(s[i + 3])) { op = 'mod'; i += 3 }
        else if (op && '*xX×·/:÷'.includes(op)) i++
        else return v
        const w = unary()
        if (op === 'mod') {
          if (w === 0) throw new Problem('mod 0 has no answer')
          v %= w
        } else if ('/:÷'.includes(op)) {
          if (w === 0) throw new Problem('it divides by zero')
          v /= w
        } else v *= w
      }
    }
    const unary = () => {
      const op = next()
      if (op === '-' || op === '−') { i++; return -unary() }
      if (op === '+') { i++; return unary() }
      return power()
    }
    // Binds tighter than a sign before it: -2^2 is -4, as on paper.
    const power = () => {
      let v = primary()
      for (;;) {
        const op = next()
        if (op === '%') { i++; v /= 100 }
        else if (op === '!') {
          i++
          if (v < 0 || v !== Math.trunc(v)) throw new Problem('only whole numbers from 0 have a factorial')
          if (v > 170) throw new Problem('the answer is too big')
          let f = 1
          for (let n = 2; n <= v; n++) f *= n
          v = f
        } else break
      }
      if (next() === '^') { i++; v = pow(v, unary()) }
      return v
    }
    const close = () => {
      const r = next()
      if (r !== ')') throw new Problem("a bracket isn't closed", !r)
      i++
    }
    const root = (v) => {
      if (v < 0) throw new Problem('a negative number has no square root')
      return Math.sqrt(v)
    }
    const primary = () => {
      const r = next()
      if (!r) throw new Problem('it ends too soon', true)
      if (r === '(') {
        i++
        const v = sum()
        close()
        return v
      }
      if (digit(r)) {
        let text = ''
        while (digit(s[i])) text += s[i++]
        const v = Number(text)
        if (!Number.isFinite(v)) throw new Problem(`"${text}" isn't a number`)
        const f = suffixes[(s[i] || '').toLowerCase()]
        if (!f || letter(s[i + 1])) return v
        i++
        return v * f
      }
      if (r === '√') { i++; return root(power()) }
      if (letter(r)) return named()
      throw wrong(r)
    }
    const funcs = {
      sqrt: [1, root], abs: [1, Math.abs], ceil: [1, Math.ceil], floor: [1, Math.floor],
      round: [2, (x, d = 0) => { const f = 10 ** round(d); return round(x * f) / f }],
      min: [99, Math.min], max: [99, Math.max], log: [1, Math.log10], ln: [1, Math.log],
    }
    const named = () => {
      let name = ''
      while (letter(s[i])) name += s[i++]
      name = name.toLowerCase()
      if (name === 'pi' || name === 'π') return Math.PI
      if (name === 'e') return Math.E
      if (name === 'ans') return ans
      if (!Object.hasOwn(funcs, name)) throw new Problem(`"${name}" isn't something it knows`)
      const [most, run] = funcs[name]
      const r = next()
      if (r !== '(') throw new Problem(`${name} needs brackets: ${name}(…)`, !r)
      const xs = []
      do { i++; xs.push(sum()) } while (next() === ',')
      close()
      if (xs.length > most) throw new Problem(name + (most === 1 ? ' takes one number' : ` takes 1 or ${most} numbers`))
      if ((name === 'log' || name === 'ln') && xs[0] <= 0) throw new Problem('only numbers above 0 have a logarithm')
      return run(...xs)
    }
    const v = sum()
    if (next()) throw wrong(next())
    if (!Number.isFinite(v)) throw new Problem('the answer is too big')
    return v
  }

  // 12 significant digits, 2 decimals from 1000 on, and narrow spaces
  // between thousands from 10 000 on.
  const format = (v) => {
    if (Math.abs(v) >= 1000 && Math.abs(v) < 1e15) v = round(v * 100) / 100
    if (v === 0) return '0'
    const n = Number(v.toPrecision(12)), size = Math.abs(n)
    if (size < 1e-4 || size >= 1e15) return n.toExponential().replace(/e([+-])(\d)$/, 'e$10$2')
    const [, sign, whole, frac] = /^(-?)(\d+)(.*)$/.exec(String(n))
    return sign + (whole.length < 5 ? whole : whole.replace(/\B(?=(\d{3})+$)/g, '\u202f')) + frac
  }

  // The amounts in a message: not times, nor phone numbers.
  const numbers = (text, max = 8) => {
    const out = []
    for (const m of text.matchAll(/(\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?)([kmbt]\b)?/gi)) {
      const digits = m[1].replaceAll(',', '')
      if (text[m.index - 1] === ':' || text[m.index + m[1].length] === ':' || digits.replace('.', '').length > 12) continue
      out.push(Number(digits) * (suffixes[m[2]?.toLowerCase()] || 1))
    }
    return out.slice(0, max)
  }

  // The keypad's rows; ⋯ shows those of more above them.
  const keys = ['C % ⌫ ÷ xʸ', '7 8 9 × √', '4 5 6 − mod', '1 2 3 + ans', '000 0 . () ⋯'].map((r) => r.split(' '))
  const more = ['round ceil floor min max', '! log ln π ,'].map((r) => r.split(' '))
  const binary = { '+': '+', '−': '−', '×': '×', '÷': '÷', xʸ: '^', mod: 'mod' }
  // What a sum ends with: nothing, a place for a number, an operator or a value.
  const tail = (sum) => {
    const t = sum.replace(/ +$/, '')
    if (!t) return 'empty'
    if (/(^|[^\p{L}])mod$/u.test(t) || /[+−\-×*÷/:^x]$/.test(t)) return 'op'
    return /[(,√]$/.test(t) ? 'open' : 'value'
  }
  // Where the last piece of sum starts, which ⌫ deletes at once.
  const back = (sum) => sum.replace(/ +$/, '').replace(/(round\(|ceil\(|floor\(|min\(|max\(|log\(|ln\(|sqrt\(|abs\(|mod|ans|[^])$/, '')
    .replace(/ +$/, '').length
  // What key k does to text with the caret in it, where the sum begins at
  // start: [from, to, what goes there], or nothing.
  const press = (text, start, caret, k) => {
    if (caret < start) caret = text.length
    const sum = text.slice(start, caret), end = tail(sum), last = sum.trimEnd().slice(-1)
    const type = (s) => [caret, caret, s]
    const times = (s) => type(end === 'value' ? ' × ' + s : s)
    const open = sum.split('(').length - sum.split(')').length
    if (k === 'C') return [start, text.length, '']
    if (k === '⌫') return [start + back(sum), caret, '']
    if (k === '()') return open > 0 && end === 'value' ? type(')') : times('(')
    if (Object.hasOwn(binary, k)) {
      if (end === 'value') return type(` ${binary[k]} `)
      if (end === 'op') return [start + back(sum), caret, ` ${binary[k]} `]
      return k === '−' ? type('-') : null
    }
    if (k === '%' || k === '!') return end === 'value' && last !== k ? type(k) : null
    if (k === ',') return open > 0 && end === 'value' ? type(', ') : null
    if (/^[a-z]{2,}$/.test(k) && k !== 'ans') return times(k + '(')
    if (k === '√' || k === 'π' || k === 'ans') return times(k)
    return type(end === 'value' && !digit(last) ? ' × ' + k : k)
  }
  // A number of the message, joined to one before it with +.
  const insert = (text, start, caret, s) => {
    if (caret < start) caret = text.length
    return [caret, caret, tail(text.slice(start, caret)) === 'value' ? ' + ' + s : s]
  }
  return { calc, format, numbers, keys, more, press, insert }
})()
