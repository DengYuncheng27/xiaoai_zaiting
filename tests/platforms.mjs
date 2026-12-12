import assert from 'node:assert/strict'

// A temporary demo server supplies only the app and silent test audio. Every
// account operation below is synthetic and all off-origin requests are blocked.
export async function checkPlatforms(browser,origin,root){
 const p=await browser.newPage({viewport:{width:1152,height:840},locale:'zh-CN',reducedMotion:'reduce',serviceWorkers:'block'})
 p.setDefaultTimeout(7000)
 const errors=[],requests=[],edits=[]
 p.on('pageerror',e=>errors.push(e.message))
 const netease={id:'netease',label:'网易云音乐',name:'示例',linked:true,linked_ms:123}
 let qq={id:'qq',label:'QQ 音乐',linked:false},preferred='netease'
 const catalog=provider=>provider==='qq'?{title:'晴天',artist:'周杰伦',id:'qq:0039MnYb0qxYhV',duration:268000,provider,cover:'/art/2.svg'}:{title:'小城',artist:'示例歌手',id:'2',duration:218000,provider,cover:'/art/1.svg'}
 await p.route('**/*',async route=>{
  const req=route.request(),url=new URL(req.url()),path=url.pathname,args=url.searchParams
  if(url.origin!==origin)return route.abort()
  if(path==='/api/state'){
   const res=await route.fetch(),s=await res.json()
   Object.assign(s,{demo:false,mi:false,rooms:[],music:netease,platforms:[netease,qq],preferred,defaultProvider:preferred})
   return route.fulfill({response:res,json:s})
  }
  if(path.startsWith('/api/music/')){
   requests.push(path+'?'+args)
   if(path==='/api/music/preferred')preferred=req.postDataJSON().provider
   else assert.equal(args.get('provider'),'qq')
   if(path==='/api/music/start')return route.fulfill({contentType:'image/png',body:Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=','base64')})
   if(path==='/api/music/check')qq={...qq,name:'QQ 测试',linked:true,linked_ms:456}
   if(path==='/api/music/unlink')qq={id:'qq',label:'QQ 音乐',linked:false}
   return route.fulfill({json:{ok:true,state:'done'}})
  }
  if(path==='/api/song-save'){
   if(req.method()==='POST'){
    const edit=req.postDataJSON()
    edits.push(edit)
    return route.fulfill({json:edit.list?{present:true}:{liked:edit.liked}})
   }
   if(args.get('lists'))return route.fulfill({json:{lists:[{name:'自建测试',id:'qq:5678',count:1}]}})
   return route.fulfill({json:args.get('list')?{present:false}:{liked:false}})
  }
  if(path==='/api/library'){
   const source=args.get('source'),query=args.get('query')
   const provider=args.get('provider')||(query?.startsWith('qq:')?'qq':preferred)
   requests.push([source,provider,query].join('|'))
   return route.fulfill({json:source==='lists'?{lists:[{name:'傍晚',id:'qq:1234',count:1}]}:{name:'测试',songs:[catalog(provider)],omitted:source==='playlist'?1:0}})
  }
  if(path==='/api/local/prepare'){
   requests.push('audio:'+req.postDataJSON().id)
   return route.fulfill({json:{path:'/api/local/demo/2.wav'}})
  }
  if(path==='/api/lyrics')return route.fulfill({json:{original:'[00:00.00]测试'}})
  return route.continue()
 })
 const settings=p.locator('.account[data-do=settings]')
 const lib=p.locator('[data-do=library]:visible')
 const shot=async name=>p.screenshot({path:root+'/'+name+'.png'})
 try{
  await p.goto(origin)
  await lib.click()
  await p.locator('.track').filter({hasText:'小城'}).click()
  await p.locator('#dock [data-do=toggle][aria-label=暂停]').waitFor()
  await settings.click()
  await p.locator('[data-link=qq]').click()
  await p.locator('#qrpic img.qr-qq').waitFor()
  await p.locator('#sheet').waitFor({state:'hidden'})
  await p.locator('#hero.playing h1').filter({hasText:'小城'}).waitFor({state:'attached'})
  await lib.click()
  await p.locator('[data-platform=qq]').click()
  await p.locator('.track').filter({hasText:'晴天'}).waitFor()
  assert.equal(preferred,'netease')
  await p.locator('.catalog .track img').first().evaluate(el=>el.decode())
  await shot('platforms')
  await p.locator('[data-category=lists]').click()
  await p.locator('[data-list]').click()
  await p.locator('.track').filter({hasText:'晴天'}).waitFor()
  await p.locator('.skipped').filter({hasText:'已跳过 1 首'}).waitFor()
  await p.locator('[data-all]').click()
  await p.locator('#dock .mini-now').filter({hasText:'晴天'}).waitFor()
  assert.equal(requests.filter(x=>x==='playlist|qq|qq:1234').length,2)
  assert.ok(requests.includes('audio:qq:0039MnYb0qxYhV'))
  await p.locator('#keyword').fill('晴天')
  await p.locator('.catalog .track').filter({hasText:'晴天'}).waitFor()
  await p.locator('[data-platform=netease]').click()
  await p.locator('.catalog .track').filter({hasText:'小城'}).waitFor()
  assert.ok(requests.includes('search|netease|晴天'))
  await p.keyboard.press('Escape')
  await p.locator('.panorama h2').filter({hasText:'傍晚'}).waitFor()
  await p.locator('.track').filter({hasText:'晴天'}).waitFor()
  await p.locator('.pages [data-do=player]').click()
  await p.locator('#hero .source-label').filter({hasText:'QQ 音乐'}).waitFor()
  await p.setViewportSize({width:360,height:740})
  assert.equal(preferred,'netease')
  await p.locator('[data-save=heart][aria-pressed=false]').click()
  await p.locator('[data-save=heart][aria-pressed=true]').waitFor()
  await p.locator('[data-save=list]').click()
  await p.locator('.save-summary').filter({hasText:'QQ 音乐'}).waitFor()
  await p.locator('.save-row[data-status=absent]').filter({hasText:'自建测试'}).click()
  await p.locator('.save-row[data-status=present]').filter({hasText:'自建测试'}).waitFor()
  await p.locator('#sheet .close').click()
  assert.deepEqual(edits,[{song:'qq:0039MnYb0qxYhV',linked_ms:456,liked:true},{song:'qq:0039MnYb0qxYhV',linked_ms:456,list:'qq:5678'}])
  await settings.click()
  await p.locator('[data-prefer=qq]').waitFor()
  await shot('platforms-settings')
  assert.ok(await p.locator('.inside').evaluate(el=>el.scrollWidth<=el.clientWidth+1))
  await p.locator('[data-prefer=qq]').click()
  await p.locator('#sheet').waitFor({state:'hidden'})
  assert.equal(preferred,'qq')
  await lib.click()
  await p.locator('[data-platform=qq][aria-pressed=true]').waitFor()
  await p.locator('.catalog .track').filter({hasText:'晴天'}).waitFor()
  assert.ok(await p.locator('.catalog').evaluate(el=>el.scrollWidth<=el.clientWidth+1))
  assert.ok(await p.evaluate(()=>{
   const notice=document.querySelector('#toast'),dock=document.querySelector('#dock')
   return notice.hidden||notice.getBoundingClientRect().bottom<=dock.getBoundingClientRect().top
  }),'a notice covered the mobile player')
  await shot('platforms-mobile')
  assert.deepEqual(errors,[])
  console.log('OK: QQ pairing, uninterrupted local audio, library, playlist identity, search, default provider and mobile layout')
 }finally{await p.close()}
}
