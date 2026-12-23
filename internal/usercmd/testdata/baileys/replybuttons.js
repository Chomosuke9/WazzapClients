// say: go
// want: payload .*nativeFlowMessage
const { default: makeWASocket } = require('baileys')
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages }) => {
  await sock.sendMessage(messages[0].key.remoteJid, { replyButtons: { header: { title: 'Confirm' }, body: 'Continue?', footer: 'Shop', buttons: [{ id: 'yes', text: 'Yes' }, { id: 'no', text: 'No' }] } })
})
