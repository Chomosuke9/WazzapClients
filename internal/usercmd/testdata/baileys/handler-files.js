// say: .hai
// want: send .*dari handler
// file: handler.js = module.exports = async (sock, m) => { const t = m.message.conversation || m.message.extendedTextMessage?.text; if (t === '.hai') await sock.sendMessage(m.key.remoteJid, { text: 'dari handler' }) }
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async (u) => { require('./handler')(sock, u.messages[0], u) })
