// event: leave
// want: ^log remove 62822 62822@s.whatsapp.net
import makeWASocket from "baileys"
const sock = makeWASocket({})
sock.ev.process(async (events) => {
  if (events["group-participants.update"]) { const { action, participants: [p] } = events["group-participants.update"]; console.log(action, p.split("@")[0], p.id) }
})
