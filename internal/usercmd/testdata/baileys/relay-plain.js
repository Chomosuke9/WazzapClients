// say: go
// want: payload .*nativeFlowMessage
const { default: makeWASocket } = require("@whiskeysockets/baileys")
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => {
  await sock.relayMessage(m.key.remoteJid, { interactiveMessage: { body: { text: 'Halo' }, footer: { text: 'x' }, nativeFlowMessage: { buttons: [{ name: 'single_select', buttonParamsJson: JSON.stringify({ title: 'Pilih', sections: [{ title: 'A', rows: [{ title: 'Satu', id: '1' }] }] }) }], messageParamsJson: '{}' } } }, {})
})
