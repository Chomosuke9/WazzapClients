// say: go
// want: ^schedule
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { text: 'nanti' }, { scheduledTimestamp: new Date(Date.now() + 3600e3) }) })
