// say: @image
// want: log saved
import { createWriteStream, statSync } from 'fs'
import { pipeline } from 'stream/promises'
import makeWASocket, { downloadMediaMessage, extractMessageContent, getContentType } from 'baileys'
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages }) => { for (const m of messages) {
  const t = getContentType(extractMessageContent(m.message))
  if (t === 'imageMessage') { await pipeline(await downloadMediaMessage(m, 'stream', {}, { reuploadRequest: sock.updateMediaMessage }), createWriteStream('./my-download.jpeg')); console.log('saved') }
} })
