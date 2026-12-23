// say: ping
// want: send .*pong
import makeWASocket, { DisconnectReason, isLidUser, isPnUser, normalizeMessageContent, useMultiFileAuthState } from 'baileys'
import { Boom } from '@hapi/boom'
import qrcode from 'qrcode-terminal'
async function main() {
    const { state, saveCreds } = await useMultiFileAuthState('auth_info_baileys')
    const sock = makeWASocket({ auth: state, autoConnect: false })
    sock.ev.on('creds.update', saveCreds)
    sock.ev.on('connection.update', ({ connection, lastDisconnect, qr }) => {
        if (qr) qrcode.generate(qr, { small: true })
        if (connection === 'open') console.log('opened connection')
    })
    sock.ev.on('messages.upsert', async ({ messages, type }) => {
        if (type !== 'notify') return
        for (const m of messages) {
            const jid = m.key.remoteJid
            const isDirectChat = !!jid && (isPnUser(jid) || isLidUser(jid))
            if (!isDirectChat || m.key.fromMe) continue
            const content = normalizeMessageContent(m.message)
            const text = content?.conversation ?? content?.extendedTextMessage?.text
            if (text?.toLowerCase() !== 'ping') continue
            try { await sock.sendMessage(jid, { text: 'pong' }) } catch (error) { console.error('could not reply:', error) }
        }
    })
    await sock.connect()
}
main().catch(error => console.error('could not connect:', error))
