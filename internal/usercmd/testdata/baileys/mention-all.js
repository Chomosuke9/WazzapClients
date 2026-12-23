// say: go
// want: (nonJidMentions|MentionAll|@all.*mentionAll)
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { text: '@all rapat', mentionAll: true }) })
