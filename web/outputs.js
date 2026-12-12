import {$,api,esc,panel,sheet,backPanel,toast} from './ui.js'
import {icon,outputIcon} from './icons.js'
import {outputLabel,standalone} from './format.js'

const beta='<em class="beta">Beta</em>'
const fmt=n=>(n>0?'+':'')+n+' ms'
const field=(title,key,content)=>'<label class="output-field"><span>'+title+'</span><select name="'+key+'">'+content+'</select></label>'
const option=d=>'<option value="'+esc(d.id)+'">'+esc(d.name)+'</option>'

export function outputPanel(actions){
 const abort=new AbortController()
 let rows=[],packages=[],version='',busy=false,loading=false
 panel('添加播放设备',
  '<div id="outputs"><div class="output-tools"><div><b>自动发现</b><small>已接入电脑的音频输出和局域网音箱</small></div>'+
  '<button class="soft" data-pair>'+icon('add',16)+'手动添加</button></div>'+
  '<div class="output-list" aria-live="polite"><p class="group-wait"><span class="spin"></span>正在查找设备…</p></div>'+
  '<p class="warn" role="alert"></p><small class="output-help">在电脑上连接 USB 或蓝牙音箱，等它出现后点「添加」。只添加自己的设备，家人也能使用。AirPlay 和 DLNA 目前仅支持单独播放。</small></div>',()=>{
   clearInterval(timer)
   abort.abort()
  })
 const root=$('#outputs',sheet),list=$('.output-list',root),warning=$('.warn',root)
 $('[data-pair]',root).onclick=()=>pairComputer(actions.state().user.admin,packages)
 function draw(){
  const known=rows.filter(d=>d.added&&!d.hidden)
  const nearby=rows.filter(d=>!d.added)
  const hidden=rows.filter(d=>d.hidden)
  const section=(title,items,action)=>!items.length?'':'<section><h3>'+title+'<span>'+items.length+'</span></h3>'+items.map(d=>{
   const twin=actions.state().rooms.find(r=>r.id===d.mirror)
   const name=twin&&!d.added?twin.name:d.name
   const desc=outputLabel(d)+(d.offset?' · '+fmt(d.offset):'')
   const button=action?'<span class="pin">'+action+'</span>':icon('right',17)
   return '<button class="output-row" data-id="'+esc(d.id)+'" '+(busy?'disabled':'')+'>'+
    '<span class="output-glyph">'+icon(outputIcon(d),21)+'</span><span class="output-copy"><bdi class="one-line">'+esc(name)+'</bdi>'+
    '<small class="one-line">'+esc(desc)+'</small></span>'+(standalone(d)?beta:'')+button+'</button>'
  }).join('')+'</section>'
  list.innerHTML=(known.some(d=>!standalone(d))?'<button class="open-calibration" data-calibrate>'+icon('pulse',19)+'延迟校准'+beta+icon('right',17)+'</button>':'')+
   section('新发现',nearby,'添加')+section('已添加',known,'')+section('已隐藏',hidden,'恢复')+
   (!rows.length?'<p class="output-empty">暂未发现设备，请确认接收端已启动。<br>这里会自动刷新。</p>':'')
 }
 async function refresh(){
  if(loading||busy||!root.isConnected||abort.signal.aborted)return
  loading=true
  try{
   const res=await api('outputs',undefined,abort.signal)
   if(busy||abort.signal.aborted)return
   packages=res.packages||[]
   const key=JSON.stringify(res.devices)
   if(key!==version){
    version=key;rows=res.devices
    draw()
   }
   warning.textContent=''
  }catch(e){if(!abort.signal.aborted)warning.textContent=e.message}
  finally{loading=false}
 }
 list.onclick=async e=>{
  if(busy)return
  if(e.target.closest('[data-calibrate]')){actions.calibrate();return}
  const item=e.target.closest('[data-id]')
  const d=rows.find(v=>v.id===item?.dataset.id)
  if(!d)return
  if(d.added&&!d.hidden){
   deviceEditor(actions,d,()=>{version='';queueMicrotask(refresh)})
   return
  }
  busy=true;item.disabled=true
  const twin=actions.state().rooms.find(r=>r.id===d.mirror)
  const alias=twin&&!d.added?(twin.name+' · '+(d.kind==='dlna'?'DLNA':'AirPlay')).slice(0,40):undefined
  try{
   await actions.edit({id:d.id,add:true,alias})
   toast('已'+(d.hidden?'恢复':'添加')+'「'+(alias||d.name)+'」')
   version=''
  }catch(e){toast(e.message)}
  finally{busy=false;item.disabled=false;refresh()}
 }
 const timer=setInterval(refresh,2800)
 refresh()
}

