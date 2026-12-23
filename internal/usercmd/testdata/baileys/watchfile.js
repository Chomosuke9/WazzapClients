// load: only
// want: log loaded
const fs = require('fs')
let file = require.resolve(__filename)
fs.watchFile(file, () => { fs.unwatchFile(file); delete require.cache[file]; require(file) })
console.log('loaded')
