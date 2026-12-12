import assert from 'node:assert/strict'
import {setTimeout as delay} from 'node:timers/promises'

// Exercise the actual player clock with a silent, deterministic recording.
// No audio, credentials or calls to a household service.
export async function checkSinging(browser,origin){
 const ctx=await browser.newContext({viewport:{width:1100,height:800},locale:'zh-CN',serviceWorkers:'block',reducedMotion:'no-preference'})
 try{
  const state=await (await ctx.request.get(origin+'/api/state')).json()
  const player=state.rooms[0].player
  const unexpected=[]
  let reads=0
  Object.assign(player,{position:2000,playing:false})
  const lyrics={
   original:'[00:04.00]灯亮了\n[00:12.00]向前走\n[00:16.00]在雨里\n[00:21.00]最后一句',
   yrc:'[4000,8000](4000,200,0)灯(4600,1200,0)亮(5800,400,0)了\n[12000,3600](12000,1200,0)向(13200,1400,0)前(14600,1000,0)走',
  }
  await ctx.route('**/*',r=>{
   const u=new URL(r.request().url())
   if(r.request().method()!=='GET'||u.origin!==origin){unexpected.push(u.pathname);return r.abort()}
   if(u.pathname==='/api/state')return r.fulfill({json:state})
   if(u.pathname==='/api/lyrics'){reads++;return r.fulfill({json:lyrics})}
   return r.continue()
  })
  const p=await ctx.newPage()
  p.setDefaultTimeout(4500)
  p.on('pageerror',e=>unexpected.push(e.message))
  const el=s=>p.locator(s).first()
  const jump=async(ms,playing=false)=>{
   Object.assign(player,{position:ms,playing})
   const got=p.waitForResponse(r=>r.url()===origin+'/api/state')
   await p.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')))
   await got
   await p.waitForFunction(v=>Math.abs(+document.querySelector('#progress').value-v)<150,ms)
  }
  const fill=()=>el('.note-fill').evaluate(b=>parseFloat(b.style.getPropertyValue('--fill')))
  await p.goto(origin)
  await el('[data-line="0"] .lyric-rest').waitFor()
  const dots=await p.locator('.lyric-rest i').evaluateAll(nodes=>nodes.map(n=>Number(getComputedStyle(n).opacity)))
  assert.equal(dots.length,3)
  assert.ok(dots[0]>dots[1]&&dots[1]>dots[2])
  assert.ok(await el('[data-read=timing]').isHidden())
  await jump(5200)
  await el('.note-fill').filter({hasText:'亮'}).waitFor()
  assert.equal(await fill(),50,'long second word uses its own timestamps')
  assert.equal(await el('.sung').textContent(),'灯')
  await delay(125)
  assert.equal(await fill(),50,'paused song must freeze highlighting')
  await jump(4400)
  assert.equal(await p.locator('.sung').count(),1,'backward seeks must unpaint future words')
  assert.equal(await p.locator('.note-fill').count(),0,'short pause between words')
  await jump(9100)
  await el('[data-line="1"] .lyric-rest').waitFor()
  assert.equal(await p.locator('.singing,.note-fill,[data-line][aria-current]').count(),0)
  await p.setViewportSize({width:390,height:844})
  await jump(12000,true)
  await el('.note-fill').waitFor()
  const a=await fill()
  await p.waitForFunction(start=>parseFloat(document.querySelector('.note-fill')?.style.getPropertyValue('--fill'))>start+5,a)
  assert.equal(await p.locator('.lyric-rest').count(),0)
  await el('#hero .comments-btn').click()
  await el('.comments article').waitFor()
  await jump(18100)
  await el('[data-read=lyrics]').click()
  await el('[data-line="2"][aria-current]').waitFor()
  assert.equal(await p.locator('.singing').count(),0,'an untimed verse has no synthetic word progress')
  assert.equal(reads,1,'reading an interlude or a comment must not reload lyrics')
  await jump(5200)
  await el('.note-fill').waitFor()
  await p.emulateMedia({reducedMotion:'reduce'})
  await el('.note-fill').waitFor({state:'detached'})
  assert.equal(await p.locator('.sung').count(),2,'reduced motion highlights by word')
  assert.equal(await p.locator('.note-fill').count(),0)
  await jump(40000)
  assert.equal(await p.locator('.lyric-rest').count(),0,'no dots after last line')
  assert.deepEqual(unexpected,[])
 }finally{await ctx.close()}
}
