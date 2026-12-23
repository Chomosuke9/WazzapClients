// load: only
// want: ^log tick v undefined true
const cron = require("node-cron"), NodeCache = require("node-cache"), chalk = require("chalk"), fs = require("fs")
const cache = new NodeCache({ stdTTL: 0.05 })
cache.set("k", "v")
const first = cache.get("k")
if (chalk.bold.hex("#fff")("x") !== "x" || chalk.green.bold("a", "b") !== "a b") throw new Error("chalk")
const job = cron.schedule("* * * * * *", () => { job.stop(); console.log("tick", first, cache.get("k"), cron.validate("*/5 * * * *")) }, { timezone: "Asia/Jakarta" })
