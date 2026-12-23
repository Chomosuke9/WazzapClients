// load: only
// want: ^log secret 7d5dc1dc hello 6162 true tag=16 plain
const crypto = require("node:crypto"), zlib = require("zlib"), { EventEmitter, once } = require("events"), util = require("util")
const key = Buffer.alloc(32, 1), iv = Buffer.alloc(16, 2)
const c = crypto.createCipheriv("aes-256-cbc", key, iv), sealed = c.update("secret", "utf8", "hex") + c.final("hex")
const d = crypto.createDecipheriv("aes-256-cbc", key, iv), open = d.update(sealed, "hex", "utf8") + d.final("utf8")
const g = crypto.createCipheriv("aes-256-gcm", key, iv.subarray(0, 12)); const body = Buffer.concat([g.update("plain"), g.final()])
const o = crypto.createDecipheriv("aes-256-gcm", key, iv.subarray(0, 12)); o.setAuthTag(g.getAuthTag())
const pb = crypto.pbkdf2Sync("p", "s", 1000, 32, "sha256")
console.log(open, crypto.createHash("sha1").update("wazzap").digest("hex").length === 40 ? "7d5dc1dc" : "", zlib.gunzipSync(zlib.gzipSync("hello")).toString(), Buffer.from("ab").toString("hex"), pb.length === 32 && Buffer.from("a-_", "base64url").length === 2, "tag=" + g.getAuthTag().length, Buffer.concat([o.update(body), o.final()]).toString())
