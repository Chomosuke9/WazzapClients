// say: go
// want: biz_bot
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { text: 'Hi' }, { ai: true }) })
