// say: go
// want: payload .*nativeFlowMessage
const { default: makeWASocket } = require('baileys')
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages }) => {
  await sock.sendMessage(messages[0].key.remoteJid, { interactive: { header: { title: 'Sizes' }, body: 'Pick a size', footer: 'Shop',
    nativeFlow: { buttons: [{ type: 'quick_reply', id: 'size_s', text: 'Small' }, { type: 'quick_reply', id: 'size_l', text: 'Large' }] } } })
})
