// load: only
// want: log ok
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ev.on('call', async (calls) => { for (const c of calls) if (c.status === 'offer') await sock.rejectCall(c.id, c.from) })
if (typeof sock.rejectCall !== 'function') throw new Error('sock.rejectCall is ' + typeof sock.rejectCall)
console.log('ok')
