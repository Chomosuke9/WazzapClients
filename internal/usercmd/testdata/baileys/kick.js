// load: only
// want: log function
const { default: makeWASocket } = require("@whiskeysockets/baileys"); const sock = makeWASocket({})
console.log(typeof sock.groupParticipantsUpdate)
