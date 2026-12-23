// load: only
// want: log 3
const it = { [Symbol.asyncIterator]() { let i = 0; return { next: async () => (++i > 2 ? { done: true } : { value: i, done: false }) } } }
let n = 0; for await (const v of it) n += v; console.log(n)
