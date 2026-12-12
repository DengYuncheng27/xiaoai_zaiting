import assert from 'node:assert/strict'
import {setTimeout as wait} from 'node:timers/promises'

// Run on a fresh, silent demo. Observe real outgoing commands and history
// depth, including a nested playlist below the search results.
export async function checkMobilePlayer(browser,origin){
 const ctx=await browser.newContext({isMobile:true,hasTouch:true,viewport:{width:375,height:536},locale:'zh-CN',serviceWorkers:'block'})
 try{
  await ctx.route('**/*',r=>new URL(r.request().url()).origin===origin?r.continue():r.abort())
  const p=await ctx.newPage(),actions=[],errors=[],queries=[]
  p.on('pageerror',e=>errors.push(e.message))
  p.on('request',r=>{
   const url=new URL(r.url())
   if(url.pathname==='/api/action')actions.push(r.postDataJSON().kind)
   if(url.pathname==='/api/library')queries.push(url.searchParams.get('query'))
  })
  p.setDefaultTimeout(4500)
  const el=s=>p.locator(s).first()
  const tap=s=>el(s).tap()
  const y=()=>el('.catalog').evaluate(n=>n.scrollTop)
  const cd=browser.browserType().name()==='chromium'?await ctx.newCDPSession(p):null
  async function swipe(sel,dx,dy,cancel=false){
   const box=await el(sel).boundingBox()
   const x=box.x+box.width*(dx>0 ? .23 : dx<0 ? .8 : .5),y=box.y+box.height*.5
   if(cd){
    const touch=(type,i)=>cd.send('Input.dispatchTouchEvent',{type,touchPoints:i<0?[]:[{x:x+dx*i/8,y:y+dy*i/8}]})
    await touch('touchStart',0)
    for(let i=1;i<=8;i++)await touch('touchMove',i)
    await touch(cancel?'touchCancel':'touchEnd',-1)
   }else{
    await p.mouse.move(x,y)
    await p.mouse.down()
    await p.mouse.move(x+dx,y+dy,{steps:8})
    if(cancel)await p.evaluate(()=>document.querySelector('.page').dispatchEvent(new PointerEvent('pointercancel',{bubbles:true})))
    await p.mouse.up()
   }
   await wait(320)
  }
  // Both surfaces should use the space formerly occupied by the tab bar.
  async function checkBottom(selector,limit){
   await el(selector).waitFor()
   assert.equal(await p.locator('.pages:visible,.pages button:visible').count(),0)
   const gap=await el(selector).evaluate(async node=>{
    const surface=node.closest('#hero,#library')
    await Promise.all(surface.getAnimations().map(a=>a.finished))
    return innerHeight-node.getBoundingClientRect().bottom
   })
   assert.ok(gap>=-1&&gap<=limit,selector+' bottom gap at '+p.viewportSize().width+'px: '+gap)
  }
  for(const [width,height,exit] of [[696,1214,'back'],[375,536,'pull']]){
   await p.setViewportSize({width,height})
   const before=queries.length
   await p.goto(origin)
   await el('.fold[data-do=library]').waitFor()
   await checkBottom('#hero .deck',48)
   assert.equal(queries.length,before,'first paint should not fetch a hidden library')
   if(exit==='back')await p.goBack()
   else await swipe('.album',0,205)
   await el('.catalog .track').waitFor()
   await checkBottom('#dock',24)
   assert.ok(await el('#hero').isHidden())
   assert.deepEqual(actions,[],'opening the library must not control playback')
  }
  await tap('[data-category=lists]')
  await tap('[data-list="1"]')
  await el('.catalog [data-all]').waitFor()
  await el('.catalog').evaluate(n=>n.scrollTop=245)
  const listTop=await y()
  assert.ok(listTop>0)
  await el('.panorama.pinned').waitFor()
  await tap('.utilities .search')
  await el('#keyword').fill('周杰伦')
  await el('.play-artist').waitFor()
  await el('.catalog').evaluate(n=>n.scrollTop=90)
  const top=await y()
  assert.ok(top>0)
  const count=queries.length
  await tap('.catalog [data-index="3"]')
  await el('.raised .fold').waitFor()
  await wait(350)
  await tap('.album-art')
  await el('#hero.vinyl .record').waitFor()
  assert.ok(await el('#read-content').isHidden())
  await swipe('.to-lyrics',-26,0)
  await swipe('.to-lyrics',-140,0,true)
  assert.ok(await el('#hero.vinyl').isVisible())
  assert.deepEqual(actions,['play'])
  await swipe('.to-lyrics',-155,0)
  await el('#hero.vinyl .record').waitFor()
  assert.deepEqual(actions,['play','next'])
  await tap('.to-lyrics')
  await el('#lyrics').waitFor()
  await swipe('.album',0,205)
  await el('.catalog').waitFor()
  assert.equal(await el('#keyword').inputValue(),'周杰伦')
  assert.equal(await y(),top)
  await tap('#dock .mini-now')
  await el('#hero').waitFor()
  await tap('.fold')
  await el('.catalog').waitFor()
  assert.equal(await el('#keyword').inputValue(),'周杰伦')
  assert.equal(await y(),top)
  await swipe('.mini-now',105,0)
  assert.deepEqual(actions,['play','next','previous'])
  assert.ok(await el('.catalog').isVisible())
  await swipe('.mini-now',-104,0)
  assert.deepEqual(actions,['play','next','previous','next'])
  await swipe('.mini-now',0,-167)
  await el('.raised .fold').waitFor()
  await tap('#hero .qbtn')
  await el('#queue-view .now-row').waitFor()
  await p.goBack()
  await el('#sheet').waitFor({state:'hidden'})
  assert.ok(await el('.raised .fold').isVisible())
  await p.goBack()
  await el('.catalog').waitFor()
  assert.equal(await y(),top)
  assert.equal(await el('#keyword').inputValue(),'周杰伦')
  assert.equal(queries.length,count,'do not repeat a search on return')
  assert.doesNotMatch(await p.evaluate(()=>location.href+JSON.stringify(history.state)),/周杰伦|%E5%91%A8/)
  await p.goBack()
  await el('.catalog [data-up]').waitFor()
  assert.equal(await y(),listTop)
  await p.goBack()
  await el('[data-list="1"]').waitFor()
  assert.deepEqual(actions,['play','next','previous','next'])
  assert.deepEqual(errors,[])
 }finally{await ctx.close()}
}
