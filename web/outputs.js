import {$,api,esc,panel,sheet,backPanel,toast} from './ui.js'
import {syncSpeakers} from './account.js'
import {icon,outputIcon} from './icons.js'
import {outputLabel,standalone,voiceLabel} from './format.js'
import {deviceHint,deviceState,connectionHelp,browserOnly} from './devices.js'

const beta='<em class="beta">Beta</em>'
const fmt=n=>(n>0?'+':'')+n+' ms'
const field=(title,key,content)=>'<label class="output-field"><span>'+title+'</span><select name="'+key+'">'+content+'</select></label>'
const option=d=>'<option value="'+esc(d.id)+'">'+esc(d.name)+'</option>'

// Saved outputs can be edited for the household. The separate star is
// personal and also works for Xiaoai speakers and this browser.
function managedRow(d,actions,stars,action=''){
 const {rooms,group,demo,deviceChoice}=actions.state()
 const twin=d.mirror&&!d.added&&rooms.find(r=>r.id===d.mirror)
 const name=esc(twin?.name||d.name)
 const member=group?.members.includes(d.id)
 const status=deviceState(d,actions.connected())
 const current=!action&&d.id===actions.selected()
 const source=d.kind?outputLabel(d):voiceLabel(d,demo)
 const hint=member&&status==='idle'?'已加入全屋播放':status==='idle'||status==='offline'?source:deviceHint(d,demo,actions.connected())
 const description=hint+(d.offset?' · '+fmt(d.offset):'')
 const body='<span class="output-glyph">'+icon(status==='playing'?'equalizer':outputIcon(d),21)+'</span>'+
  '<span class="output-copy"><span><bdi>'+name+'</bdi>'+(current?'<em>当前</em>':'')+(deviceChoice.default===d.id?'<em>默认</em>':'')+'</span>'+
  '<small class="one-line">'+esc(description)+'</small></span>'+(standalone(d)?beta:'')
 const id=esc(d.id)
 const row=d.kind&&action!=='取消隐藏'?'<button class="output-row" data-id="'+id+'" title="'+name+' · '+esc(source)+'">'+body+
  (action?'<span class="pin">'+action+'</span>':'')+'</button>':'<div class="output-row">'+body+'</div>'
 const more='<button class="device-more" data-more="'+id+'" aria-label="'+name+' · 更多操作">'+icon('more')+'</button>'
 const show='<button class="pin" data-show="'+id+'">取消隐藏</button>'
 const star='<button class="device-star" data-favorite="'+id+'" aria-pressed="'+stars.has(d.id)+'" aria-label="常用设备 · '+name+'" title="'+(stars.has(d.id)?'取消常用':'设为常用')+'">'+icon('favorite',21)+'</button>'
 return '<div class="managed-device" data-status="'+status+'">'+row+(action==='取消隐藏'?show:action?'':star+more)+'</div>'
}

