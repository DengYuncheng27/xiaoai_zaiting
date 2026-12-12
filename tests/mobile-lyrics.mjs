import assert from 'node:assert/strict'

// Use synthetic lines of different heights and a stationary demo playhead.
// Browsing may move the reading cursor, never the speaker's clock.
export async function checkMobileLyrics(browser,origin){
 const ctx=await browser.newContext({isMobile:true,hasTouch:true,viewport:{width:375,height:720},
  locale:'zh-CN',serviceWorkers:'block',reducedMotion:'reduce'})
 try{
  const state=await (await ctx.request.get(origin+'/api/state')).json()
  const pl=state.rooms[0].player
  Object.assign(pl,{playing:false,position:8000})
  const rows=Array.from({length:23},(_,i)=>'[00:'+String(2*i+2).padStart(2,'0')+'.00]')
  const original=rows.map((t,i)=>t+(i%3?'风铃轻响':'走到拐角的时候看见咖啡店亮了一盏灯')).join('\n')
  const translation=rows.map((t,i)=>t+'Verse '+i).join('\n')
  const actions=[],errors=[]
  await ctx.route('**/*',r=>{
   const u=new URL(r.request().url())
   if(u.origin!==origin)return r.abort()
   if(u.pathname==='/api/state')return r.fulfill({json:state})
   if(u.pathname==='/api/lyrics')return r.fulfill({json:{original,translation}})
   if(u.pathname==='/api/action'){
    const a=r.request().postDataJSON()
    actions.push([a.kind,a.value])
    pl.position=a.value
    return r.fulfill({json:state})
   }
   return r.continue()
  })
  const p=await ctx.newPage()
  p.setDefaultTimeout(4500)
  p.on('pageerror',e=>errors.push(e.message))
  const box=p.locator('.lyric-lines'),jump=p.locator('[data-read=cue]')
  const preview=async i=>{
   await box.evaluate((box,i)=>{
    const line=box.children[i]
    box.dispatchEvent(new Event('touchmove'))
    box.scrollTop=line.offsetTop+line.offsetHeight/2-box.clientHeight*.45
   },i)
   await box.locator('[data-line="'+i+'"].cue-line').waitFor()
   await jump.waitFor()
  }
  await p.goto(origin)
  await box.locator('[data-line="3"][aria-current]').waitFor()
  assert.ok(await jump.isHidden())
  await p.locator('.type-btn').tap()
  await p.locator('[data-read=timing]').tap()
  await p.locator('[data-read=earlier]').tap()
  await p.keyboard.press('Escape')
  await preview(12)
  assert.equal(await jump.locator('time').textContent(),'0:25')
  assert.equal(await p.locator('#progress').inputValue(),'8000')
  assert.deepEqual(actions,[])
  await p.locator('[data-read=follow]').tap()
  await jump.waitFor({state:'hidden'})
  await p.setViewportSize({width:320,height:568})
  await preview(15)
  assert.ok(await jump.evaluate(b=>{
   const r=b.getBoundingClientRect(),line=document.querySelector('.cue-line').getBoundingClientRect()
   return r.left>=0&&r.right<=innerWidth&&r.height>=44&&r.top>=line.bottom
  }))
  await p.locator('#hero .comments-btn').tap()
  await p.locator('#comments').waitFor()
  await p.locator('[data-read=lyrics]').tap()
  assert.ok(await jump.isHidden())
  assert.deepEqual(actions,[])
  await preview(12)
  await jump.tap()
  await box.locator('[data-line="12"][aria-current]').waitFor()
  assert.deepEqual(actions,[['seek',25800]])
  assert.ok(await jump.isHidden())
  await box.locator('[data-line="13"]').tap()
  await box.locator('[data-line="13"][aria-current]').waitFor()
  assert.deepEqual(actions,[['seek',25800],['seek',27800]])
  assert.deepEqual(errors,[])
 }finally{await ctx.close()}
}
