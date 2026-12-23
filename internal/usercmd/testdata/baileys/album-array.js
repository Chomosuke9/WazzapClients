// say: go
// want: ^payload 22@lid .*"associationType":1,"parentMessageKey":\{.*"id":"OUT1"
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
const photo = Buffer.from("/9j/4AAQSkZJRgABAQ==", "base64")
sock.ev.on("messages.upsert", async ({ messages: [m] }) => { await sock.sendMessage(m.key.remoteJid, { album: [{ image: photo, caption: "1" }, { image: photo }] }, { quoted: m }) })