// The picker and management list share one set of actions. The selected
// room is never used as an implicit target for an edit.
export function deviceOptions(actions,d){
 const state=actions.state(),admin=state.user.admin
 const preferred=state.deviceChoice.default===d.id
 const row=(action,glyph,label)=>'<button class="setting-row" data-device-action="'+action+'">'+icon(glyph,19)+label+'</button>'
 panel('设备选项','<div class="device-options">'+
  '<div class="device-caption">'+icon(outputIcon(d),22)+'<bdi>'+esc(d.name)+'</bdi></div>'+
  row(preferred?'clear':'default','pin',preferred?'取消默认设备':'设为默认设备')+
  '<small>打开时优先控制默认设备。没有可用的默认设备时，优先选择正在播放的音箱。'+(browserOnly(state)?'当前偏好仅保存在此浏览器。':state.guest?'免登录时，同一音乐身份的访客共用偏好。':'')+'</small>'+
  (d.local?'':row('hide','hide','从我的列表隐藏'))+
  (d.output?row('edit','settings','修改名称与设备设置'):admin&&!d.local?row('rename','settings','修改名称'):'')+
  (admin&&!d.local?row('remove','trash','移除设备'):'')+
  (!admin&&!d.local?'<small>要为全家移除设备，请在家庭设置中登录管理员账号。</small>':'')+
  '<p class="warn" role="alert"></p></div>',()=>queueMicrotask(syncOutputPanel))
 const root=$('.device-options',sheet)
 root.onclick=async e=>{
  const button=e.target.closest('[data-device-action]')
  if(!button)return
  const kind=button.dataset.deviceAction
  if(kind==='remove'){confirmRemoval(actions,[d],root);return}
  if(kind==='rename'){renameSpeaker(actions,d,root);return}
  if(kind==='edit'){
   backPanel()
   const describe=deviceEditor(actions,{...d,kind:d.output,online:!d.offline},()=>{
    syncQuickEditor=null
    queueMicrotask(syncOutputPanel)
   })
   syncQuickEditor=()=>describe(actions.state().rooms.map(r=>({id:r.id,online:!r.offline})))
   return
  }
  for(const b of root.querySelectorAll('button'))b.disabled=true
  try{
   await actions.devices(kind,[d.id])
   if(root.isConnected)backPanel()
   if(kind==='hide')toast('已隐藏「'+d.name+'」',{undo:()=>actions.devices('show',[d.id])})
   else toast(kind==='clear'?'已取消默认设备':'下次打开将优先控制「'+d.name+'」')
  }catch(err){
   $('.warn',root).textContent=err.message
   for(const b of root.querySelectorAll('button'))b.disabled=false
  }
 }
}

function renameSpeaker(actions,d,parent){
 panel('修改名称','<form id="rename-device"><label class="output-field">设备名称<input required name="alias" maxlength="40" value="'+esc(d.name)+'"></label>'+
  '<small>仅修改在听里全家看到的名称，小米账号中的名称保持不变。</small><p class="warn" role="alert"></p><button class="primary">保存</button></form>')
 const form=$('#rename-device',sheet)
 form.onsubmit=async e=>{
  e.preventDefault()
  const submit=$('.primary',form)
  submit.disabled=true
  try{
   await actions.devices('rename',[d.id],form.elements.alias.value)
   if(form.isConnected)backPanel()
   if(parent.isConnected)backPanel()
   toast('名称已保存')
  }catch(err){$('.warn',form).textContent=err.message;submit.disabled=false}
 }
}

function batchRemoval(actions,devices){
 panel('批量管理','<form id="batch-devices"><small>选择要从全家设备列表中移除的设备。</small>'+
  devices.map(d=>'<label class="setting-row"><input type="checkbox" value="'+esc(d.id)+'">'+icon(outputIcon(d),19)+'<bdi>'+esc(d.name)+'</bdi></label>').join('')+
  '<button class="primary remove-devices" disabled>移除所选设备</button></form>',()=>queueMicrotask(syncOutputPanel))
 const form=$('#batch-devices',sheet),submit=$('.primary',form)
 const selected=()=>[...form.querySelectorAll('input:checked')].map(b=>devices.find(d=>d.id===b.value))
 form.onchange=()=>{
  const n=selected().length
  submit.disabled=!n
  submit.textContent=n?'移除所选设备（'+n+'）':'移除所选设备'
 }
 form.onsubmit=e=>{e.preventDefault();confirmRemoval(actions,selected(),form)}
}

function confirmRemoval(actions,devices,parent){
 const title=devices.length===1?'移除设备？':'移除这 '+devices.length+' 台设备？'
 panel(title,'<div id="confirm-removal"><bdi>'+devices.map(d=>esc(d.name)).join('、')+'</bdi>'+
  '<p>移除后，所有家庭成员都无法在在听中使用所选设备。不会解绑账号或重置音箱。管理员可在「设备管理」中恢复。</p>'+
  '<p class="warn" role="alert"></p><div class="group-buttons"><button class="soft">取消</button><button class="primary remove-devices">确认移除</button></div></div>')
 const root=$('#confirm-removal',sheet),submit=$('.primary',root)
 $('.soft',root).onclick=backPanel
 submit.onclick=async()=>{
  submit.disabled=true
  try{
   await actions.devices('remove',devices.map(d=>d.id))
   if(root.isConnected)backPanel()
   if(parent.isConnected)backPanel()
   toast('已移除 '+devices.length+' 台设备，可在设备管理中恢复')
  }catch(err){$('.warn',root).textContent=err.message;submit.disabled=false}
 }
}

