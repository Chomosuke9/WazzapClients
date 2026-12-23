// say: go
// want: payload .*richResponseMessage
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const crypto = require('crypto')
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  const data = Buffer.from(JSON.stringify({ response_id: crypto.randomUUID(), sections: [{ view_model: { __typename: 'GenAISingleLayoutViewModel', primitive: { __typename: 'GenAIMarkdownTextUXPrimitive', text: '# Halo' } } }] })).toString('base64')
  await sock.relayMessage(m.key.remoteJid, { messageContextInfo: { deviceListMetadata: {}, deviceListMetadataVersion: 2, botMetadata: { messageDisclaimerText: '', botResponseId: crypto.randomUUID() } },
    botForwardedMessage: { message: { richResponseMessage: { messageType: 1, submessages: [{ messageType: 2, messageText: '# Halo' }], unifiedResponse: { data },
      contextInfo: { forwardingScore: 1, isForwarded: true, forwardedAiBotMessageInfo: { botJid: '867051314767696@bot' }, forwardOrigin: 4 } } } } }, {})
})
