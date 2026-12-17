import assert from 'node:assert/strict'

// An utterance on the second speaker must stay addressable while someone
// else operates the first speaker or a newer action lands on the second.
export async function checkVoiceTrace(ctx,url,root){
 const p=await ctx.newPage()
 const errors=[]
 p.setDefaultTimeout(5000)
 p.on('pageerror',err=>errors.push(err.message))
 const heard='小爱同学，播放周杰伦的七里香'
 const voice={id:3,when:Date.now(),heard,state:'pending'}
 const later={id:4,when:voice.when+1000,origin:'网页',action:'暂停',state:'ok',ms:1,steps:[{phase:'input',label:'收到请求',state:'ok',at:0,ms:1}]}
 let count=0,expired=false
 await p.route('**/api/state',async route=>{
  const state=await (await route.fetch()).json()
  state.rooms[1].latestVoice=voice
  state.rooms[0].latestVoice={...voice,when:voice.when-2000,heard:'暂停'}
  await route.fulfill({json:state})
 })
 await p.route('**/api/diagnostics?*',route=>{
  assert.equal(new URL(route.request().url()).searchParams.get('room'),'study')
  const pending=++count===1
  if(!pending)voice.state='pass'
  const run={...voice,origin:'小爱语音',title:'七里香',artist:'周杰伦',action:'立即插播',state:pending?'pending':'pass',ms:pending?100:1550,
   steps:[{phase:'input',label:'收到请求',state:'ok',at:0,ms:0},
    {phase:'music',label:'搜索网易云音乐',state:pending?'pending':'warn',detail:pending?'':'网易云音乐 · 未匹配到歌曲',at:0,ms:pending?100:420}]}
  if(!pending)run.steps.push(
   {phase:'music',label:'确认整曲权限',detail:'QQ 音乐 · 没有可用整曲',at:420,ms:1130,state:'warn'},
   {phase:'output',label:'未接管',detail:'保留原队列，不打断小爱',at:1550,ms:0,state:'pass'})
  return route.fulfill({json:{runs:[later,expired?{...run,when:run.when+100}:run]}})
 })
 try{
  await p.goto(url)
  const link=p.locator('#recent-voice')
  await link.filter({hasText:heard}).waitFor()
  assert.equal(await link.locator('span').textContent(),'书房')
  await p.locator('.pages [data-do=library]').click()
  await p.locator('#library').waitFor()
  await p.screenshot({path:root+'/voice-library.png'})
  await link.click()
  await p.locator('#outcome').filter({hasText:'进行中'}).waitFor()
  await p.locator('#run-issue').filter({hasText:'没有可用整曲'}).waitFor()
  assert.equal(await p.locator('#trace-heard bdi').textContent(),heard)
  assert.equal(await p.locator('.trace-targets [aria-pressed=true]').textContent(),'书房')
  assert.equal(await p.locator('.room').getAttribute('data-output'),'living')
  await p.screenshot({path:root+'/voice-desktop.png'})
  for(const width of [320,390,780]){
   await p.setViewportSize({width,height:820})
   assert.ok(await p.evaluate(()=>['.inside','#trace-main','.flow-box','#trace-heard','#run-issue'].every(s=>{
    const el=document.querySelector(s)
    return el.scrollWidth<=el.clientWidth+1
   })), 'voice trace overflow '+width)
   if(width===390)await p.screenshot({path:root+'/voice-phone.png'})
  }
  await p.locator('#run-issue').click()
  assert.match(await p.locator('.trace-step.highlight').textContent(),/整曲权限/)
  await p.locator('#follow').click()
  await p.locator('#past-runs').filter({hasText:'暂停'}).waitFor()
  assert.ok(await p.locator('#trace-heard').isHidden())
  await p.locator('#sheet .close').click()
  await p.locator('.pages [data-do=player]').click()
  await p.locator('#hero').waitFor()
  await p.setViewportSize({width:360,height:740})
  await link.filter({hasText:'未接管'}).waitFor()
  await p.screenshot({path:root+'/voice-entry.png'})
  expired=true
  await link.click()
  await p.locator('#trace-empty').filter({hasText:'已过期'}).waitFor()
  assert.ok(await p.locator('#trace-main').isHidden())
  assert.deepEqual(errors,[])
 }finally{await p.close()}
}
