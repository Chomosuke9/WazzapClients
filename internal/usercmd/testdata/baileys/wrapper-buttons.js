// say: go
// want: payload .*nativeFlowMessage
const { default: makeWASocket, proto, generateWAMessageFromContent } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  let msg = generateWAMessageFromContent(m.key.remoteJid, { viewOnceMessage: { message: {
    messageContextInfo: { deviceListMetadata: {}, deviceListMetadataVersion: 2 },
    interactiveMessage: proto.Message.InteractiveMessage.create({
      body: proto.Message.InteractiveMessage.Body.create({ text: "Halo" }),
      footer: proto.Message.InteractiveMessage.Footer.create({ text: "Bot" }),
      header: proto.Message.InteractiveMessage.Header.create({ title: "Menu", subtitle: "", hasMediaAttachment: false }),
      nativeFlowMessage: proto.Message.InteractiveMessage.NativeFlowMessage.create({ buttons: [
        { name: "quick_reply", buttonParamsJson: JSON.stringify({ display_text: "Menu", id: ".menu" }) },
        { name: "cta_url", buttonParamsJson: JSON.stringify({ display_text: "Web", url: "https://example.com", merchant_url: "https://example.com" }) }] }),
    }) } } }, { userJid: m.sender, quoted: m })
  await sock.relayMessage(msg.key.remoteJid, msg.message, { messageId: msg.key.id })
})
