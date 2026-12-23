// load: only
// want: log ok
const { makeInMemoryStore } = require("@whiskeysockets/baileys"); const store = makeInMemoryStore({})
Object.keys(store.contacts); store.messages; store.chats.all?.(); console.log('ok')
