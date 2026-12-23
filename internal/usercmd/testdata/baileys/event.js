// say: go
// want: eventMessage|event
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { event: { name: 'Sync', startDate: new Date('2027-01-10T15:00:00Z') } }) })
