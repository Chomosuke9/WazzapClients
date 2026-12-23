// say: go
// want: payload .*tableMetadata.*codeMetadata
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  await sock.relayMessage(m.key.remoteJid, { botForwardedMessage: { message: { richResponseMessage: { messageType: 1, submessages: [
    { messageType: 2, messageText: 'Harga' },
    { messageType: 4, tableMetadata: { title: 'Prices', rows: [{ items: ['Item', 'Price'], isHeading: true }, { items: ['Pro', '$49'] }] } },
    { messageType: 5, codeMetadata: { codeLanguage: 'python', codeBlocks: [{ highlightType: 1, codeContent: 'print' }, { highlightType: 0, codeContent: '("Hello")' }] } }] } } } }, {})
})
