// say: go
// want: (send|payload) .*halo
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
const fkontak = { key: { fromMe: false, participant: '0@s.whatsapp.net', remoteJid: 'status@broadcast' }, message: { conversation: 'My Bot' } }
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { text: 'halo' }, { quoted: fkontak }) })
