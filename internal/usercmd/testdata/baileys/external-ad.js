// say: go
// want: externalAdReply
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { text: 'Menu', contextInfo: { mentionedJid: [m.key.participant], forwardingScore: 999, isForwarded: true,
  forwardedNewsletterMessageInfo: { newsletterJid: '120363@newsletter', newsletterName: 'Bot', serverMessageId: 1 },
  externalAdReply: { title: 'My Bot', body: 'v1', thumbnailUrl: 'https://example.com/a.jpg', sourceUrl: 'https://example.com', mediaType: 1, renderLargerThumbnail: true } } }, { quoted: m }) })
