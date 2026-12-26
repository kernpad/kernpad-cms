// Minimal SMTP sink for local end-to-end tests. Accepts any client, stores
// messages to data/smtp-sink.log. Not for production use.
const net = require('net')
const fs = require('fs')
const path = require('path')

const port = Number(process.argv[2] || 2525)
const logFile = path.join(__dirname, '..', 'data', 'smtp-sink.log')
fs.mkdirSync(path.dirname(logFile), { recursive: true })

const server = net.createServer((sock) => {
  let buf = ''
  let inData = false
  let msg = ''
  sock.write('220 sink.local ESMTP\r\n')
  sock.on('data', (chunk) => {
    buf += chunk.toString('utf8')
    let idx
    while ((idx = buf.indexOf('\r\n')) >= 0) {
      const line = buf.slice(0, idx)
      buf = buf.slice(idx + 2)
      if (inData) {
        if (line === '.') {
          inData = false
          sock.write('250 OK queued\r\n')
          fs.appendFileSync(logFile, msg + '\r\n', 'utf8')
          msg = ''
        } else {
          msg += line.replace(/^\./, '') + '\r\n'
        }
        continue
      }
      const cmd = line.slice(0, 4).toUpperCase()
      if (cmd === 'EHLO') sock.write('250-sink.local\r\n250-AUTH PLAIN LOGIN\r\n250 8BITMIME\r\n')
      else if (cmd === 'HELO') sock.write('250 sink.local\r\n')
      else if (cmd === 'AUTH') sock.write('235 OK\r\n')
      else if (cmd === 'MAIL') sock.write('250 OK\r\n')
      else if (cmd === 'RCPT') sock.write('250 OK\r\n')
      else if (cmd === 'DATA') { inData = true; sock.write('354 End with .\r\n') }
      else if (cmd === 'QUIT') { sock.write('221 Bye\r\n'); sock.end() }
      else if (cmd === 'RSET') sock.write('250 OK\r\n')
      else if (cmd === 'NOOP') sock.write('250 OK\r\n')
      else sock.write('250 OK\r\n')
    }
  })
  sock.on('error', () => {})
})
server.listen(port, '127.0.0.1', () => console.log('smtp sink on ' + port + ' -> ' + logFile))
