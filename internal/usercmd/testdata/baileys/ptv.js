// say: go
// want: ptvMessage
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { video: Buffer.from('xxxxxxxx'), ptv: true }) })
