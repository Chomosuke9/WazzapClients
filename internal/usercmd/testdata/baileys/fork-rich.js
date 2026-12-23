// say: go
// want: payload .*richResponseMessage
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { richResponse: { text: '*Hello!*', code: 'console.log(1)', language: 'javascript' } }) })
