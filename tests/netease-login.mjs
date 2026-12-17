// Standalone browser regression for QR + manual verification. Only the
// temporary home process and its isolated, loopback widget page are real.
// No request reaches NetEase and no live home data or speaker is used.
import assert from 'node:assert/strict'
import {spawn} from 'node:child_process'
import {mkdtempSync,mkdirSync,rmSync} from 'node:fs'
import {createRequire} from 'node:module'
import {createServer} from 'node:net'
import {resolve} from 'node:path'
import {setTimeout as delay} from 'node:timers/promises'
const {chromium,webkit}=createRequire(import.meta.url)('playwright')
const addr=await new Promise(resolve=>{
  const s=createServer()
  s.listen(0,'127.0.0.1',()=>{
    const addr='127.0.0.1:'+s.address().port
    s.close(()=>resolve(addr))
  })
})
const origin='http://'+addr
mkdirSync('.local',{recursive:true})
const dir=mkdtempSync(resolve('.local/qr-test-'))
const bin=process.env.ZAITING_BINARY||resolve('.local/zaiting'+(process.platform==='win32'?'.exe':''))
const child=spawn(bin,['-listen',addr,'-origin',origin,'-mode','home','-data',dir],{windowsHide:true,stdio:'ignore'})
try{
  let verification
  for(let i=0;i<100;i++){
    try{
      const res=await fetch(origin+'/api/health')
      verification=res.headers.get('content-security-policy').match(/frame-src 'self' (http:\/\/127\.0\.0\.1:\d+)/)?.[1]
      break
    }catch{await delay(50)}
  }
  assert.ok(verification)
  for(const engine of [chromium,...(process.env.ZAITING_WEBKIT==='1'?[webkit]:[])]){
    const browser=await engine.launch({headless:true,...(engine===chromium?{
      executablePath:process.env.CHROMIUM_PATH||undefined,
      args:['--disable-background-networking','--disable-extensions','--disable-sync','--mute-audio']
    }:{})})
    try{
      const p=await browser.newPage({viewport:{width:360,height:740},locale:'zh-CN',serviceWorkers:'block'})
      p.setDefaultTimeout(7000)
      let id,loads=0,checks=0,cancels=0
      const errors=[]
      p.on('pageerror',err=>errors.push(err.message))
      await p.route('**/*',async route=>{
        const req=route.request(),url=new URL(req.url())
        if(req.url()==='https://cstaticdun.126.net/load.min.js'){
          loads++
          assert.equal(req.frame().url(),verification+'/music-verification')
          return route.fulfill({contentType:'application/javascript',body:`
            window.initNECaptcha=(opts,ready)=>ready({popUp(){
              const btn=document.createElement('button')
              btn.textContent='模拟手动完成'
              btn.onclick=()=>opts.onVerify(null,{validate:'valid:./%+&=data'})
              document.body.append(btn)
            }})`})
        }
        if(url.origin===verification && url.pathname==='/music-verification')return route.continue()
        if(url.origin!==origin)return route.abort()
        if(url.pathname.startsWith('/api/music/')){
          const body=req.postDataJSON()
          if(url.pathname.endsWith('/start')){
            assert.match(body.id,/^[a-f0-9]{32}$/)
            assert.notEqual(id,body.id)
            id=body.id
            return route.fulfill({contentType:'image/png',body:Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=','base64')})
          }
          assert.equal(body.id,id)
          if(url.pathname.endsWith('/cancel')){
            cancels++
            return route.fulfill({json:{ok:true}})
          }
          checks++
          if(body.proof===undefined)return route.fulfill({json:{state:'verification',verification}})
          assert.equal(body.proof,'valid:./%+&=data')
          return route.fulfill({json:{state:'done'}})
        }
        return route.continue()
      })
      await p.goto(origin)
      await p.locator('.welcome-box').waitFor()
      const open=()=>p.evaluate(async()=>{
        const {neteaseLogin}=await import('/netease-login.js')
        neteaseLogin(()=>{document.body.dataset.finished='true'})
      })
      await open()
      await p.locator('#qrpic img').waitFor()
      await p.locator('#sheet .close').click()
      for(let i=0;i<50&&!cancels;i++)await delay(20)
      assert.equal(cancels,1)
      await open()
      await p.locator('#qr-open').waitFor()
      assert.equal(loads,0)
      await p.locator('#qr-open').click()
      const f=p.frameLocator('iframe[title="网易易盾安全验证"]')
      await f.getByRole('button',{name:'模拟手动完成'}).waitFor()
      await p.evaluate(()=>window.postMessage({kind:'music-verification',status:'complete',proof:'wrong'},location.origin))
      await f.getByRole('button',{name:'模拟手动完成'}).click()
      await p.locator('body[data-finished=true]').waitFor()
      assert.deepEqual(errors,[])
      assert.equal(checks,2)
      assert.equal(loads,1)
      assert.equal(cancels,1)
      console.log('OK',engine.name(),'QR, cancellation and isolated verification')
    }finally{await browser.close()}
  }
}finally{
  if(child.exitCode===null){
    const ended=new Promise(resolve=>child.once('exit',resolve))
    child.kill()
    await ended
  }
  rmSync(dir,{recursive:true,force:true})
}
