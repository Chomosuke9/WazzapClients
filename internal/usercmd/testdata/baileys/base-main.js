// say: .ping
// want: send .*pong
const { default: makeWASocket, useMultiFileAuthState, DisconnectReason, fetchLatestBaileysVersion, makeInMemoryStore, jidDecode, proto, Browsers } = require("@whiskeysockets/baileys")
const pino = require('pino')
const { Boom } = require('@hapi/boom')
const fs = require('fs')
const readline = require("readline")
const question = (text) => { const rl = readline.createInterface({ input: process.stdin, output: process.stdout }); return new Promise((resolve) => { rl.question(text, resolve) }) }
const store = makeInMemoryStore({ logger: pino().child({ level: 'silent', stream: 'store' }) })
async function startBot() {
  const { state, saveCreds } = await useMultiFileAuthState('./session')
  const sock = makeWASocket({ logger: pino({ level: "silent" }), printQRInTerminal: false, auth: state, browser: ["Ubuntu", "Chrome", "20.0.04"] })
  if (!sock.authState.creds.registered) { const n = await question('Nomor: '); console.log(await sock.requestPairingCode(n)) }
  store.bind(sock.ev)
  sock.decodeJid = (jid) => { if (!jid) return jid; if (/:\d+@/gi.test(jid)) { let d = jidDecode(jid) || {}; return d.user && d.server && d.user + '@' + d.server || jid } else return jid }
  sock.public = true
  sock.ev.on('connection.update', async (update) => { const { connection, lastDisconnect } = update
    if (connection === 'close') { let reason = new Boom(lastDisconnect?.error)?.output.statusCode; if (reason === DisconnectReason.loggedOut) process.exit(); else startBot() } })
  sock.ev.on('creds.update', saveCreds)
  sock.ev.on('messages.upsert', async chatUpdate => { try {
    mek = chatUpdate.messages[0]
    if (!mek.message) return
    mek.message = (Object.keys(mek.message)[0] === 'ephemeralMessage') ? mek.message.ephemeralMessage.message : mek.message
    if (mek.key && mek.key.remoteJid === 'status@broadcast') return
    const body = mek.message.conversation || mek.message.extendedTextMessage?.text || ''
    if (body === '.ping') await sock.sendMessage(mek.key.remoteJid, { text: 'pong' }, { quoted: mek })
  } catch (err) { console.log(err) } })
  return sock
}
startBot()
