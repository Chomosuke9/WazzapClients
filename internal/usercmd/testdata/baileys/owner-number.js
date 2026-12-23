// chat: group
// say: .kick @22
// want: ^log owner true member 62822@s.whatsapp.net 22@lid admin false$
const { default: makeWASocket, jidNormalizedUser } = require("@whiskeysockets/baileys")
const owner = ["62822"]
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  const sender = m.key.participant || m.key.remoteJid
  const isOwner = owner.map((v) => v.replace(/[^0-9]/g, '') + '@s.whatsapp.net').includes(sender)
  const { participants } = await sock.groupMetadata(m.key.remoteJid)
  const who = participants.find((p) => p.id === sender)
  console.log('owner', isOwner, 'member', who.id, who.lid, 'admin', who.admin !== null)
})
