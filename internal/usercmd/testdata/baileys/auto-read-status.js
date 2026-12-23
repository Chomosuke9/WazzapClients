// event: status
// want: ^log story from 62822 22@lid
import makeWASocket from "baileys"
const sock = makeWASocket({})
sock.ev.on("messages.upsert", ({ messages: [m], type }) => {
  if (type === "notify" && m.key.remoteJid === "status@broadcast") console.log(m.message.extendedTextMessage.text, "from", m.key.participant.split("@")[0], m.key.participantAlt)
})
