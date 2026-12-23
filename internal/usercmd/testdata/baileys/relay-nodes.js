// say: go
// want: payload .*biz_bot
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  await sock.relayMessage(m.key.remoteJid, { extendedTextMessage: { text: 'Hi' } }, { additionalNodes: [{ tag: 'bot', attrs: { biz_bot: '1' } }] })
  console.log('sent without a word about additionalNodes')
})
