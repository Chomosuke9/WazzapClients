// say: go
// want: log ok
import makeWASocket from 'baileys'
import fs from 'fs'
fs.writeFileSync('a.jpg', Buffer.from('/9j/4AAQSkZJRgABAQ==', 'base64')); fs.writeFileSync('v.mp4', 'x'); fs.writeFileSync('v.ogg', 'OggSxxxxxxxxxxxxxxxx'); fs.writeFileSync('d.pdf', '%PDF')
const sock = makeWASocket({})
sock.ev.on('messages.upsert', async ({ messages: [m] }) => { const jid = m.key.remoteJid
  await sock.sendMessage(jid, { image: { url: './a.jpg' }, caption: 'hello' })
  await sock.sendMessage(jid, { video: fs.readFileSync('v.mp4'), caption: 'x', gifPlayback: true })
  await sock.sendMessage(jid, { document: { url: './d.pdf' }, mimetype: 'application/pdf', fileName: 'report.pdf' })
  await sock.sendMessage(jid, { audio: { url: './v.ogg' }, mimetype: 'audio/ogg; codecs=opus', ptt: true })
  await sock.sendMessage(jid, { sticker: Buffer.from('UklGRhIAAABXRUJQVlA4TAYAAAAvQWxvAGs=', 'base64') })
  console.log('ok') })
