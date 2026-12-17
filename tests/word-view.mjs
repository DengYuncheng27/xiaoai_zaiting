import assert from 'node:assert/strict'
import {pickDevice} from './device-picker.mjs'
import {setTimeout as delay} from 'node:timers/promises'

// Timings reproduce a short first sentence followed by a 4.108 s rest.
// Only synthetic text and loopback requests. Inspect the actual mask clock
// in the viewer, not the accessible list or the progress slider alone.
export async function checkWordView(browser,origin){
 const ctx=await browser.newContext({viewport:{width:1180,height:800},locale:'zh-CN',serviceWorkers:'block',reducedMotion:'no-preference'})
 try{
  const state=await (await ctx.request.get(origin+'/api/state')).json()
  state.demo=false
  const pl=state.rooms[0].player
  Object.assign(pl,{position:3900,playing:false})
  const issues=[],seeks=[]
  let community=0,release
  const waitForScore=new Promise(r=>release=r)
  const lines=[
   {at:1176,end:4753,text:'Lanterns glow',translation:'巷口的灯亮了',words:[
    {at:1176,end:1700,text:'Lan'},{at:1700,end:2050,text:'terns '},{at:3749,end:4753,text:'glow'}]},
   ...Array.from({length:19},(_,i)=>{
    const at=8861+i*5000
    const a='Street '+(i+1)+' in the evening ',b='after the summer rain'
    return {at,end:at+4450,text:a+b,translation:'入夜后街上的雨渐渐停了',words:[
     {at,end:at+2120,text:a},{at:at+2200,end:at+4450,text:b}]}
   })
  ]
  const original=lines.map((l,i)=>'['+Math.floor(l.at/60000)+':'+((i?l.at:1346)%60000/1000).toFixed(3)+']'+l.text).join('\n')
  let mode='community'
  await ctx.route('**/*',async r=>{
   const request=r.request(),u=new URL(request.url())
   if(u.origin!==origin){issues.push('external request');return r.abort()}
   if(u.pathname==='/api/state')return r.fulfill({json:state})
   if(u.pathname==='/api/action'){
    const body=request.postDataJSON()
    if(body.kind==='seek'){seeks.push(body.value);pl.position=body.value}
    else issues.push(body.kind)
    return r.fulfill({json:state})
   }
   if(u.pathname==='/api/lyrics/words'){
    community++
    await waitForScore
    return r.fulfill({json:mode==='community'?{lines,author:'example'}:{}})
   }
   if(u.pathname==='/api/lyrics'){
    if(mode==='native')return r.fulfill({json:{yrc:'[2000,4000](2000,300,0)灯(2700,3300,0)火\n[14000,2000](14000,300,0)轻(14300,1700,0)风'}})
    return r.fulfill({json:{original}})
   }
   return r.continue()
  })
  const p=await ctx.newPage()
  p.setDefaultTimeout(6000)
  p.on('pageerror',e=>issues.push(e.message))
  const jump=async(t,playing=false)=>{
   Object.assign(pl,{position:t,playing})
   const got=p.waitForResponse(r=>r.url()===origin+'/api/state')
   await p.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')))
   await got
   await p.waitForFunction(t=>Math.abs(+document.querySelector('#progress').value-t)<175,t)
  }
  const box=p.locator('#lyrics .lyric-lines')
  const viewer=async()=>{
   await p.locator('.lyric-lines.has-view').waitFor()
   return p.frames().find(f=>f.url()===origin+'/amll/viewer.html')
  }
  await p.goto(origin)
  await box.locator('[aria-current]').waitFor()
  assert.equal(await p.locator('.word-view,.singing').count(),0,'LRC is available without waiting, never invent timings')
  release()
  let f=await viewer()
  const mask=async time=>f.waitForFunction(time=>{
   const el=document.querySelector('[data-amll-role=line][class*="_active"]')
   return el?.getAnimations({subtree:true}).some(a=>a.id.startsWith('fade-word-')&&Math.abs(a.currentTime-time)<4)
  },time)
  await mask(3900-1176)
  await delay(210)
  await mask(3900-1176)
  await jump(5800)
  await f.waitForFunction(()=>{
   const dots=document.querySelector('[data-amll-role=interlude-dot-container]')
   return dots?.children.length===3&&parseFloat(dots.style.opacity)>.4&&!document.querySelector('[data-amll-role=line][class*="_active"]')
  })
  await jump(4100)
  await mask(4100-1176)
  await p.setViewportSize({width:390,height:844})
  await jump(49900)
  await mask(49900-48861)
  await p.locator('.lyric-lines.has-view').waitFor()
  // WebKit can briefly position the entire lyric block above the viewport
  // during a resize. Measure the gaps only once the phone layout is visible.
  await delay(180)
  const gaps=await (await f.waitForFunction(()=>{
   const active=document.querySelector('[data-amll-role="line"][class*="_active"]')?.getBoundingClientRect()
   if(!active||active.bottom<=0||active.bottom>=innerHeight)return false
   const rects=[...document.querySelectorAll('[data-amll-role=line-wrapper]')].map(el=>el.getBoundingClientRect())
    .filter(r=>r.height&&r.bottom>0&&r.top<innerHeight).sort((a,b)=>a.top-b.top)
   if(rects.length<3)return false
   return rects.slice(1).map((r,i)=>r.top-rects[i].bottom)
  })).jsonValue()
  assert.ok(gaps.length>=2&&gaps.every(d=>d>=-2),'bilingual rows overlap on a phone: '+gaps)
  await p.locator('.type-btn').click()
  await p.locator('[data-read=translate]').click()
  await f.waitForFunction(()=>![...document.querySelectorAll('[data-amll-role=translation]')].some(el=>el.textContent))
  await p.locator('[data-read=translate]').click()
  await p.locator('[data-read=size][data-size="1"]').click()
  await p.locator('[data-read=timing]').click()
  await p.locator('[data-read=earlier]').click()
  await mask(49900-48861+200)
  await p.locator('[data-read=speaker-later]').click()
  await mask(49900-48861+100)
  assert.equal(await p.locator('[data-read=timing] span').textContent(),'提前 0.1 秒')
  assert.ok(await p.locator('.time-row').evaluateAll(rows=>rows.length===2&&rows.every(row=>row.scrollWidth<=row.clientWidth+1)))
  await p.locator('[data-read=reset]').click()
  await mask(49900-48861-100)
  await p.keyboard.press('Escape')
  await p.locator('.lyric-options').waitFor({state:'hidden'})
  await f.locator('[data-amll-role=line][class*="_active"] [data-amll-role=main]:not([aria-hidden])').first().click()
  await p.waitForFunction(()=>+document.querySelector('#progress').value===48861)
  assert.deepEqual(seeks,[48861],'speaker delay must not trim the first syllable on seek')
  await p.locator('.type-btn').click()
  await p.locator('[data-read=timing]').click()
  await p.locator('[data-read=speaker-reset]').click()
  await p.keyboard.press('Escape')
  await jump(49400,true)
  await f.waitForFunction(()=>document.getAnimations().some(a=>a.id.startsWith('fade-word-')&&a.playState==='running'&&a.currentTime>650))
  await jump(49900)
  await mask(49900-48861)
  await p.locator('#hero .comments-btn').click()
  await jump(3900)
  await p.locator('[data-read=lyrics]').click()
  await mask(3900-1176)
  assert.equal(community,1)
  await p.emulateMedia({reducedMotion:'reduce'})
  await p.locator('.word-view').waitFor({state:'detached'})
  assert.equal(await box.locator('.sung').count(),3)
  await p.emulateMedia({reducedMotion:'no-preference'})
  f=await viewer()
  await mask(3900-1176)
  await p.locator('.type-btn').click()
  await p.locator('[data-read=community]').click()
  await p.locator('.word-view').waitFor({state:'detached'})
  await p.reload()
  await box.waitFor()
  assert.equal(community,1,'community preference is respected after a reload')
  mode='native'
  await p.evaluate(()=>localStorage.removeItem('zaiting:lyrics:community'))
  await p.reload()
  f=await viewer()
  await mask(3900-2000)
  await p.locator('.type-btn').click()
  await p.locator('[data-read=timing]').click()
  await p.locator('[data-read=speaker-earlier]').click()
  await mask(3900-2000+100)
  const roomId=state.rooms[0].id
  pl.current.song.id='928'
  await p.reload()
  f=await viewer()
  await mask(3900-2000+100)
  state.rooms[0].id='another-speaker'
  await p.reload()
  f=await viewer()
  await mask(3900-2000)
  state.rooms[0].id=roomId
  mode='plain'
  await p.reload()
  await box.locator('[aria-current]').waitFor()
  assert.equal(await p.locator('.word-view,.singing').count(),0)

  // Exercise the real LocalPlayer against the demo server's silent WAV.
  // Compare both clocks in a single frame, without an intervening IPC hop.
  mode='community'
  await p.addInitScript(()=>{
   const Audio=window.Audio
   window.Audio=class extends Audio{
    constructor(...args){super(...args);this.muted=true;window.testAudio=this}
   }
  })
  await p.reload()
  const action=id=>p.locator('[data-do="'+id+'"]:visible').first().click()
  await action('devices')
  await pickDevice(p,'local')
  await p.locator('.room[data-output="local"]').waitFor()
  await action('library')
  await p.locator('[data-category="liked"]').click()
  await p.locator('.catalog [data-all]').click()
  await p.locator('.catalog [data-all]:enabled').waitFor()
  await action('player')
  f=await viewer()
  assert.equal(await p.locator('[data-read=speaker-reset]').count(),0)
  await p.locator('#progress').fill('49000')
  await p.waitForFunction(()=>window.testAudio?.currentTime>49.1&&!window.testAudio.paused)
  const deltas=await p.evaluate(async()=>{
   const doc=document.querySelector('.word-view').contentDocument
   const values=[]
   for(let i=0;i<24;i++){
    await new Promise(requestAnimationFrame)
    const mask=doc.querySelector('[data-amll-role=line][class*="_active"]')
     ?.getAnimations({subtree:true}).find(a=>a.id.startsWith('fade-word-')&&a.playState==='running')
    if(mask)values.push(Math.round(Math.abs(mask.currentTime+48861-window.testAudio.currentTime*1000)))
   }
   return values.sort((a,b)=>a-b)
  })
  assert.ok(deltas.length>=12&&deltas[Math.floor(deltas.length/2)]<100,'local lyric clock drift (ms): '+deltas)
  console.log('OK: '+browser.browserType().name()+' local WAV and word mask, median '+deltas[Math.floor(deltas.length/2)]+' ms ('+deltas.length+' frames)')
  await action('toggle')
  await p.waitForFunction(()=>window.testAudio.paused)
  await mask(await p.evaluate(()=>Math.round(window.testAudio.currentTime*1000))-48861)
  assert.deepEqual(issues,[])
 }finally{await ctx.close()}
}
