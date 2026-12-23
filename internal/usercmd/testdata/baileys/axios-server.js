// load: only
// want: ^log ok 200 q=1 b=\{"x":1\} form=file:hi\.txt:hi 404 stream=11 timeout
const http = require("http"), axios = require("axios"), FormData = require("form-data"), express = require("express")
const app = express()
app.use(express.json())
app.get("/q", (req, res) => res.json({ q: req.query.a }))
app.post("/b", (req, res) => res.send(req.body))
app.post("/f", async (req, res) => { const b = []; for await (const c of req) b.push(c); const t = Buffer.concat(b).toString(); res.send(/name="(\w+)"; filename="([^"]+)"[\s\S]*?\r\n\r\n(\w+)/.exec(t).slice(1).join(":")) })
app.get("/slow", () => {})
app.get("/text/:n", (req, res) => res.type("txt").send("hello " + req.params.n))
const server = app.listen(0, "127.0.0.1", async () => {
  const api = axios.create({ baseURL: "http://127.0.0.1:" + server.address().port, timeout: 5000 })
  const a = await api.get("/q", { params: { a: 1 } }), b = await api.post("/b", { x: 1 })
  const f = new FormData(); f.append("file", Buffer.from("hi"), "hi.txt")
  const c = await api.post("/f", f, { headers: f.getHeaders() })
  const d = await api.get("/none").catch((e) => e.response.status)
  const s = await axios({ url: api.defaults.baseURL + "/text/world", responseType: "stream" })
  let n = 0; for await (const x of s.data) n += x.length
  const t = await api.get("/slow", { timeout: 100 }).catch((e) => (e.code === "ECONNABORTED" ? "timeout" : e.message))
  console.log("ok", a.status, "q=" + a.data.q, "b=" + JSON.stringify(b.data), "form=" + c.data, d, "stream=" + n, t)
  server.close()
})
