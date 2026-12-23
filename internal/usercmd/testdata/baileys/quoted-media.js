// load: only
// want: ^log got 11 image
const { downloadContentFromMessage, getContentType, downloadMediaMessage } = require("@whiskeysockets/baileys")
const quoted = { imageMessage: { mimetype: "image/jpeg", url: "https://mmg.whatsapp.net/v/x", directPath: "/v/x", mediaKey: Buffer.from("k") } }
const type = getContentType(quoted), chunks = []
for await (const c of await downloadContentFromMessage(quoted[type], type.replace("Message", ""))) chunks.push(c)
const again = await downloadMediaMessage({ message: { viewOnceMessage: { message: quoted } } }, "buffer", {})
if (!again.equals(Buffer.concat(chunks))) throw new Error("not the same")
console.log("got", again.length, type.replace("Message", ""))
