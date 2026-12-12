'use strict'
const assert = require('node:assert/strict')
const {once} = require('node:events')
const test = require('node:test')
const createProxy = require('./server.cjs')

// Stub the upstream Koa router. No platform account or npm install is needed.
test('QQ proxy permits one heart change or one playlist addition', async t => {
  const routed = []
  const app = {
    middleware: [],
    callback() {
      const [guard] = this.middleware
      return async (req, res) => {
        const ctx = {method: req.method, path: req.url.split('?')[0], request: {}, req}
        await guard(ctx, () => {
          routed.push([ctx.path, ctx.request.body])
          ctx.status = 200
        })
        res.writeHead(ctx.status)
        res.end()
      }
    },
  }
  const server = createProxy(app)
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  t.after(() => server.close())
  const base = 'http://127.0.0.1:' + server.address().port
  const headers = {'x-zaiting-qq': '1', 'x-qq-session': 'mock', 'content-type': 'application/json'}
  async function send(path, body, extra) {
    const res = await fetch(base + path, {
      headers: {...headers, ...extra},
      method: body === undefined ? 'GET' : 'POST',
      body: typeof body === 'string' ? body : JSON.stringify(body),
    })
    await res.text()
    return res.status
  }
  const heart = '/user/song/like'
  const tracks = '/user/playlist/tracks'
  const status = '/user/subscription-status'
  const song = {id: 42, type: 0}
  const like = {song: {...song, mid: '0039MnYb0qxYhV'}, liked: false}
  const add = {tid: '123', op: 'add', songs: [song]}
  assert.equal(await send(status + '?type=song&ids=' + like.song.mid), 200)
  assert.equal(await send(heart, like), 200)
  assert.equal(await send(tracks, add), 200)
  assert.equal(await send(tracks, {...add, op: 'del'}), 400)
  assert.equal(await send(tracks, {...add, songs: [song, song]}), 400)
  assert.equal(await send(tracks, 'bad JSON'), 400)
  for (const extra of [
    {'x-zaiting-qq': ''}, {'x-qq-session': ''}, {'content-type': 'text/plain'},
    {origin: 'https://example.invalid'}, {cookie: 'abc=1'}, {'content-encoding': 'gzip'},
  ]) {
    assert.equal(await send(tracks, add, extra), 404)
  }
  assert.equal(await send(heart), 404)
  assert.equal(await send(tracks, 'x'.repeat(513)), 404)
  assert.equal(await send(tracks + '?op=del', add), 404)
  assert.equal(await send('/user/playlist/delete', add), 404)
  assert.equal(await send('/user/song/like/batch', like), 404)
  assert.deepEqual(routed, [[status, undefined], [heart, like], [tracks, add]])
})
