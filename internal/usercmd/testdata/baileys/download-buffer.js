// say: @image
// want: log saved
import fs from 'fs'
import makeWASocket, { downloadMediaMessage } from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { fs.writeFileSync('./a.jpg', await downloadMediaMessage(m, 'buffer', {})); console.log('saved') })
