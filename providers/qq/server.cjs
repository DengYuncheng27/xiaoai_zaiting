// Private companion to Zaiting. Only the Go server speaks to this process.
// The only library writes are one heart change or one addition to an owned list.
'use strict'
const fs = require('node:fs')
const http = require('node:http')
const path = require('node:path')
const crypto = require('node:crypto')
const {json} = require('node:stream/consumers')

const paths = new Set([
  '/login/qr/key', '/login/qr/create', '/login/qr/check', '/login/qr/cancel',
  '/login/status', '/logout', '/user/vip', '/user/playlist', '/user/liked-songs',
  '/user/playlist-detail', '/user/daily-songs', '/search', '/getSongInfo',
  '/getLyric', '/singer/songs', '/getSongListDetail', '/comment/list', '/user/subscription-status',
])

// The upstream tracks endpoint also supports deletions and batches. Check
// the single bounded JSON payload before Koa routes it, then reuse that body.
async function singleEdit(ctx, next) {
  if (ctx.method !== 'POST') return next()
  let body
  try {
    body = await json(ctx.req)
  } catch {
    ctx.status = 400
    return
  }
  if (ctx.path === '/user/playlist/tracks' &&
      (body?.op !== 'add' || !Array.isArray(body.songs) || body.songs.length !== 1)) {
    ctx.status = 400
    return
  }
  ctx.disableBodyParser = true
  ctx.request.body = body
  return next()
}

function createProxy(app) {
  app.middleware.unshift(singleEdit)
  const route = app.callback()
  return http.createServer((req, res) => {
    const name = req.url.split('?', 1)[0]
    const read = req.method === 'GET' && (paths.has(name) || /^\/getMusicPlay\/[a-zA-Z0-9]{1,64}$/.test(name))
    const write = req.method === 'POST' &&
      (req.url === '/user/song/like' || req.url === '/user/playlist/tracks') &&
      req.headers['x-qq-session'] && req.headers['content-type'] === 'application/json' &&
      !req.headers['content-encoding'] && Number(req.headers['content-length']) > 0 &&
      Number(req.headers['content-length']) <= 512
    if ((!read && !write) || req.headers.origin || req.headers.cookie || req.headers['x-zaiting-qq'] !== '1') {
      res.writeHead(404)
      return res.end()
    }
    route(req, res)
  })
}

module.exports = createProxy
if (require.main === module) {
  process.umask(0o077)
  const dir = path.resolve(process.env.ZAITING_QQ_STATE || '/state')
  fs.mkdirSync(dir, {recursive: true, mode: 0o700})
  const secretPath = path.join(dir, 'secret')
  try {
    fs.writeFileSync(secretPath, crypto.randomBytes(32).toString('hex'), {flag: 'wx', mode: 0o600})
  } catch (e) {
    if (e.code !== 'EEXIST') throw e
  }
  process.env.QQ_SESSION_SECRET = fs.readFileSync(secretPath, 'utf8').trim()
  if (process.env.QQ_SESSION_SECRET.length < 32) throw Error('Invalid QQ service key')
  process.env.QQ_AUTH_STATE_PATH = path.join(dir, 'device.json')
  process.env.QQ_AUTH_SESSION_PATH = path.join(dir, 'sessions.json')
  // The pinned upstream package exports its Koa app without binding its own
  // public listener or checking npm for updates in this mode.
  process.env.NODE_ENV = 'test'
  process.env.LOG_LEVEL = 'silent'
  const {default: app, server} = require('@yakult-green-tea/qq-music-api')
  if (server) throw Error('Incompatible QQ service')
  app.silent = true
  createProxy(app).listen(Number(process.env.PORT || 3200), process.env.ZAITING_QQ_BIND || '127.0.0.1')
}
