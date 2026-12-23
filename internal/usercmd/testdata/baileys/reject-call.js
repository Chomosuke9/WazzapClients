// event: call
// want: ^call rejectCall \[C1 62822@s.whatsapp.net\]
import makeWASocket from "baileys"
const sock = makeWASocket({})
sock.ev.on("call", async ([c]) => { if (c.status === "offer" && c.date instanceof Date) await sock.rejectCall(c.id, c.from) })