function pairComputer(admin,packages){
 panel('手动添加','<div class="pair-output"><p>在另一台 Windows 或 Mac 上运行一次接收端，就能选择它连接的扬声器。已接入的电脑无需重复添加。</p>'+
  (admin?'<form id="pair-output">'+field('电脑系统','kind','<option value="windows">Windows</option><option value="mac">macOS</option>')+
   '<label class="output-field">电脑名称<input name="computer" required maxlength="32" placeholder="例如 书房电脑" autocomplete="off"></label>'+
   '<label class="bundle-option"><input type="checkbox" name="bundle" checked>一起下载接收程序</label><small id="receiver-note"></small>'+
   '<p class="warn" role="alert"></p><button class="primary">生成配对配置</button></form>':
   '<p>请在「家庭设置」中登录家庭管理员账号，生成这台电脑的配对配置。</p>')+
  '<small>将 receiver.json 和接收程序放在同一目录。启动后，回到「添加播放设备」选择音箱。每台电脑只需配对一次，请勿转发配置。</small></div>')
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
 const test=audition()
 panel('管理播放设备','<form id="edit-output"><div class="device-caption">'+icon(outputIcon(d),21)+'<bdi>'+esc(outputLabel(d))+'</bdi>'+(standalone(d)?beta:'')+'</div>'+
  (twin?'<small>这是「'+esc(twin.name)+'」的另一种连接，请先暂停原来的播放。</small>':'')+
  '<label class="output-field">设备名称<input name="alias" value="'+esc(d.name)+'" maxlength="40" autocomplete="off"></label>'+
  '<div class="output-actions"><button type="button" data-test class="soft" '+(!d.online?'disabled':'')+'>试听短拍</button>'+
  (!standalone(d)?'<button type="button" class="soft" data-calibrate>延迟校准</button>':'')+'</div>'+
  (standalone(d)?'<small>此连接仅支持单独播放，启动和切歌可能需要几秒。</small>':'')+
  '<p class="warn" role="alert"></p><div class="group-buttons"><button class="text" type="button" data-hide>隐藏设备</button><button class="primary">保存</button></div></form>',
  ()=>{test.close();refresh()})
 const form=$('#edit-output',sheet)
 const warning=$('.warn',form)
 $('[data-test]',form).onclick=e=>test.toggle(e.currentTarget,warning,{output:d.id})
 const adjust=$('[data-calibrate]',form)
 if(adjust)adjust.onclick=async()=>{await test.stop();if(form.isConnected)actions.calibrate(d.id)}
 async function apply(edit){
  for(const b of form.querySelectorAll('button'))b.disabled=true
  try{
   await test.stop()
   await actions.edit({id:d.id,...edit})
   if(form.isConnected)backPanel()
   toast(edit.hidden?'已隐藏，可以在设备管理中恢复':'名称已保存')
  }catch(e){warning.textContent=e.message}
  finally{
   for(const b of form.querySelectorAll('button'))b.disabled=false
   $('[data-test]',form).disabled=!d.online
  }
 }
 $('[data-hide]',form).onclick=()=>apply({hidden:true})
 form.onsubmit=e=>{e.preventDefault();apply({alias:form.elements.alias.value})}
}

function audition(){
 let id='',timer,closed=false,button,label,pending=false
 function reset(){
  clearTimeout(timer);id=''
  if(button){button.textContent=label;button.disabled=false}
 }
 async function stop(){
  if(!id)return
  const old=id
  reset()
  try{await api('calibration',{stop:old})}catch{/* The server owns a short expiry. */}
 }
 return {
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
   finally{pending=false;b.disabled=false}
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
