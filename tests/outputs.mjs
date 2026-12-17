import assert from 'node:assert/strict'

// Use only the loopback demo's synthetic catalog. Intercept every command
// so this test exercises the real menu without touching a paired machine.
export async function checkOutputs(ctx,url,root){
 const p=await ctx.newPage()
 p.setDefaultTimeout(5500)
 const errors=[]
 p.on('pageerror',e=>errors.push(e.message))
 try{
  const res=await ctx.request.get(url+'/api/state')
  const state=await res.json()
  assert.equal(state.demo,true)
  state.demo=false
  state.outputManagement=true
  state.discovered=2
  const computer=(id,name,output)=>({...structuredClone(state.rooms[0]),id,name,output,hardware:output,voice:false})
  state.rooms[0].player.current.song.title='很长的曲名'.repeat(15)
  state.rooms.push(computer('out-usb','桌面音响','windows'),computer('out-mini','书房电脑','mac'))
  state.rooms[2].bus='usb'
  state.rooms[3].bus='builtin'
  state.rooms[3].computer='Mac <书房>'
  const catalog=state.rooms.filter(r=>r.output).map(r=>({id:r.id,kind:r.output,name:r.name,bus:r.bus,added:true,online:true,offset:0}))
  catalog.push({id:'out-bt',kind:'windows',name:'客厅蓝牙音响',bus:'bluetooth',added:false,online:true},
   {id:'out-air',kind:'airplay',name:'AirPlay',bus:'airplay',added:false,online:true,mirror:'living'})
  let last
  const beats=[]
  await p.route('**/api/calibration',route=>{
   beats.push(route.request().postDataJSON())
   return route.fulfill({json:{id:'beat',duration:13500}})
  })
  await p.route('**/api/outputs',r=>{
   if(r.request().method()==='GET')return r.fulfill({json:{devices:catalog}})
   const edit=r.request().postDataJSON()
   const d=catalog.find(d=>d.id===edit.id)
   if(edit.add){d.added=true;d.hidden=false}
   if(edit.hidden)d.hidden=true
   if(edit.alias)d.name=edit.alias
   if(edit.offset!=null)d.offset=edit.offset
   let item=state.rooms.find(r=>r.id===d.id)
   if(!item){item=computer(d.id,d.name,d.kind);state.rooms.push(item)}
   Object.assign(item,{bus:d.bus,offset:d.offset,name:d.name})
   if(d.hidden)state.rooms=state.rooms.filter(r=>r.id!==d.id)
   return r.fulfill({json:state})
  })
  await p.route('**/api/state',r=>r.fulfill({json:state}))
  await p.route('**/api/action',r=>{
   last=r.request().postDataJSON()
   return r.fulfill({json:state})
  })
  await p.route('**/api/group',r=>{
   if(r.request().method()==='GET')return r.fulfill({json:{devices:state.rooms.filter(d=>!d.offline&&d.output!=='airplay').map(d=>d.id)}})
   last=r.request().postDataJSON()
   state.group={id:'group-test',name:'全屋播放',members:last.members,player:{...state.rooms[0].player,playing:true},levels:Object.fromEntries(last.members.map(id=>[id,24]))}
   return r.fulfill({json:state})
  })
  const tap=kind=>p.locator('[data-do="'+kind+'"]:visible').first().click()
  const pick=id=>p.locator('[data-choice="'+id+'"]').click()
  await p.goto(url)
  await p.locator('.room[data-output="living"]').waitFor()
  await tap('devices')
  const menu=p.locator('#choice-popup')
  assert.equal(await menu.locator('button').count(),7)
  assert.match(await menu.innerText(),/Windows · USB 音响/)
  assert.match(await menu.innerText(),/此浏览器/)
  assert.match(await menu.innerText(),/跨设备播放可能有延迟/)
  assert.match(await menu.innerText(),/Beta/)
  assert.match(await menu.innerText(),/Mac <书房> · 内置扬声器/)
  assert.ok(await menu.evaluate(el=>el.scrollHeight<=el.clientHeight+1))
  await menu.screenshot({path:root+'/outputs.png'})
  await pick('out-usb')
  await p.locator('.room[data-output="out-usb"]').waitFor()
  await Promise.all([p.waitForResponse(r=>r.url().endsWith('/api/action')),tap('toggle')])
  assert.equal(last.room,'out-usb')
  await tap('settings')
  await p.locator('#sheet [data-speaker]').first().waitFor()
  assert.equal(await p.locator('#sheet [data-speaker]').count(),2)
  assert.match(await p.locator('#sheet').innerText(),/电脑扬声器/)
  await p.keyboard.press('Escape')
  await p.setViewportSize({width:350,height:720})
  await tap('devices')
  await pick('outputs')
  const row=id=>p.locator('.output-row[data-id="'+id+'"]')
  const fit=async()=>assert.ok(await p.locator('#sheet .inside').evaluate(el=>el.scrollWidth<=el.clientWidth+1))
  await row('out-usb').waitFor()
  await fit()
  await p.screenshot({path:root+'/outputs-inventory.png'})
  await p.locator('#outputs [data-pair]').click()
  await p.locator('input[name=computer]').waitFor()
  await fit()
  await p.locator('#back').click()
  await row('out-bt').click()
  await row('out-bt').locator('.pin').waitFor({state:'detached'})
  await row('out-bt').click()
  await p.locator('input[name=alias]').fill('阳台')
  await p.locator('#edit-output .primary').click()
  await row('out-bt').filter({hasText:'阳台'}).click()
  await p.locator('#edit-output [data-hide]').click()
  await row('out-bt').filter({hasText:'恢复'}).waitFor()
  await row('out-air').click()
  await row('out-air').locator('.pin').waitFor({state:'detached'})
  await p.locator('#outputs [data-calibrate]').click()
  const calibration=p.locator('#calibration')
  await calibration.locator('[data-delta="-10"]').click()
  await calibration.locator('.delay-status').filter({hasText:'已保存'}).waitFor()
  assert.equal(catalog[0].offset,-10)
  await calibration.locator('[data-test]').click()
  await calibration.getByText('停止试听').waitFor()
  await fit()
  await p.screenshot({path:root+'/outputs-calibration.png'})
  await calibration.locator('select[name=output]').selectOption('out-mini')
  await calibration.locator('output').filter({hasText:/^0 ms$/}).waitFor()
  assert.deepEqual(beats,[{output:'out-usb',reference:'living'},{stop:'beat'}])
  await p.locator('#sheet .close').click()
  await tap('devices')
  assert.match(await menu.innerText(),/AirPlay · 单独播放/)
  assert.ok(await menu.locator('[data-choice=out-air] .beta').evaluate(el=>{
   const badge=el.getBoundingClientRect(),label=el.closest('b').getBoundingClientRect()
   return badge.width>25&&badge.right<=label.right+1&&badge.left>=label.left
  }),'the protocol badge must remain visible on a narrow screen')
  await menu.screenshot({path:root+'/outputs-airplay.png'})
  await pick('out-mini')
  await p.locator('.room[data-output="out-mini"]').waitFor()
  if(!await p.locator('#keyword').isVisible())await tap('search')
  await p.locator('.phrase').click()
  await p.locator('.search-output').waitFor()
  assert.equal(await p.locator('.search-output bdi').textContent(),'书房电脑')
  await p.keyboard.press('Escape')
  await p.locator('.search-output').waitFor({state:'hidden'})
  await tap('devices')
  await pick('group')
  await p.locator('#group-list label').first().waitFor()
  assert.match(await p.locator('#group-form').innerText(),/跨设备播放可能有延迟/)
  assert.equal(await p.locator('#group-list input[value=out-air]').count(),0)
  await p.locator('#group-form [data-calibrate]').click()
  assert.equal(await p.locator('#calibration [name=output]').inputValue(),'out-mini')
  await p.locator('#back').click()
  assert.equal(await p.locator('#group-list input:checked').inputValue(),'out-mini')
  assert.ok(await p.locator('#sheet .inside').evaluate(el=>el.scrollWidth<=el.clientWidth+1))
  assert.ok(await p.locator('#group-list label i').evaluateAll(items=>items.length===4&&items.every(el=>el.getBoundingClientRect().right<=innerWidth-12)))
  await p.screenshot({path:root+'/outputs-phone.png'})
  await p.locator('#group-list label:has(input[value=living])').click()
  await p.locator('#group-list label:has(input[value=out-usb])').click()
  await p.locator('#group-form .primary').click()
  await p.locator('.room[data-output="group-test"]').waitFor()
  assert.deepEqual(last.members,['living','out-usb','out-mini'])
  assert.equal(last.source,'out-mini')
  await tap('volume')
  await p.locator('#gvol-3').waitFor()
  await p.keyboard.press('Escape')
  delete state.group
  state.rooms[2].offline=true
  await p.reload()
  await tap('devices')
  assert.match(await menu.innerText(),/Windows · 已离线/)
  await pick('group')
  await p.locator('#group-list label').first().waitFor()
  assert.ok(await p.locator('#group-list input[value=out-usb]').isDisabled())
  assert.deepEqual(errors,[])
 }finally{await p.close()}
}