let syncPanel,syncQuickEditor
export function syncOutputPanel(){syncPanel?.();syncQuickEditor?.()}
export function outputPanel(actions){
 const abort=new AbortController()
 const {mi,demo,outputManagement:manage}=actions.state(),favorites=actions.favorites()
 const sync=mi&&!demo?'<button class="text" data-sync-mi>'+icon('sync',17)+'同步小米音箱</button>':''
 let rows=null,packages=[],busy=false,loading=false,lastHTML='',showNew=null,bluetooth=false,editor
 panel('设备管理',
  '<div id="outputs">'+(manage?'<div class="output-tools"><div class="platform-tabs" role="group" aria-label="筛选播放设备">'+
  '<button data-filter="all" aria-pressed="true">全部</button><button data-filter="bluetooth" aria-pressed="false">'+icon('bluetooth',17)+'蓝牙</button></div>'+
  sync+'<button class="soft" data-pair>'+icon('add',16)+'手动添加</button></div>'+
  '<small class="bluetooth-help" hidden>在运行接收端的电脑上连接蓝牙音箱，无需和服务器配对。点「添加」后，家人也能选用这台音箱。</small>':'')+
  (manage?'':sync)+'<small class="favorite-help">'+icon('favorite',16)+'星标方便查找。点「⋯」设为默认或隐藏设备。</small>'+
  '<p class="warn" role="alert"></p><div class="output-list"></div>'+
  (manage?'<small class="output-help">在电脑连接 USB 或蓝牙音箱后，等它出现在「新发现」中。添加、改名和移除会影响全家。AirPlay 和 DLNA 仅支持单独播放。</small>':'')+'</div>',()=>{
   syncPanel=null
   clearInterval(timer)
   abort.abort()
  })
 const root=$('#outputs',sheet),list=$('.output-list',root),warning=$('.warn',root)
 if(manage)$('[data-pair]',root).onclick=()=>pairComputer(actions.state().user.admin,packages)
 const syncButton=$('[data-sync-mi]',root)
 if(syncButton)syncButton.onclick=()=>syncSpeakers(syncButton,actions.refresh,actions.state().user.admin)
 const filters=root.querySelectorAll('[data-filter]')
 for(const button of filters)button.onclick=()=>{
  if(busy||button.getAttribute('aria-pressed')==='true')return
  bluetooth=button.dataset.filter==='bluetooth'
  if(syncButton)syncButton.hidden=bluetooth
  showNew=null
  for(const item of filters)item.setAttribute('aria-pressed',String(item===button))
  $('.bluetooth-help',root).hidden=!bluetooth
  $('.output-help',root).hidden=bluetooth
  draw()
 }
 function draw(){
  if(!root.isConnected||busy)return
  const {rooms,deviceChoice,removedDevices,user}=actions.state()
  const stars=favorites.read()
  const catalog=bluetooth?(rows||[]).filter(d=>d.bus==='bluetooth'):(rows||[])
  const known=catalog.filter(d=>d.added&&!d.hidden&&!removedDevices?.[d.id]&&rooms.some(r=>r.id===d.id)).map(d=>({...d,output:d.kind,offline:!d.online,player:rooms.find(r=>r.id===d.id)?.player}))
  const devices=bluetooth?known:[...rooms.filter(d=>!d.output||!rows),...known,actions.local()]
  const nearby=catalog.filter(d=>!d.added)
  const hidden=catalog.filter(d=>d.hidden)
  const visible=devices.filter(d=>!deviceChoice.hidden?.includes(d.id))
  const personal=devices.filter(d=>deviceChoice.hidden?.includes(d.id))
  const removed=bluetooth?[]:Object.entries(removedDevices||{})
  const restore=removed.map(([id,name])=>'<button class="setting-row" data-restore="'+esc(id)+'"><bdi>'+esc(name)+'</bdi><span class="pin">恢复</span></button>').join('')
  const batch=user.admin&&devices.filter(d=>!d.local).length>1?'<button class="text" data-batch>批量管理</button>':''
  const entries=(items,action)=>items.map(d=>managedRow(d,actions,stars,action)).join('')
  const section=(title,items,action='')=>!items.length?'':'<section><h3>'+title+'<span>'+items.length+'</span></h3>'+entries(items,action)+'</section>'
  const expanded=showNew??!known.length
  const discover=nearby.length?'<button class="open-discovery" data-discover aria-expanded="'+expanded+'" aria-controls="new-outputs">'+
   icon('add',18)+'新发现 '+nearby.length+' 台'+icon('down',16)+'</button><div id="new-outputs"'+(expanded?'':' hidden')+'>'+entries(nearby,'添加')+'</div>':''
  const adjust=known.some(d=>!standalone(d))?'<button class="open-calibration" data-calibrate>'+icon('pulse',18)+'延迟校准'+beta+'</button>':''
  const html=(discover||adjust||batch?'<div class="output-shortcuts">'+batch+discover+adjust+'</div>':'')+
   section('播放设备',visible.filter(d=>!d.offline))+section('已离线',visible.filter(d=>d.offline))+
   section('我隐藏的设备',personal,'取消隐藏')+
   (restore||hidden.length?'<section><h3>已移除的设备<span>'+(removed.length+hidden.length)+'</span></h3>'+restore+entries(hidden,'恢复')+'</section>':'')+
   (bluetooth&&rows&&!catalog.length?'<p class="output-empty">暂未发现蓝牙音频设备。<br>请确认音箱出现在电脑的声音输出列表里。<br>首次接入电脑，请点「手动添加」。<br>这里会自动刷新。</p>':'')+
   (manage&&!rows&&!warning.textContent?'<p class="group-wait"><span class="spin"></span>正在查找设备…</p>':'')
  if(lastHTML===html)return
  lastHTML=html
  const active=list.contains(document.activeElement)?document.activeElement.dataset:null
  list.innerHTML=html
  if(active){
   const key=Object.keys(active)[0]
   const target=[...list.querySelectorAll('button')].find(b=>b.dataset[key]===active[key])
   target?.focus({preventScroll:true})
  }
 }
 async function refresh(){
  if(loading||busy||(!root.isConnected&&!editor)||abort.signal.aborted)return
  loading=true
  try{
   const res=await api('outputs',undefined,abort.signal)
   if(busy||abort.signal.aborted)return
   packages=res.packages||[]
   rows=res.devices
   warning.textContent=''
   if(editor)editor(rows)
   else draw()
  }catch(e){if(!abort.signal.aborted){warning.textContent=e.message;draw()}}
  finally{loading=false}
 }
 list.onclick=async e=>{
  if(busy)return
  const discover=e.target.closest('[data-discover]')
  if(discover){
   showNew=discover.getAttribute('aria-expanded')!=='true'
   draw()
   return
  }
  const button=e.target.closest('button')
  if(!button)return
  const {more,restore,show}=button.dataset
  const devices=actions.state().rooms
  if(button.hasAttribute('data-batch')){
   batchRemoval(actions,devices.filter(d=>!bluetooth||d.bus==='bluetooth'))
   return
  }
  if(more){
   const target=more==='local'?actions.local():devices.find(d=>d.id===more)
   if(target)deviceOptions(actions,target)
   else toast('设备列表已变化，请重新选择')
   return
  }
  if(restore||show){
   busy=true
   button.disabled=true
   try{
    await actions.devices(restore?'restore':'show',[restore||show])
    toast(restore?'已恢复，设备可用时会出现在列表中':'已取消隐藏')
   }catch(err){toast(err.message)}
   finally{busy=false;button.disabled=false;draw();if(manage)refresh()}
   return
  }
  const star=e.target.closest('[data-favorite]')
  if(star){
   try{
    favorites.set(star.dataset.favorite,star.getAttribute('aria-pressed')!=='true')
    draw()
   }catch{toast('常用设备未保存，请允许浏览器使用本地存储')}
   return
  }
  if(e.target.closest('[data-calibrate]')){
   const targets=rows.filter(d=>d.bus==='bluetooth'&&d.added&&!d.hidden)
   actions.calibrate(bluetooth?(targets.find(d=>d.online)||targets[0])?.id:undefined)
   return
  }
  const item=e.target.closest('[data-id]')
  const d=rows?.find(v=>v.id===item?.dataset.id)
  if(!d)return
  if(d.added&&!d.hidden){
   editor=deviceEditor(actions,d,()=>{editor=null;queueMicrotask(refresh)})
   return
  }
  busy=true;item.disabled=true
  const twin=actions.state().rooms.find(r=>r.id===d.mirror)
  const alias=twin&&!d.added?(twin.name+' · '+(d.kind==='dlna'?'DLNA':'AirPlay')).slice(0,40):undefined
  try{
   await actions.edit({id:d.id,add:true,alias})
   toast('已'+(d.hidden?'恢复':'添加')+'「'+(alias||d.name)+'」')
  }catch(e){toast(e.message)}
  finally{busy=false;item.disabled=false;refresh()}
 }
 syncPanel=draw
 window.addEventListener('storage',e=>{if(!e.key||e.key===favorites.key)draw()},{signal:abort.signal})
 const timer=manage?setInterval(refresh,2800):null
 draw()
 if(manage)refresh()
}

