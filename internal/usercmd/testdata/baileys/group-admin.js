// load: only
// want: log ok
import makeWASocket from 'baileys'
const sock = makeWASocket({})
const need = ['groupMetadata','groupParticipantsUpdate','groupSettingUpdate','groupUpdateSubject','groupUpdateDescription','groupInviteCode','groupRevokeInvite','groupLeave','groupCreate','groupAcceptInvite','groupGetInviteInfo','groupRequestParticipantsList','groupRequestParticipantsUpdate','groupToggleEphemeral','groupMemberAddMode','groupJoinApprovalMode']
const miss = need.filter((n) => typeof sock[n] !== 'function'); if (miss.length) throw new Error('missing ' + miss.join(', '))
console.log('ok')
