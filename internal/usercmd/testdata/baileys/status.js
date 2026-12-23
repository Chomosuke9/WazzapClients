// say: go
// want: payload status@broadcast.*to=1@s
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage('status@broadcast', { text: 'halo' }, { statusJidList: ['1@s.whatsapp.net'], backgroundColor: '#ff0000', font: 1 }) })
