// say: => 1+1
// want: send .*2
const { default: makeWASocket } = require("@whiskeysockets/baileys"); const util = require('util')
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { const budy = m.message.conversation || m.message.extendedTextMessage?.text
  if (budy.startsWith('=>')) { const e = await eval(`(async () => { return ${budy.slice(3)} })()`); await sock.sendMessage(m.key.remoteJid, { text: util.format(e) }) } })
