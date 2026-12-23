// say: @image
// want: log got [1-9]
const { default: makeWASocket, downloadContentFromMessage } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  const stream = await downloadContentFromMessage(m.message.imageMessage, 'image')
  let buffer = Buffer.from([])
  for await (const chunk of stream) { buffer = Buffer.concat([buffer, chunk]) }
  console.log('got', buffer.length)
})
