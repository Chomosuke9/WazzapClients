// load: only
// want: log 10\.000 .*(Senin|Selasa|Rabu|Kamis|Jumat|Sabtu|Minggu)
console.log((10000).toLocaleString('id-ID'), new Date(0).toLocaleDateString('id-ID', { weekday: 'long', timeZone: 'Asia/Jakarta' }), new Intl.NumberFormat('id-ID').format(10000))