function pairComputer(admin,packages){
 panel('手动添加','<div class="pair-output"><p>在连接音箱的 Windows 或 Mac 上保持接收端运行。已接入的电脑无需重复添加。</p>'+
  (admin?'<form id="pair-output">'+field('电脑系统','kind','<option value="windows">Windows</option><option value="mac">macOS</option>')+
   '<label class="output-field">电脑名称<input name="computer" required maxlength="32" placeholder="例如 书房电脑" autocomplete="off"></label>'+
   '<label class="bundle-option"><input type="checkbox" name="bundle" checked>一起下载接收程序</label><small id="receiver-note"></small>'+
   '<p class="warn" role="alert"></p><button class="primary">生成配对配置</button></form>':
   '<p>请在「家庭设置」中登录家庭管理员账号，生成这台电脑的配对配置。</p>')+
  '<small>将 receiver.json 和接收程序放在同一目录。启动后，回到「设备管理」选择音箱。每台电脑只需配对一次，请勿转发配置。</small></div>')
 const form=$('#pair-output',sheet)
 if(!form)return
 const kind=form.elements.kind,bundle=form.elements.bundle
 function options(){
  bundle.disabled=!packages.includes(kind.value)
  bundle.closest('label').hidden=bundle.disabled
  $('#receiver-note',form).textContent=bundle.disabled?'请先准备好「在听」接收程序和 FFmpeg。':
   (kind.value==='mac'?'适用于 Apple 芯片的 Mac。':'适用于 64 位 Windows。')+'请另行安装 FFmpeg。'
  $('.primary',form).textContent=!bundle.disabled&&bundle.checked?'生成并下载配对包':'下载配对配置'
 }
 kind.onchange=bundle.onchange=options
 options()
 form.onsubmit=async e=>{
  e.preventDefault()
  const submit=$('.primary',form)
  if(submit.disabled)return
  submit.disabled=true
  try{
   const zip=!bundle.disabled&&bundle.checked
   const os=kind.value
   const config=await api('outputs/pair',{name:form.elements.computer.value.trim(),kind:os,bundle:zip})
   const data=zip?config:new Blob([JSON.stringify(config,null,2)],{type:'application/json'})
   const filename=zip?'zaiting-output-'+os+'.zip':'receiver.json'
   form.innerHTML='<p>'+(zip?'配对包已生成，请解压后按包内说明启动接收端。':'配对配置已生成，请保存到接收程序所在目录。')+'</p><button class="primary" type="button">重新下载</button>'
   $('button',form).onclick=()=>{
    const link=document.createElement('a')
    link.href=URL.createObjectURL(data)
    link.download=filename
    link.click()
    setTimeout(()=>URL.revokeObjectURL(link.href),10000)
   }
   $('button',form).click()
  }catch(err){$('.warn',form).textContent=err.message;submit.disabled=false}
 }
}

