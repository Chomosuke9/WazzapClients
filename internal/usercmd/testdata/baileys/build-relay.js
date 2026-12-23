// say: go
// want: payload .*imageMessage
import makeWASocket, { generateWAMessageFromContent, prepareWAMessageMedia, proto } from 'baileys'
import fs from 'fs'
fs.writeFileSync('photo.jpg', Buffer.from('/9j/4AAQSkZJRgABAQ==', 'base64'))
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages }) => {
  const jid = messages[0].key.remoteJid
  const content = await prepareWAMessageMedia({ image: { url: './photo.jpg' }, caption: 'Built by hand' }, { upload: sock.waUploadToServer, jid })
  const copy = proto.Message.decode(proto.Message.encode(content).finish())
  const msg = generateWAMessageFromContent(jid, copy, { userJid: sock.user.id })
  await sock.relayMessage(jid, msg.message, { messageId: msg.key.id })
})
