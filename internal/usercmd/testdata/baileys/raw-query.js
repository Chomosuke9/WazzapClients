// load: only
// want: log ok
import makeWASocket from 'baileys'
const sock = makeWASocket({})
sock.ws.on('CB:edge_routing', () => {})
const miss = ['query','sendNode','generateMessageTag'].filter((n) => typeof sock[n] !== 'function'); if (miss.length) throw new Error('missing ' + miss.join(', '))
console.log('ok')
