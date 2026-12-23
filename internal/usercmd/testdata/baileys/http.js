// load: only
// want: log listening
const http = require('http'); http.createServer((q, s) => s.end('ok')).listen(0, () => { console.log('listening'); })
