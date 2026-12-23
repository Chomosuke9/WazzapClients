// say: @image
// want: ^log abcdef 12 imageMessage
import makeWASocket, { proto, getContentType } from "baileys"
const sock = makeWASocket({})
sock.ev.on("messages.upsert", ({ messages: [m] }) => {
  const i = m.message.imageMessage, copy = proto.Message.decode(proto.Message.encode(m.message).finish())
  if (!Buffer.from(copy.imageMessage.mediaKey).equals(i.mediaKey)) throw new Error("the copy differs")
  console.log(Buffer.from(i.fileSha256).toString("hex"), i.fileLength.toNumber(), getContentType(m.message))
})