function deviceEditor(actions,d,refresh){
 const twin=actions.state().rooms.find(r=>r.id===d.mirror)
 const test=audition(()=>!d.online)
 panel('管理播放设备','<form id="edit-output"><div class="device-caption" aria-live="polite">'+icon(outputIcon(d),21)+'<bdi>'+esc(outputLabel(d))+'</bdi>'+(standalone(d)?beta:'')+'</div>'+
  '<small class="output-status'+(d.bus==='bluetooth'?' bluetooth-status':'')+'"></small>'+
  (twin?'<small>这是「'+esc(twin.name)+'」的另一种连接，请先暂停原来的播放。</small>':'')+
  '<label class="output-field">设备名称<input name="alias" value="'+esc(d.name)+'" maxlength="40" autocomplete="off"></label>'+
  '<div class="output-actions"><button type="button" data-test class="soft" '+(!d.online?'disabled':'')+'>试听短拍</button>'+
  (!standalone(d)?'<button type="button" class="soft" data-calibrate>延迟校准</button>':'')+'</div>'+
  (standalone(d)?'<small>此连接仅支持单独播放，启动和切歌可能需要几秒。</small>':'')+
  '<small>修改名称对全家生效。</small>'+
  '<p class="warn" role="alert"></p><div class="group-buttons"><button class="primary">保存</button></div></form>',
  ()=>{test.close();refresh()})
 const form=$('#edit-output',sheet)
 const warning=$('.warn',form)
 const listen=$('[data-test]',form)
 listen.onclick=()=>test.toggle(listen,warning,{output:d.id})
 const adjust=$('[data-calibrate]',form)
 if(adjust)adjust.onclick=async()=>{await test.stop();if(form.isConnected)actions.calibrate(d.id)}
 async function apply(edit){
  for(const b of form.querySelectorAll('button'))b.disabled=true
  try{
   await test.stop()
   await actions.edit({id:d.id,...edit})
   if(form.isConnected)backPanel()
   toast('名称已保存')
  }catch(e){warning.textContent=e.message}
  finally{
   for(const b of form.querySelectorAll('button'))b.disabled=false
   listen.disabled=!d.online
  }
 }
 form.onsubmit=e=>{e.preventDefault();apply({alias:form.elements.alias.value})}
 const status=$('.output-status',form)
 function describe(){
  status.hidden=d.online&&d.bus!=='bluetooth'
  status.textContent=status.hidden?'':d.online?'播放时请保持电脑唤醒。蓝牙和 USB 各自保存队列、音量和延迟。':connectionHelp(d)
 }
 describe()
 // Keep the alias draft and any in-flight audition intact across a reconnect.
 return rows=>{
  const online=!!rows.find(item=>item.id===d.id)?.online
  if(online===d.online)return
  d={...d,online}
  $('.device-caption bdi',form).textContent=outputLabel(d)
  describe()
  if(!test.active&&!$('.primary',form).disabled)listen.disabled=!online
 }
}

