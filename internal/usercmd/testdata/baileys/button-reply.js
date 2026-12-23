// say: @button
// want: send .*size_l
import makeWASocket, { getInteractiveResponse } from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages }) => {
  for (const msg of messages) { const r = getInteractiveResponse(msg); if (r) await sock.sendMessage(msg.key.remoteJid, { text: r.type + ' ' + r.id }) }
})
