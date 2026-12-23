// say: go
// want: albumMessage|MEDIA_ALBUM
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  const album = await sock.sendMessage(m.key.remoteJid, { album: { expectedImageCount: 2 } })
  await sock.sendMessage(m.key.remoteJid, { image: Buffer.from('/9j/4AAQSkZJRgABAQ==', 'base64'), association: { type: 'MEDIA_ALBUM', parent: album } })
})
