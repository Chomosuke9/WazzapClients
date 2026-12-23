// load: only
// want: log speed
const { performance } = require('perf_hooks'); const os = require('os')
let t = performance.now(); console.log('speed', (performance.now() - t).toFixed(2), os.totalmem() - os.freemem(), os.cpus().length, process.uptime())
