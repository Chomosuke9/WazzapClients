// load: only
// want: ^log Kamis, 24 Desember 2026 07\.05\.09 WIB \| 2 hari yang lalu \| 24/12/2026, 07\.05\.09 \| 31 \| 1d 2h \| 2026-12-24T00:00:00\+07:00 \| Rp\s15\.000 \| siang
const moment = require("moment-timezone")
moment.locale("id")
const t = moment.tz("2026-12-24T00:05:09Z", "Asia/Jakarta")
const d = moment.duration(26 * 3600e3)
console.log([t.format("dddd, D MMMM YYYY HH.mm.ss z"), moment.duration(moment(t).subtract(2, "days").diff(t)).humanize(true), t.toDate().toLocaleString("id-ID", { timeZone: "Asia/Jakarta" }),
  t.clone().endOf("month").date(), `${d.days()}d ${d.hours()}h`, t.clone().startOf("day").format(), (15000).toLocaleString("id-ID", { style: "currency", currency: "IDR", minimumFractionDigits: 0 }), t.clone().hour(12).format("A")].join(" | "))
