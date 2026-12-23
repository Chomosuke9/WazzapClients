// load: only
// want: log ok
import makeWASocket from 'baileys'
const sock = makeWASocket({})
const need = ['profilePictureUrl','updateProfilePicture','removeProfilePicture','updateProfileStatus','updateProfileName','fetchStatus','getBusinessProfile','updateBlockStatus','fetchBlocklist']
const miss = need.filter((n) => typeof sock[n] !== 'function'); if (miss.length) throw new Error('missing ' + miss.join(', '))
console.log('ok')
