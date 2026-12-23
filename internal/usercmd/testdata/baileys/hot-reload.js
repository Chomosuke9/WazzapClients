// load: only
// file: handler.js = module.exports = () => "one"
// want: ^log one two
const fs = require("fs"), path = require("path")
const a = require("./handler")()
fs.writeFileSync(path.join(__dirname, "handler.js"), 'module.exports = () => "two"')
delete require.cache[require.resolve("./handler.js")]
console.log(a, require("./handler")())
