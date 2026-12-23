// load: only
// want: log ok
import makeWASocket, { getAggregateVotesInPollMessage } from 'baileys'
if (typeof getAggregateVotesInPollMessage !== 'function') throw new Error('getAggregateVotesInPollMessage is ' + typeof getAggregateVotesInPollMessage)
console.log('ok')
