// say: .tes
// want: send .*jalan
const { default: makeWASocket, proto, jidDecode, getContentType, areJidsSameUser, downloadContentFromMessage } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.decodeJid = (jid) => jid
const smsg = (conn, m, store) => {
  if (!m) return m
  let M = proto.WebMessageInfo
  if (m.key) { m.id = m.key.id; m.isBaileys = m.id.startsWith('BAE5') && m.id.length === 16; m.chat = m.key.remoteJid; m.fromMe = m.key.fromMe; m.isGroup = m.chat.endsWith('@g.us')
    m.sender = conn.decodeJid(m.fromMe && conn.user.id || m.participant || m.key.participant || m.chat || '') }
  if (m.message) { m.mtype = getContentType(m.message); m.msg = (m.mtype == 'viewOnceMessage' ? m.message[m.mtype].message[getContentType(m.message[m.mtype].message)] : m.message[m.mtype])
    m.body = m.message.conversation || m.msg.caption || m.msg.text || ''
    let quoted = m.quoted = m.msg.contextInfo ? m.msg.contextInfo.quotedMessage : null
    m.mentionedJid = m.msg.contextInfo ? m.msg.contextInfo.mentionedJid : [] }
  m.text = m.msg.text || m.msg.caption || m.message.conversation || ''
  m.reply = (text, chatId = m.chat, options = {}) => conn.sendMessage(chatId, { text: text, ...options }, { quoted: m })
  m.copy = () => exports.smsg(conn, M.fromObject(M.toObject(m)))
  return m
}
sock.ev.on('messages.upsert', async ({ messages }) => { const m = smsg(sock, messages[0]); if (m.text === '.tes') m.reply('jalan ' + m.mtype) })
