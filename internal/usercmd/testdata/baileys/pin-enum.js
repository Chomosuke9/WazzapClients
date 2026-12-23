// load: only
// want: log 1 2
import { proto } from 'baileys'
console.log(proto.PinInChat.Type.PIN_FOR_ALL, proto.PinInChat.Type.UNPIN_FOR_ALL)
