// event: vote
// want: ^log A 62822@s.whatsapp.net B 0$
const { default: makeWASocket, getAggregateVotesInPollMessage } = require("baileys")
const sock = makeWASocket({})
const poll = { pollCreationMessageV3: { name: "?", options: [{ optionName: "A" }, { optionName: "B" }] } }
sock.ev.on("messages.update", async (updates) => {
  for (const { key, update } of updates) if (update.pollUpdates && key.id === "POLL") {
    const [a, b] = getAggregateVotesInPollMessage({ message: poll, pollUpdates: update.pollUpdates })
    console.log(a.name, a.voters.join(), b.name, b.voters.length)
  }
})
