import assert from 'node:assert/strict'
import {pickDevice} from './device-picker.mjs'

// A separate silent demo keeps the second controller and its reservations
// entirely independent of the other transport tests.
export async function checkRadio(browser,origin,root){
 const ctx=await browser.newContext({viewport:{width:1280,height:820},locale:'zh-CN',reducedMotion:'reduce',serviceWorkers:'block'})
 try{
  await ctx.route('**/*',r=>new URL(r.request().url()).origin===origin?r.continue():r.abort())
  const p=await ctx.newPage(),other=await ctx.newPage()
  const errors=[],writes=[]
  for(const page of [p,other]){
   page.setDefaultTimeout(6500)
   page.on('pageerror',e=>errors.push(e.message))
  }
  await p.bringToFront()
  p.on('request',r=>{if(r.method()==='POST')writes.push(r.postDataJSON())})
  const snapshot=()=>p.evaluate(async()=>await (await fetch('/api/queue?room=living')).json())
  const show=()=>p.locator('[data-category=mix]').click()
  const action=kind=>p.locator('[data-radio-play='+kind+']:enabled')
  const output=async id=>{
   await p.locator('.utilities .room').click()
   await pickDevice(p,id)
   await p.locator('.room[data-output="'+id+'"]').waitFor()
  }
  const checkStation=async active=>{
   assert.equal(await p.locator('.station [data-do=queue],.station [data-do=devices]').count(),0)
   assert.doesNotMatch(await p.locator('.station').innerText(),/查看队列|待播|客厅|书房/)
   assert.equal(await p.locator('[data-radio-new]').isVisible(),active)
   assert.equal(await p.locator('.station-controls button:visible').count(),active?2:1)
  }
  const shot=async name=>{
   await p.locator('.station-set img,#dock img').evaluateAll(imgs=>Promise.all(imgs.map(img=>img.decode())))
   await p.screenshot({path:root+'/'+name+'.png'})
  }
  await p.goto(origin+'/#radio')
  await action('start').waitFor()
  await checkStation(false)
  assert.equal(await p.locator('[data-category=mix]').getAttribute('aria-current'),'true')
  assert.ok(await p.evaluate(async()=>(await (await fetch('/api/health')).json()).demo))
  const before=await snapshot()
  await shot('radio-desktop')
  for(const width of [1440,1024,821,712,710,600,526,440,390,360,320,300]){
   await p.setViewportSize({width,height:width<=440?760:790})
   const ok=await p.evaluate(()=>{
    const bounds=sel=>document.querySelector(sel).getBoundingClientRect()
    const a=bounds('.station-controls'),set=bounds('.station-set'),panel=bounds('.station-scene')
    return document.documentElement.scrollWidth<=innerWidth+1&&
     ['.categories','.station','.catalog','.station-scene','.station-controls'].every(sel=>{
      const el=document.querySelector(sel)
      return el.scrollWidth<=el.clientWidth+1
     })&&a.right<=panel.right&&a.bottom<=panel.bottom&&(a.right<=set.left+4||a.top>=set.bottom-12)
   })
   assert.ok(ok,'radio layout at '+width)
   if(width===390)await shot('radio-mobile')
  }
  await p.setViewportSize({width:1180,height:810})
  await p.locator('[data-category=daily]').click()
  await p.locator('.catalog .track').first().waitFor()
  await show()
  await show()
  for(const text of ['随便放点音乐','下一首播放成都','播完这首就停']){
   await p.locator('[data-phrase="'+text+'"]').click()
   assert.equal(await p.locator('#keyword').inputValue(),text)
   assert.ok(await p.locator('.send-phrase').isVisible())
   await p.keyboard.press('Escape')
   await action('start').waitFor()
  }
  await output('study')
  await output('living')
  assert.deepEqual(writes,[],'navigation, phrases and output changes must be silent')
  assert.deepEqual(await snapshot(),before,'browsing changed a paused queue')
  await action('start').click()
  await action('pause').waitFor()
  assert.equal(writes.length,1)
  assert.equal(writes[0].source,'mix')
  assert.equal(writes[0].room,'living')
  const mix=await snapshot()
  assert.equal(mix.queue.next.length,9)
  await checkStation(true)
  assert.ok((await p.locator('.station-caption').textContent()).includes(mix.queue.current.song.title))
  await p.locator('[data-category=recent]').click()
  await show()
  assert.equal(writes.length,1)
  await action('pause').click()
  await action('resume').waitFor()
  await checkStation(true)
  await output('study')
  await action('start').waitFor()
  await output('living')
  await action('resume').click()
  await action('pause').waitFor()
  assert.equal((await snapshot()).revision,mix.revision)
  assert.deepEqual(writes.map(x=>x.kind),['start','pause','resume'])
  await p.locator('#dock [data-do=queue]').click()
  await p.locator('#up-next .mix-reason').first().waitFor()
  await p.keyboard.press('Escape')
  // Another controller sends a phrase through the real command parser.
  await other.bringToFront()
  await other.goto(origin+'/#radio')
  await other.locator('[data-phrase="下一首播放成都"]').click()
  // The sample mix may already include 成都. Pick a track outside both demo
  // source lists so the booking always increases the upcoming count.
  await other.locator('#keyword').fill('下一首播放夜曲')
  await other.locator('.send-phrase').click()
  await other.locator('.station').waitFor()
  await p.bringToFront()
  await p.locator('#dock [data-do=queue][aria-label*="待播 10 首"]').waitFor()
  await checkStation(true)
  await p.locator('#dock [data-do=queue]').click()
  await p.locator('#up-next .song-info b').first().filter({hasText:'夜曲'}).waitFor()
  await p.keyboard.press('Escape')
  await p.locator('[data-phrase="随便放点音乐"]').click()
  await p.keyboard.press('Escape')
  await action('pause').waitFor()
  const reserved=await snapshot()
  assert.equal(reserved.queue.next[0].song.title,'夜曲')
  assert.equal(writes.length,3)
  await p.mouse.move(0,0)
  await shot('radio-active')
  for(const width of [1280,960,820,712,670,600,540,480,390,320,300]){
   await p.setViewportSize({width,height:780})
   await checkStation(true)
   const fits=await p.locator('.station-controls').evaluate(controls=>{
    const box=controls.getBoundingClientRect()
    const art=document.querySelector('.station-set').getBoundingClientRect()
    return controls.scrollWidth<=controls.clientWidth+1&&(box.right<=art.left+4||box.top>=art.bottom-12)
   })
   assert.ok(fits,'active station layout at '+width)
   if(width===390)await shot('radio-active-mobile')
  }
  await p.setViewportSize({width:1180,height:810})
  await p.locator('[data-radio-new]').click()
  await action('pause').waitFor()
  assert.equal(writes.at(-1).source,'mix')
  assert.ok((await snapshot()).revision>reserved.revision)
  await p.goBack()
  await p.locator('#hero').waitFor()
  // A voice command can name another service without changing the
  // household preference. Only return synthetic metadata to this page.
  const total=writes.length
  let station='qq'
  await p.route('**/api/state',async r=>{
   const response=await r.fetch(),s=await response.json()
   s.platforms=['netease','qq'].map((id,i)=>({id,label:i?'QQ 音乐':'网易云音乐',linked:true,linked_ms:1}))
   s.defaultProvider='netease'
   const speaker=s.rooms.find(d=>d.id==='living')
   speaker.player.mixProvider=station
   speaker.name='一个名字很长的客厅音箱'
   await r.fulfill({response,json:s})
  })
  await p.reload()
  await p.locator('.pages [data-do=library]').click()
  await show()
  await p.locator('[data-platform=qq][aria-pressed=true]').waitFor()
  await action('pause').waitFor()
  await p.locator('[data-platform=netease]').click()
  await action('start').waitFor()
  await p.waitForResponse('**/api/state')
  await p.locator('[data-platform=netease][aria-pressed=true]').waitFor()
  await p.setViewportSize({width:360,height:756})
  await shot('radio-platforms')
  station='netease'
  await action('pause').waitFor()
  assert.equal(writes.length,total,'platform changes sent commands')
  assert.deepEqual(errors,[])
  console.log('OK: silent station navigation, 12 widths, voice examples, output, resume and second controller')
 }finally{await ctx.close()}
}
