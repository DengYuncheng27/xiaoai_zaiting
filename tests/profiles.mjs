import assert from 'node:assert/strict'

// Two independent guest browsers use the real household and profile storage.
// Only the music service and speaker are simulated. Audio is loopback silence.
export async function checkProfiles(browser,origin,root,demo){
 const errors=[],prepared=[],edits=[],actions=[]
 const phone=await browser.newPage({viewport:{width:360,height:740},locale:'zh-CN',reducedMotion:'reduce',serviceWorkers:'block'})
 const desktop=await browser.newPage({viewport:{width:1220,height:820},locale:'zh-CN',reducedMotion:'reduce',serviceWorkers:'block'})
 const trigger=p=>p.locator('.profile-trigger')
 const selected=(p,name)=>p.locator('.profile-trigger[aria-label="切换身份 · '+name+'"]').waitFor()
 const owner=(p,where,name)=>p.locator(where+' .requester[aria-label="点播人 · '+name+'"]').waitFor()
 const switchTo=async(p,id,name)=>{
  await trigger(p).click()
  await p.locator('[data-profile="'+id+'"]').click()
  await selected(p,name)
 }
 const create=async(p,name,avatar)=>{
  await p.goto(origin)
  await selected(p,'家庭')
  await trigger(p).click()
  await p.locator('#new-profile').click()
  await p.locator('#profile-form [name=name]').fill(name)
  await p.locator('#profile-form label').filter({has:p.locator('[name=avatar][value="'+avatar+'"]')}).click()
  const created=p.waitForResponse(origin+'/api/profiles')
  await p.locator('#profile-form [type=submit]').click()
  const profile=await (await created).json()
  assert.equal(profile.avatar,avatar)
  await p.locator('#sheet [data-link=music]').waitFor()
  assert.equal(await p.locator('[data-link=mi],#guest-access,#invite,[data-link=qq]').count(),0)
  await p.locator('#sheet .close').click()
  await selected(p,name)
  return profile.id
 }
 let a,b
 const track=(id,title)=>({id,title,artist:'测试歌手',duration:210000,provider:'netease',cover:'/art/1.svg'})
 const songA=track('2','晴天'),songB=track('3','雨天')
 const current=()=>({owner:a,song:songA})
 try{
  for(const p of [phone,desktop]){
   p.setDefaultTimeout(6500)
   p.on('pageerror',e=>errors.push(e.message))
   await p.route('**/*',async route=>{
    const req=route.request(),url=new URL(req.url()),path=url.pathname
    const id=req.headers()['x-zaiting-profile']
    if(url.origin!==origin)return route.abort()
    if(!b)return route.continue()
    if(path==='/api/state'){
     const response=await route.fetch(),s=await response.json()
     const music={id:'netease',label:'网易云音乐',linked:true,vip:true,linked_ms:123}
     Object.assign(s,{music,platforms:[music],defaultProvider:'netease'})
     for(const profile of [s.profile,...s.profiles])if(profile.id!=='home')Object.assign(profile,{linked:true,vip:true})
     if(p===phone)s.rooms=[{id:'living',name:'客厅',player:{current:current(),volume:40,playing:true,next:1,revision:7,position:10000}}]
     return route.fulfill({response,json:s})
    }
    if(path==='/api/library')return route.fulfill({json:{name:'推荐',songs:id===a?[songA,track('4','晚风')]:[songB]}})
    if(path==='/api/queue')return route.fulfill({json:{queue:{current:current(),next:[{owner:b,song:songB}]},revision:7}})
    if(path==='/api/local/prepare'){
     prepared.push([id,req.postDataJSON().id,req.postDataJSON().linked_ms])
     return route.fulfill({json:{path:'/api/local/silence.wav'}})
    }
    if(path==='/api/local/silence.wav')return route.fulfill({response:await route.fetch({url:demo+'/api/local/demo/2.wav'})})
    if(path==='/api/lyrics')return route.fulfill({json:{original:'[00:00.00]测试'}})
    if(path==='/api/action')actions.push(req.postDataJSON())
    if(path==='/api/song-save'){
     if(req.method()==='POST')edits.push([id,req.postDataJSON()])
     return route.fulfill({json:{liked:id===a||edits.some(([key])=>key===id)}})
    }
    return route.continue()
   })
  }
  a=await create(desktop,'阿青',3)
  b=await create(phone,'小白',4)
  await desktop.addInitScript(()=>{
   window.Audio=class extends Audio{
    constructor(){super();window.testAudio=this}
   }
  })
  await Promise.all([desktop.reload(),phone.reload()])
  await selected(desktop,'阿青')
  await selected(phone,'小白')
  await owner(phone,'.room[data-output=living]','阿青')
  await phone.locator('.room .requester svg').waitFor()
  await phone.locator('.room').click()
  await owner(phone,'[data-choice=living]','阿青')
  await phone.screenshot({path:root+'/profile-device.png'})
  await phone.keyboard.press('Escape')
  await phone.locator('[data-do=queue]:visible').first().click()
  await owner(phone,'.now-row','阿青')
  await owner(phone,'#up-next','小白')
  await phone.locator('#sheet .close').click()
  await switchTo(phone,a,'阿青')
  await phone.locator('[data-save=heart][aria-pressed=true]').waitFor()
  await switchTo(phone,b,'小白')
  await owner(phone,'.room[data-output=living]','阿青')
  await phone.locator('[data-save=heart][aria-pressed=false]').click()
  await phone.locator('[data-save=heart][aria-pressed=true]').waitFor()
  assert.deepEqual(edits,[[b,{song:'2',linked_ms:123,liked:true}]])
  assert.deepEqual(actions,[])
  await trigger(phone).click()
  await phone.screenshot({path:root+'/profile-picker.png'})
  assert.ok(await phone.locator('#sheet .inside').evaluate(e=>e.scrollWidth<=e.clientWidth+1))
  await phone.locator('#sheet .close').click()
  await desktop.locator('[data-do=library]:visible').first().click()
  await desktop.locator('.track').filter({hasText:'晴天'}).waitFor()
  await desktop.locator('.catalog [data-all]').click()
  await owner(desktop,'.room[data-output=local]','阿青')
  await desktop.waitForFunction(()=>window.testAudio.currentTime>0)
  const before=await desktop.evaluate(()=>window.testAudio.currentTime)
  await switchTo(desktop,b,'小白')
  await desktop.locator('.track').filter({hasText:'雨天'}).waitFor()
  assert.equal(await desktop.locator('.track').filter({hasText:'晴天'}).count(),0)
  await owner(desktop,'.room[data-output=local]','阿青')
  await desktop.waitForFunction(t=>!window.testAudio.paused&&window.testAudio.currentTime>t,before)
  assert.deepEqual(prepared,[[a,'2',123]])
  await desktop.locator('[data-do=next]:visible').first().click()
  await desktop.locator('#dock .mini-now').filter({hasText:'晚风'}).waitFor()
  assert.deepEqual(prepared,[[a,'2',123],[a,'4',123]])
  await owner(desktop,'.room[data-output=local]','阿青')
  assert.deepEqual(errors,[])
  console.log('OK: independent music identities, avatars, saves, uninterrupted local playback and queued authorization')
 }finally{await Promise.all([desktop.close(),phone.close()])}
}
