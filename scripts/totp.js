const crypto = require('crypto')
const secret = process.argv[2].replace(/\s+/g, '').toUpperCase()
const b32 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
let bits = ''
for (const ch of secret) {
  const v = b32.indexOf(ch)
  if (v < 0) throw new Error('bad char ' + ch)
  bits += v.toString(2).padStart(5, '0')
}
const bytes = []
for (let i = 0; i + 8 <= bits.length; i += 8) bytes.push(parseInt(bits.slice(i, i + 8), 2))
const key = Buffer.from(bytes)
const counter = Math.floor(Date.now() / 1000 / 30)
const buf = Buffer.alloc(8)
buf.writeUInt32BE(Math.floor(counter / 2 ** 32), 0)
buf.writeUInt32BE(counter % 2 ** 32, 4)
const h = crypto.createHmac('sha1', key).update(buf).digest()
const off = h[h.length - 1] & 0xf
const code = ((h.readUInt32BE(off) & 0x7fffffff) % 1000000).toString().padStart(6, '0')
console.log(code)
