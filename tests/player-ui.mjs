import assert from 'node:assert/strict'
import {setTimeout as delay} from 'node:timers/promises'

// Each check uses an independent demo on loopback. Never use a real music
// account, playback history, speaker, or browser profile in screenshots.
export async function checkPlayerUI(browser,origin,root){
 const ctx=await browser.newContext({locale:'zh-CN',reducedMotion:'reduce',serviceWorkers:'block',viewport:{width:1280,height:800}})
 try{
  await ctx.route('**/*',r=>new URL(r.request().url()).origin===origin?r.continue():r.abort())
  const p=await ctx.newPage()
  p.setDefaultTimeout(4300)
  const errors=[],actions=[],queries=[]
  p.on('pageerror',e=>errors.push(e.message))
  p.on('request',r=>{
   const url=new URL(r.url())
   if(url.pathname==='/api/action')actions.push(r.postDataJSON())
   if(url.pathname==='/api/library'&&url.searchParams.get('source')==='search')queries.push(url.searchParams.get('query'))
  })
  const el=s=>p.locator(s).first()
  const tab=k=>el('.pages [data-do='+k+']').click()
  const key=el('#keyword')
  const snap=async name=>{
   await p.mouse.move(0,0)
   await p.screenshot({path:root+'/'+name+'.jpg',type:'jpeg',quality:90})
  }
  let release
  const hold=new Promise(r=>{release=r})
  let lyricCount=0,comments=0
  await p.route('**/api/comments?*',r=>{comments++;return r.continue()})
  await p.route('**/api/lyrics?*',async r=>{
   lyricCount++
   if(lyricCount===1)await hold
   await r.fulfill({json:{original:'[00:45.00]第一行\n[00:47.90]刚才\n[00:48.10]现在 <img>\n[00:52.00]下一句'}})
  })
  await p.goto(origin)
  await el('#lyrics .read-message').waitFor()
  const deck=await el('#hero .deck').boundingBox()
  assert.equal(comments,0,'the player does not request comments on page load')
  await el('#hero [data-do=comments]').click()
  await el('.comments article').waitFor()
  assert.deepEqual(await el('#hero .deck').boundingBox(),deck)
  release()
  await el('#lyrics .lyric-lines').waitFor({state:'attached'})
  await el('#hero [data-do=comments]').click()
  await el('.lyric-lines [aria-current=true]').filter({hasText:'刚才'}).waitFor()
  assert.equal(lyricCount,1,'opening comments while lyrics load does not restart the request')
  assert.equal(comments,1)
  await el('.lyric-lines').focus()
  await p.keyboard.press('ArrowDown')
  assert.equal(await p.evaluate(()=>document.activeElement.dataset.line),'2')
  await p.keyboard.press('Home')
  assert.equal(await p.evaluate(()=>document.activeElement.dataset.line),'0')
  await p.keyboard.press('Tab')
  assert.equal(await p.evaluate(()=>!!document.activeElement.closest('.lyric-lines')),false)
  assert.deepEqual(actions,[],'keyboard lyric browsing must not seek')
  await el('[data-read=follow]').click()
  assert.ok(await el('[data-read=timing]').isHidden(),'timing is a secondary action')
  await el('.type-btn').click()
  await el('[data-read=timing]').click()
  await el('[data-read=earlier]').click()
  await el('.lyric-lines [aria-current=true]').filter({hasText:'现在'}).waitFor()
  if(await el('[data-read=fullscreen]').isVisible()){
   await el('[data-read=fullscreen]').click()
   await p.waitForFunction(()=>!!document.fullscreenElement)
   await el('.lyric-options').waitFor({state:'hidden'})
   await el('.type-btn').click()
   await el('[data-read=fullscreen]').click()
   await p.waitForFunction(()=>!document.fullscreenElement)
  }else{
   await p.keyboard.press('Escape')
  }
  await el('.lyric-options').waitFor({state:'hidden'})
  assert.equal(await el('.lyric-lines [aria-current]').textContent(),'现在 <img>')
  assert.equal(await el('.lyric-lines').locator('img').count(),0)
  await el('#hero [data-do=comments]').click()
  await el('.comments article').waitFor()
  assert.equal(comments,1)
  await p.goBack()
  await el('.lyric-lines [aria-current=true]').filter({hasText:'现在'}).waitFor()
  assert.equal(lyricCount,1)
  assert.ok(await el('#hero .comments-btn').evaluate(b=>b===document.activeElement))
  await el('#hero [data-do=volume]').click()
  await el('#quick-level').waitFor()
  assert.ok(!await el('#sheet').isVisible())
  await p.keyboard.press('Escape')
  assert.ok(await el('#hero [data-do=volume]').evaluate(b=>b===document.activeElement))

  await p.keyboard.press('/')
  assert.ok(await key.evaluate(el=>el===document.activeElement))
  assert.ok(await el('#hero').isVisible(),'focus preserves the player')
  await key.fill('周杰伦')
  await key.press('Enter')
  await el('.play-artist').waitFor()
  assert.ok(!await el('#sheet').isVisible())
  await delay(360)
  assert.deepEqual(queries,['周杰伦'],'Enter coalesces with live search')
  assert.deepEqual(actions,[],'ordinary Enter must not send a playback command')
  assert.doesNotMatch(await p.evaluate(()=>location.href+JSON.stringify(history.state)),/周杰伦|%E5%91%A8/)
  await snap('inline-search')
  await key.focus()
  await key.press('ArrowDown')
  await p.keyboard.press('ArrowDown')
  assert.ok(await p.locator('.catalog .track').nth(1).evaluate(b=>b===document.activeElement))
  await p.keyboard.press('ArrowUp')
  await p.keyboard.press('ArrowUp')
  assert.ok(await key.evaluate(b=>b===document.activeElement))
  await el('.find-clear').click()
  await el('#hero').waitFor()
  await tab('library')
  await el('[data-category=lists]').click()
  await el('[data-list="1"]').click()
  await el('[data-up]').waitFor()
  const top=await el('.catalog').evaluate(n=>{n.scrollTop=180;return n.scrollTop})
  await key.fill('成都')
  await el('.find-heading').waitFor()
  await p.goBack()
  await el('[data-up]').waitFor()
  assert.equal(await key.inputValue(),'')
  assert.equal(await el('.catalog').evaluate(n=>n.scrollTop),top)
  await el('.phrase').click()
  await el('[data-example]').click()
  assert.equal(await key.inputValue(),'随便放点音乐')
  await p.keyboard.press('Escape')
  await el('[data-up]').waitFor()
  assert.deepEqual(actions,[])
  await tab('player')
  await key.fill('泡沫')
  await el('.catalog .track').click()
  await el('#hero h1').filter({hasText:'泡沫'}).waitFor()
  assert.deepEqual(actions.map(a=>a.kind),['play'])
  await el('#hero [data-do=queue]').click()
  await el('#up-next').filter({hasText:'晚风'}).waitFor()
  await el('.close').click()
  await p.unroute('**/api/lyrics?*')
  // Keep a two-line title in the viewport sweep. A single short song can
  // conceal a bottom tab covering the transport on compact phones.
  let playback='normal'
  await p.route('**/api/state',async r=>{
   if(playback==='offline')return r.abort()
   const json=await (await r.fetch()).json()
   json.rooms[0].player.buffering=playback==='buffering'
   json.rooms[0].player.current.song.title='你要相信这不是最后一天'
   json.rooms[0].player.current.from='华晨宇的歌'
   await r.fulfill({json})
  })
  await p.reload()
  await el('#hero .lyric-lines').waitFor()
  assert.doesNotMatch(await el('#hero').textContent(),/正在播放|已暂停|华晨宇的歌/)
  assert.equal(await el('#hero [role=status]').textContent(),'')
  for(const [width,height] of [[1440,900],[1024,768],[1024,1366],[980,970],[821,820],[820,840],[768,1024],[765,1101],[711,550],[635,962],[640,360],[540,320],[430,900],[390,844],[390,720],[375,667],[360,640],[320,568]]){
   await p.setViewportSize({width,height})
   assert.ok(await el('#hero .lyric-lines').isVisible())
   assert.ok(await p.evaluate(()=>{
    const rect=s=>document.querySelector(s).getBoundingClientRect()
    const tab=rect('.pages'),record=rect('#hero .record')
    const title=rect('#hero h1'),words=rect('.lyric-lines'),deck=rect('#hero .deck')
    if(title.top<record.bottom||deck.top<words.bottom||deck.top<title.bottom||words.height<72)return false
    if(innerWidth===980&&(record.width<310||words.height<500||words.left<=record.right||words.width<400))return false
    const sleeve=rect('.album-art'),tools=rect('.type-btn')
    if(innerHeight>=innerWidth){
     if(record.width||sleeve.width<44||sleeve.width>90||Math.abs(sleeve.width-sleeve.height)>1)return false
     if(title.left<=sleeve.right||title.right>tools.left||tools.bottom>words.top)return false
     if(words.top<title.bottom||words.height<innerHeight*.46)return false
    }else if(sleeve.width||record.width<80||Math.abs(record.width-record.height)>1)return false
    const play=rect('#hero .go')
    return deck.bottom<=(tab.top>innerHeight/2?tab.top:innerHeight)+1&&deck.width>=Math.min(innerWidth*.8,890)&&
     Math.abs(play.left+play.width/2-innerWidth/2)<1
   }),'portrait sleeve, landscape record and unobstructed transport at '+width+'x'+height)
   await el('#hero [data-do=volume]').click()
   await el('#quick-level').waitFor()
   const valid=await p.evaluate(()=>{
    const panel=document.querySelector('.level-pop').getBoundingClientRect()
    const controls=[...document.querySelectorAll('#hero .transport button')].map(b=>b.getBoundingClientRect())
    return controls.every((r,i)=>r.width>=38&&r.left>=0&&r.right<=innerWidth+1&&r.top>=panel.bottom&&(!i||controls[i-1].right<=r.left+1))
   })
   assert.ok(valid,'seven accessible player actions at '+width)
   await p.keyboard.press('Escape')
   if(!await key.isVisible())await el('[data-do=search]').click()
   await key.fill('周杰伦')
   await key.press('Enter')
   await el('.play-artist').waitFor()
   if(width===390)await snap('inline-search-phone')
   for(const phrase of [false,true]){
    if(phrase)await el('.phrase').click()
    const fits=await p.evaluate(()=>{
     const buttons=[...document.querySelectorAll('.top button,.top input,#dock button')].map(el=>el.getBoundingClientRect()).filter(r=>r.width)
     return document.documentElement.scrollWidth<=innerWidth+1&&buttons.every((a,i)=>a.left>=0&&a.right<=innerWidth+1&&buttons.slice(i+1).every(b=>Math.min(a.bottom,b.bottom)-Math.max(a.top,b.top)<=1||Math.min(a.right,b.right)-Math.max(a.left,b.left)<=1))
    })
    assert.ok(fits,'inline search and dock at '+width+'px, phrase='+phrase)
   }
   await p.keyboard.press('Escape')
   await el('#hero').waitFor()
  }
  // Status changes never shift the touch targets, even on a short phone.
  const transport=el('#hero .transport')
  const position=await transport.boundingBox()
  for(const [state,text] of [['buffering','缓冲中'],['offline','连接中断'],['normal','']]){
   playback=state
   await p.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')))
   await p.waitForFunction(value=>document.querySelector('#status').textContent===value,text)
   assert.deepEqual(await transport.boundingBox(),position)
  }
  assert.deepEqual(actions.map(a=>a.kind),['play'])
  await p.unroute('**/api/state')
  await p.route('**/api/state',async r=>{
   const json=await (await r.fetch()).json()
   json.rooms[0].player.volume=-1
   await r.fulfill({json})
  })
  await p.reload()
  await el('#hero [data-do=volume]').click()
  await el('#quick-level').fill('26')
  await el('.apply-level button:enabled').waitFor()
  assert.equal(actions.length,1,'unknown volume requires explicit confirmation')
  await el('.apply-level button').click()
  await el('#volume-panel').waitFor({state:'detached'})
  assert.equal(actions.at(-1).kind,'volume')
  assert.equal(actions.at(-1).value,26)
  assert.deepEqual(errors,[])
 }finally{await ctx.close()}
}
