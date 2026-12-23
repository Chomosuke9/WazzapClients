// say: go
// want: payload .*imageMessage.*nativeFlowMessage|payload .*nativeFlowMessage.*imageMessage
const { default: makeWASocket, proto, generateWAMessageFromContent, prepareWAMessageMedia } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  const media = await prepareWAMessageMedia({ image: Buffer.from('/9j/4AAQSkZJRgABAQ==', 'base64') }, { upload: sock.waUploadToServer })
  const msg = generateWAMessageFromContent(m.key.remoteJid, { viewOnceMessage: { message: { interactiveMessage: { header: { hasMediaAttachment: true, ...media }, body: { text: 'Halo' }, nativeFlowMessage: { buttons: [{ name: 'quick_reply', buttonParamsJson: '{"display_text":"A","id":"a"}' }] } } } } }, {})
  await sock.relayMessage(m.key.remoteJid, msg.message, { messageId: msg.key.id })
})