function audition(disabled=()=>false){
 let id='',timer,closed=false,button,label,pending=false
 function reset(){
  clearTimeout(timer);id=''
  if(button){button.textContent=label;button.disabled=disabled()}
 }
 async function stop(){
  if(!id)return
  const old=id
  reset()
  try{await api('calibration',{stop:old})}catch{/* The server owns a short expiry. */}
 }
 return {
  get active(){return pending||!!id},
  stop,
  close(){closed=true;stop()},
  async toggle(b,warning,body){
   if(pending)return
   warning.textContent=''
   if(id){await stop();return}
   pending=true;button=b;label=b.textContent;b.disabled=true;b.textContent='正在连接…'
   try{
    const next=await api('calibration',body)
    id=next.id
    if(closed){await stop();return}
    b.textContent='停止试听'
    timer=setTimeout(reset,next.duration+100)
   }catch(e){warning.textContent=e.message;reset()}
   finally{pending=false;b.disabled=!id&&disabled()}
  }
 }
}

export function calibrate(actions,preferred){
 const test=audition()
 const rooms=actions.state().rooms.filter(d=>!standalone(d))
 const outputs=rooms.filter(d=>d.output)
 if(!outputs.length){toast('请先添加一台电脑音响');return}
 const initial=outputs.find(d=>d.id===preferred)||outputs.find(d=>!d.offline)||outputs[0]
 panel('延迟校准','<div id="calibration"><div class="sync-note">'+beta+'<span>跨设备播放可能有延迟。一起听节拍，调到两声听起来像一声。</span></div>'+
  '<div class="output-pair">'+field('调节这台','output',outputs.map(option).join(''))+field('参考音箱','reference','')+'</div>'+
  '<div class="delay-card"><div class="delay-value"><button class="soft" data-delta="-10" aria-label="提前 10 毫秒">−10</button><output for="delay"></output><button class="soft" data-delta="10" aria-label="延后 10 毫秒">+10</button></div>'+
  '<input type="range" min="-1000" max="1000" step="5" id="delay" aria-label="播放偏移，毫秒">'+
  '<div class="delay-axis"><span>提前</span><button class="text" data-reset>归零</button><span>延后</span></div></div>'+
  '<p class="delay-tip"></p><p class="warn" role="alert"></p><button class="primary" data-test>试听节拍 · 约 12 秒</button><small class="delay-status" role="status"></small></div>',
  ()=>{test.close();clearTimeout(timer);save()})
 const root=$('#calibration',sheet),slider=$('#delay',root),status=$('.delay-status',root)
 const target=$('[name=output]',root),ref=$('[name=reference]',root),warning=$('.warn',root),listen=$('[data-test]',root)
 let timer,saving=false
 const changes=new Map()
 const offsets=new Map(outputs.map(d=>[d.id,d.offset||0]))
 function display(n){
  slider.value=n
  slider.style.setProperty('--progress',(n+1000)/20+'%')
  $('output',root).textContent=fmt(n)
  slider.setAttribute('aria-valuetext',fmt(n))
  for(const b of root.querySelectorAll('[data-delta]'))b.disabled=Math.abs(n+Number(b.dataset.delta))>1000
  $('[data-reset]',root).disabled=n===0
 }
 function select(){
  const current=outputs.find(d=>d.id===target.value)
  const others=rooms.filter(d=>!d.offline&&d.id!==current.id)
  const prev=ref.value
  ref.innerHTML=others.map(option).join('')||'<option value="">暂无参考音箱</option>'
  if(others.some(d=>d.id===prev))ref.value=prev
  ref.disabled=!others.length
  listen.disabled=!!current.offline||!others.length
  display(offsets.get(current.id))
  $('.delay-tip',root).textContent='「'+current.name+'」慢了就提前，快了就延后。也可以听着正在播放的音乐调节。'
  warning.textContent=''
  status.textContent=current.offline?'设备已离线，保存后下次连接生效':!others.length?'先连接另一台音箱即可试听':'按设备自动保存，蓝牙重连后可能需要微调'
 }
 async function save(){
  if(saving||!changes.size)return
  saving=true
  while(changes.size){
   const [id,offset]=changes.entries().next().value
   changes.delete(id)
   try{
    await actions.edit({id,offset})
    if(id===target.value&&!changes.has(id))status.textContent='已保存 · '+fmt(offset)
   }catch(e){
    if(root.isConnected){warning.textContent=e.message;status.textContent='校准值未保存'}
    else toast(e.message)
   }
  }
  saving=false
 }
 function update(n){
  display(n)
  offsets.set(target.value,n)
  changes.set(target.value,n)
  status.textContent='正在保存…'
  warning.textContent=''
  clearTimeout(timer);timer=setTimeout(save,180)
 }
 target.value=initial.id
 target.onchange=async()=>{await test.stop();select()}
 ref.onchange=()=>test.stop()
 slider.oninput=()=>update(Number(slider.value))
 slider.onchange=save
 for(const b of root.querySelectorAll('[data-delta]'))b.onclick=()=>update(Number(slider.value)+Number(b.dataset.delta))
 $('[data-reset]',root).onclick=()=>update(0)
 listen.onclick=async()=>{
  // Freeze the selected pair during the handshake. The slider stays live.
  target.disabled=ref.disabled=true
  try{await test.toggle(listen,warning,{output:target.value,reference:ref.value})}
  finally{target.disabled=ref.disabled=false}
 }
 select()
}
