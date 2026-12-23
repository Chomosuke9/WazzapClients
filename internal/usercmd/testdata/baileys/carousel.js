// say: go
// want: payload .*carouselMessage
const { default: makeWASocket } = require('baileys')
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages }) => {
  await sock.sendMessage(messages[0].key.remoteJid, { interactive: { body: 'Our picks', carousel: { cards: [
    { header: { image: Buffer.from('/9j/4AAQSkZJRgABAQ==', 'base64') }, body: 'Blue mug', buttons: [{ type: 'quick_reply', id: 'mug_blue', text: 'I want this' }] },
    { header: { image: Buffer.from('/9j/4AAQSkZJRgABAQ==', 'base64') }, body: 'Red mug', buttons: [{ type: 'cta_url', text: 'Details', url: 'https://example.com/red' }] } ] } } })
})
