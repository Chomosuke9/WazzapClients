// load: only
// want: log ok
class A { #x = 1; static y = 2; static { this.z = 3 } get x() { return this.#x } }
let a = null; a ??= 5; const o = { ...{ b: 1 } }; const [q, ...r] = [1, 2, 3]
if ('a1'.replace(/(?<=a)\d/, '') !== 'a' || [1, 2].at(-1) !== 2 || [1, 2, 3].findLast((v) => v < 3) !== 2) throw new Error('lib')
if ('2024-01'.match(/(?<y>\d+)-(?<m>\d+)/).groups.y !== '2024' || !/\p{L}/u.test('é') || 10n ** 2n !== 100n) throw new Error('re')
console.log('ok')
