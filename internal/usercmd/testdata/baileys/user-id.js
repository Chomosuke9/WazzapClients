// load: only
// want: log 628
const { default: makeWASocket } = require("@whiskeysockets/baileys"); const sock = makeWASocket({})
console.log(sock.user.id.split(':')[0])
