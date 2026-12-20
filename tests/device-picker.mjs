import assert from 'node:assert/strict'

export async function pickDevice(page,id){
 const item=page.locator('#choice-popup [data-choice="'+id+'"]')
 if(!await item.isVisible())await page.locator('#choice-popup [data-fold=other]').click()
 await item.click()
}

// Synthetic receivers are independent of the demo's actual two-room queue.
// Record all writes, including those sent by keyboard and cross-tab changes.
export async function checkDevicePicker(ctx,url,root){
 const p=await ctx.newPage()
 p.setDefaultTimeout(5500)
 const errors=[],writes=[],reads=[]
 p.on('pageerror',e=>errors.push(e.message))
 try{
  const state=await (await ctx.request.get(url+'/api/state')).json()
  assert.equal(state.demo,true)
  const base=state.rooms[0]
  const room=(id,name,output,bus)=>({...structuredClone(base),id,name,output,bus,voice:!output,listening:'ready'})
  const selected=room('a','客厅'),playing=room('b','书房'),saved=room('c','餐厅')
  const usb=room('usb','书桌音响','windows','usb')
  const bt=room('bt','书桌音响 · 蓝牙','windows','bluetooth')
  const air=room('air','客厅 · AirPlay','airplay','airplay')
  const mac=room('mini','书房电脑','mac','builtin')
  bt.computer='电脑 <书房>'
  usb.offline=true
  playing.player.playing=usb.player.playing=true
  playing.player.current.song.title='晚风'
  Object.assign(state,{demo:false,outputManagement:true,multiroom:true,discovered:1,rooms:[selected,saved,usb,mac,air,bt,playing]})
  state.user.id='device-test'
  state.deviceChoice={default:'a'}
  const inventory=()=>state.rooms.filter(d=>d.output).map(d=>({id:d.id,name:d.name,bus:d.bus,kind:d.output,
    computer:d.computer,online:!d.offline,added:true})).concat({id:'tv',name:'电视',kind:'dlna',bus:'dlna',online:true,added:false})
  const respond=route=>{
   const req=route.request(),path=new URL(req.url()).pathname
   if(req.method()!=='GET'){writes.push(path);return route.abort()}
   if(path==='/api/state')return route.fulfill({json:state})
   if(path==='/api/outputs'){reads.push(path);return route.fulfill({json:{devices:inventory()}})}
   return route.fallback()
  }
  await p.route('**/api/**',respond)
  const button=p.locator('.utilities .room'),menu=p.locator('#choice-popup')
  const output=id=>menu.locator('[data-choice="'+id+'"]')
  const fold=key=>menu.locator('[data-fold="'+key+'"]')
  const star=id=>p.locator('#outputs [data-favorite="'+id+'"]')
  const visible=()=>menu.locator('.device-row:visible').evaluateAll(rows=>rows.map(r=>r.dataset.choice))
  const close=()=>p.keyboard.press('Escape')
  const refresh=async()=>{
   await Promise.all([p.waitForResponse('**/api/state'),p.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')))])
  }
  const fits=async()=>{
   // WebKit updates innerWidth before delivering the visual viewport event.
   await p.waitForFunction(()=>{
    const b=document.querySelector('#choice-popup').getBoundingClientRect()
    return b.right<=innerWidth+1&&b.bottom<=innerHeight+1
   })
   const result=await menu.evaluate(m=>{
    const area=m.querySelector('.device-scroll')
    const box=m.getBoundingClientRect(),top=m.querySelector('.device-heading').getBoundingClientRect()
    const fixed=m.querySelector('.device-footer')?.getBoundingClientRect()
    return box.top>=0&&box.left>=0&&box.bottom<=innerHeight+1&&box.right<=innerWidth+1&&
     area.scrollWidth<=area.clientWidth+1&&top.top>=box.top&&(!fixed||fixed.bottom<=box.bottom+1)&&area.clientHeight>44
   })
   assert.ok(result,'only the device list may scroll')
  }
  await p.setViewportSize({width:1120,height:750})
  await p.goto(url)
  await button.click()
  assert.deepEqual(await visible(),['a','b'])
  assert.match(await output('b').innerText(),/正在播放 · 晚风/)
  assert.equal(await output('a').getAttribute('aria-checked'),'true')
  assert.equal(await fold('other').getAttribute('aria-expanded'),'false')
  assert.match(await fold('other').innerText(),/5/)
  assert.match(await fold('offline').innerText(),/1/)
  await p.keyboard.press('ArrowDown')
  assert.equal(await p.locator(':focus').getAttribute('data-choice'),'b')
  await p.keyboard.press('ArrowDown')
  await p.keyboard.press('Enter')
  assert.equal(await fold('other').getAttribute('aria-expanded'),'true')
  await p.keyboard.press('ArrowDown')
  assert.equal(await p.locator(':focus').getAttribute('data-choice'),'c')
  await p.keyboard.press('End')
  assert.equal(await p.locator(':focus').getAttribute('data-choice'),'group')
  await p.goBack()
  await menu.waitFor({state:'detached'})
  assert.equal(await p.locator(':focus').getAttribute('data-do'),'devices')
  await button.click()
  await output('outputs').click()
  await p.locator('[data-id=usb]').waitFor()
  assert.equal(await p.locator('[data-favorite]').count(),8)
  assert.equal(await star('tv').count(),0)
  for(const id of ['c','b','mini','usb'])await star(id).click()
  assert.equal(await star('c').getAttribute('aria-pressed'),'true')
  await p.locator('#sheet .inside').evaluate(e=>e.scrollTop=0)
  await p.locator('#sheet').screenshot({path:root+'/device-management.png'})
  await close()
  await p.reload()
  await button.click()
  assert.deepEqual(await visible(),['a','b','c','mini'])
  assert.equal(await menu.locator('[data-choice=b]').count(),1)
  assert.equal(await menu.locator('.device-scroll').evaluate(e=>e.scrollHeight<=e.clientHeight+1),true)
  await menu.screenshot({path:root+'/device-picker.png'})
  const peer=await ctx.newPage()
  try{
   await peer.route('**/api/**',respond)
   await peer.goto(url)
   await peer.locator('.utilities .room').click()
   await peer.locator('[data-choice=outputs]').click()
   const favorite=peer.locator('[data-favorite=c]')
   await favorite.click()
   await output('c').waitFor({state:'hidden'})
   await favorite.click()
   await output('c').waitFor()
  }finally{await peer.close()}
  await p.bringToFront()
  await fold('offline').click()
  assert.equal(await output('usb').getAttribute('aria-disabled'),'true')
  assert.doesNotMatch(await output('usb').innerText(),/正在播放/)
  await output('usb').press('Enter')
  assert.equal(await button.getAttribute('data-output'),'a')
  assert.ok(await menu.isVisible())
  usb.offline=false;usb.player.playing=false
  await refresh()
  await menu.locator('.device-favorites [data-choice=usb]').waitFor()
  assert.equal(await fold('offline').count(),0)
  await output('usb').click()
  await button.locator('bdi').filter({hasText:'书桌音响'}).waitFor()
  await button.click()
  usb.offline=true
  await refresh()
  await menu.locator('[data-status=offline][aria-checked=true]').waitFor()
  assert.equal(await button.getAttribute('data-output'),'usb')
  assert.equal(await output('usb').count(),1)
  assert.match(await output('usb').innerText(),/USB/)
  await output('b').click()
  await button.click()
  assert.deepEqual(await visible(),['b','a','c','mini'])
  assert.match(await output('b').innerText(),/正在播放/)
  assert.equal(await output('b').getAttribute('aria-checked'),'true')
  await p.setViewportSize({width:360,height:720})
  await fits()
  assert.equal(await button.getAttribute('data-status'),'playing')
  assert.ok(await button.locator('svg').first().isVisible())
  await p.screenshot({path:root+'/device-picker-phone.png'})
  selected.player.playing=true
  saved.listening='offline'
  await refresh()
  await menu.locator('[data-choice=a][data-status=playing]:visible').waitFor()
  assert.match(await output('c').innerText(),/小爱连接中断/)
  assert.deepEqual(await visible(),['b','a','c','mini'])
  await fold('other').click()
  await fold('offline').click()
  assert.match(await output('bt').innerText(),/电脑 <书房>/)
  assert.equal(await menu.locator('bdi script').count(),0)
  await fits()
  await output('local').click()
  assert.equal(await button.getAttribute('data-output'),'local')
  state.rooms.push(...Array.from({length:18},(_,i)=>room('desk-'+i,'很长的音响名称'.repeat(5)+i,'windows','usb')))
  await refresh()
  await button.click()
  await fold('other').click()
  await output('desk-17').focus()
  await output('desk-17').scrollIntoViewIfNeeded()
  for(const [width,height] of [[320,568],[300,540],[680,310],[844,390],[1280,800]]){
   await p.setViewportSize({width,height})
   await fits()
  }
  await close()
  state.group={id:'group-temp',name:'全屋播放',members:['b','c'],player:playing.player,levels:{b:30,c:25}}
  await p.reload()
  await button.click()
  assert.equal(await output('b').count(),0)
  assert.equal(await output('c').count(),0)
  assert.ok(await output('group-temp').isVisible())
  assert.match(await output('group').innerText(),/管理全屋播放/)
  await close()
  delete state.group
  state.user.id='guest'
  state.guest=true
  state.outputManagement=false
  const before=reads.length
  await p.reload()
  await button.click()
  assert.equal(await menu.locator('.device-favorites').count(),0)
  await output('outputs').click()
  await star('local').click()
  assert.equal(await p.locator('[data-pair]').count(),0)
  assert.equal(await reads.length,before)
  await close()
  await button.click()
  assert.ok(await menu.locator('.device-favorites [data-choice=local]').isVisible())
  await output('outputs').click()
  await star('local').click()
  assert.equal(await star('local').getAttribute('aria-pressed'),'false')
  await p.evaluate(()=>{Storage.prototype.setItem=()=>{throw new Error('storage disabled')}})
  await star('local').click()
  await p.locator('#toast').filter({hasText:'常用设备未保存'}).waitFor()
  assert.equal(await star('local').getAttribute('aria-pressed'),'false')
  assert.deepEqual(writes,[])
  assert.deepEqual(errors,[])
 }finally{await p.close()}
}
