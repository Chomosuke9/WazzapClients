// load: only
// file: node_modules/chalk/index.js = module.exports = "mine"
// want: ^log new:default esm:7 mine data 3
const fs = require("fs")
const put = (f, s) => { fs.mkdirSync(f.replace(/\/[^/]+$/, ""), { recursive: true }); fs.writeFileSync(f, s) }
put("node_modules/newer/package.json", JSON.stringify({ name: "newer", type: "module", exports: { ".": { types: "./x.d.ts", import: "./lib/main.mjs" } } }))
put("node_modules/newer/lib/main.mjs", 'import { n } from "./n.js"\nexport default function f() { return "default" }\nexport const seven = n + 1')
put("node_modules/newer/lib/n.js", "export const n = 6")
put("lib/data.json", '{"n":3}')
put("lib/index.js", "module.exports = require('./data').n")
const { default: f, seven } = require("newer")
console.log("new:" + f(), "esm:" + seven, require("chalk"), "data", require("./lib"))
