import assert from 'node:assert/strict'

// Simulate the server consuming the selected row and its predecessors. No
// action from this test reaches a speaker or changes the shared demo queue.
export async function checkMobileQueue(browser,origin){
 const ctx=await browser.newContext({isMobile:true,hasTouch:true,viewport:{width:375,height:720},
  locale:'zh-CN',serviceWorkers:'block',reducedMotion:'reduce'})
 try{
  const state=await (await ctx.request.get(origin+'/api/state')).json()
  const room=state.rooms[0],player=room.player
  room.name='客厅和书房的组合音箱'.repeat(5)
  player.playing=false
  const queue={current:player.current,mode:'order',finish:false,next:Array.from({length:27},(_,i)=>({
   song:{...player.current.song,id:'item'+i,title:'选曲 '+i},inserted:i<2,from:i<2?'预约播放':'每日推荐'
  }))}
  const actions=[],errors=[]
  let release
  const hold=new Promise(resolve=>{release=resolve})
  await ctx.route('**/*',async route=>{
   const u=new URL(route.request().url())
   if(u.origin!==origin)return route.abort()
   if(u.pathname==='/api/state')return route.fulfill({json:state})
   if(u.pathname==='/api/queue')return route.fulfill({json:{queue,revision:player.revision}})
   if(u.pathname!=='/api/action')return route.continue()
   const a=route.request().postDataJSON()
   actions.push([a.kind,a.value,a.revision===player.revision])
   if(actions.length===1)await hold
   player.current=queue.current=queue.next.splice(0,a.value+1).at(-1)
   player.next=queue.next.length
   player.revision++
   return route.fulfill({json:state})
  })
  const p=await ctx.newPage()
  p.setDefaultTimeout(4500)
  p.on('pageerror',e=>errors.push(e.message))
  await p.goto(origin)
  const open=()=>p.locator('#hero [data-do=queue]').tap()
  const track=i=>p.locator('#up-next [data-index="'+i+'"]')
  const current=p.locator('#queue-view .now-row')
  await open()
  await track(0).waitFor()
  assert.match(await p.locator('.queue-count').innerText(),/27/)
  assert.equal(await p.locator('#up-next .subhead').count(),2)
  for(const [width,height] of [[320,568],[640,360],[390,844]]){
   await p.setViewportSize({width,height})
   assert.ok(await p.locator('.inside').evaluate(n=>n.scrollWidth<=n.clientWidth+1))
  }
  await track(0).tap()
  await p.locator('.queue-starting').waitFor()
  await track(1).tap()
  release()
  await current.filter({hasText:'选曲 0'}).waitFor()
  assert.equal(await track(0).locator('b').innerText(),'选曲 1')
  await track(12).tap()
  await current.filter({hasText:'选曲 13'}).waitFor()
  assert.equal(await track(0).locator('b').innerText(),'选曲 14')
  assert.equal(await p.locator('.inside').evaluate(n=>n.scrollTop),0)
  const title=await p.locator('#sheet .panel-title').boundingBox()
  for(const dy of [18,146]){
   await p.mouse.move(180,title.y+10)
   await p.mouse.down()
   await p.mouse.move(180,title.y+10+dy,{steps:6})
   await p.mouse.up()
   assert.equal(await current.isVisible(),dy===18)
  }
  await open()
  await current.waitFor()
  await p.goBack()
  await p.locator('#sheet').waitFor({state:'hidden'})
  assert.deepEqual(actions,[['jump',0,true],['jump',12,true]])
  assert.deepEqual(errors,[])
 }finally{await ctx.close()}
}
