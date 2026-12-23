// A stand-in for the mail server and for Discord, for end-to-end tests of the
// notifications (e2e/README.md). No dependencies.
//
// An SMTP listener without TLS or login, and an HTTP listener for channel
// webhooks. Each letter and each post is one file in OUTBOX_DIR:
//   *-mail.txt  the headers as sent, a blank line, the decoded text
//   *-post.json {"path": "/api/webhooks/<id>", "body": …}
// The webhook token is neither logged nor written.
import { createServer as createHttp } from 'node:http';
import { rename, writeFile } from 'node:fs/promises';
import { createServer as createTcp } from 'node:net';
import path from 'node:path';

const dir = process.env['OUTBOX_DIR'] ?? '/out';
const smtpPort = Number(process.env['SMTP_PORT'] ?? 2525);
const httpPort = Number(process.env['HTTP_PORT'] ?? 9000);
const maxBytes = 1 << 20;

let count = 0;
/** Writes under another name first, so that a reader sees whole files only. */
async function keep(kind, text) {
  const name = `${Date.now()}-${String(++count).padStart(4, '0')}-${kind}`;
  await writeFile(path.join(dir, `.${name}`), text);
  await rename(path.join(dir, `.${name}`), path.join(dir, name));
  console.log(`kept ${name}`);
}

/** A letter as sent, with its base64 text decoded. */
function readable(data) {
  const end = data.indexOf('\r\n\r\n');
  const headers = data.slice(0, end);
  let body = data.slice(end + 4);
  if (/^Content-Transfer-Encoding:\s*base64/im.test(headers)) {
    body = Buffer.from(body, 'base64').toString('utf8');
  }
  return `${headers}\r\n\r\n${body}`.replaceAll('\r\n', '\n');
}

// Just enough of SMTP for one sender that keeps to it.
createTcp((socket) => {
  let buffer = '';
  let data = null; // the lines of a letter being received
  const say = (line) => socket.write(`${line}\r\n`);
  socket.setEncoding('utf8');
  socket.on('error', () => socket.destroy());
  socket.on('data', (chunk) => {
    buffer += chunk;
    if (buffer.length > maxBytes) return socket.destroy();
    for (let at = buffer.indexOf('\r\n'); at >= 0; at = buffer.indexOf('\r\n')) {
      const line = buffer.slice(0, at);
      buffer = buffer.slice(at + 2);
      if (data) {
        if (line !== '.') {
          data.push(line.startsWith('.') ? line.slice(1) : line);
          continue;
        }
        const letter = readable(data.join('\r\n'));
        data = null;
        keep('mail.txt', letter).then(
          () => say('250 OK'),
          (err) => {
            console.error(err.message);
            say('451 not kept');
          },
        );
        continue;
      }
      const verb = line.slice(0, 4).toUpperCase();
      if (verb === 'DATA') {
        data = [];
        say('354 go on');
      } else if (verb === 'QUIT') {
        say('221 bye');
        socket.end();
      } else if (['EHLO', 'HELO', 'MAIL', 'RCPT', 'RSET', 'NOOP'].includes(verb)) {
        say('250 OK');
      } else {
        say('502 not understood');
      }
    }
  });
  say('220 outbox-receiver');
}).listen(smtpPort, '127.0.0.1');

createHttp((req, res) => {
  const hook = /^\/api\/webhooks\/(\d+)\/[^/?]+$/.exec(req.url ?? '');
  if (req.method !== 'POST' || !hook) {
    res.writeHead(404).end();
    return;
  }
  const chunks = [];
  let size = 0;
  req.on('data', (chunk) => {
    size += chunk.length;
    if (size > maxBytes) return req.destroy();
    chunks.push(chunk);
  });
  req.on('end', async () => {
    try {
      const body = JSON.parse(Buffer.concat(chunks).toString('utf8'));
      await keep('post.json', JSON.stringify({ path: `/api/webhooks/${hook[1]}`, body }, null, 2));
      res.writeHead(204).end();
    } catch (err) {
      console.error(err.message);
      res.writeHead(500).end();
    }
  });
}).listen(httpPort, '127.0.0.1');

// As process 1 of a container it gets no default signal handling.
for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => process.exit(0));
console.log(`outbox-receiver: SMTP ${smtpPort}, HTTP ${httpPort}, into ${dir}`);
