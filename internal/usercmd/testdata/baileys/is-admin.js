// chat: group
// say: go
// want: log admins 1
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { const g = await sock.groupMetadata(m.key.remoteJid)
  const admins = g.participants.filter(v => v.admin !== null).map(v => v.id); console.log('admins', admins.length) })
