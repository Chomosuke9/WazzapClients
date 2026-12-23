// load: only
// want: log hi
const { exec } = require('child_process'); exec('echo hi', (err, stdout) => console.log(stdout.trim()))
