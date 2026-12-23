// say: go
// want: payload .*(buttonsMessage|nativeFlowMessage)
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { text: 'Pilih', footer: 'Bot', buttons: [{ buttonId: 'a', buttonText: { displayText: 'A' }, type: 1 }], headerType: 1, viewOnce: true }) })
