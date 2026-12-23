// load: only
// want: log done 0
const { spawn } = require('child_process')
const p = spawn('sh', ['-c', 'echo hi']); let out = ''
p.stdout.on('data', (d) => out += d); p.on('close', (code) => console.log('done', code, out.trim()))
