// chat: group
// say: go
// want: send .*22@lid
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { const g = await sock.groupMetadata(m.key.remoteJid); await sock.sendMessage(m.key.remoteJid, { text: 'halo semua', mentions: g.participants.map(a => a.id) }, { quoted: m }) })
