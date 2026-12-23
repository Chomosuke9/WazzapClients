// load: only
// want: log ok
const c = new AbortController(); setTimeout(() => c.abort(), 10); const s = AbortSignal.timeout(50); console.log('ok')
