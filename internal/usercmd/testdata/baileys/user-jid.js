// load: only
// want: log 628111222333@s.whatsapp.net$
const { default: makeWASocket } = require("@whiskeysockets/baileys"); const sock = makeWASocket({})
console.log(sock.user.id.split(':')[0] + '@s.whatsapp.net')
