// event: join
// want: send .*Welcome
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('group-participants.update', async ({ id, participants, action }) => {
  if (action === 'add') await sock.sendMessage(id, { text: 'Welcome @' + (participants[0].id ?? participants[0]).split('@')[0], mentions: [participants[0].id ?? participants[0]] })
})
