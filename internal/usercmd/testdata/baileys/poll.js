// say: go
// want: ^poll 
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { poll: { name: 'My Poll', values: ['A', 'B'], selectableCount: 1, toAnnouncementGroup: false } }) })
