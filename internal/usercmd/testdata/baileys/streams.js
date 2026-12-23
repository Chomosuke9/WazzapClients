// load: only
// want: log hello
const fs = require('fs'); const { PassThrough } = require('stream')
const w = fs.createWriteStream('x.txt'); w.write('hel'); w.end('lo'); w.on('finish', () => fs.createReadStream('x.txt').on('data', (d) => console.log(d.toString())))
