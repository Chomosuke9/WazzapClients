// say: go
// want: payload .*listMessage
const { default: makeWASocket } = require('baileys')
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages }) => {
  await sock.sendMessage(messages[0].key.remoteJid, { list: { title: 'Menu', body: 'Choose a drink', footer: 'Cafe', buttonText: 'Open menu',
    sections: [{ title: 'Hot', rows: [{ id: 'tea', title: 'Tea' }, { id: 'coffee', title: 'Coffee' }] }] } })
})
