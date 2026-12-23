// say: go
// want: log ok
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  const jid = m.key.remoteJid
  await sock.sendMessage(jid, { react: { text: '💖', key: m.key } })
  const sent = await sock.sendMessage(jid, { text: 'hello' }, { quoted: m })
  if (!sent.key.id) throw new Error('no key.id')
  await sock.sendMessage(jid, { delete: sent.key })
  console.log('ok')
})
