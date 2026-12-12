import {$,esc,api,panel,sheet,toast,dismiss,backPanel} from './ui.js'
import {icon,outputIcon} from './icons.js'
import {links,bindLinks,loginFields,accessSettings,bindAccess} from './account.js'
import {voiceLabel} from './format.js'

function confirmPanel(title,text,button,fn){
 panel(title,'<p>'+esc(text)+'</p><div class="buttons"><button class="soft">取消</button><button class="primary">'+esc(button)+'</button></div>')
 $('.soft',sheet).onclick=backPanel
 $('.primary',sheet).onclick=async e=>{
  const button=e.currentTarget
  button.disabled=true
  try{await fn(button)}catch(err){toast(err.message);button.disabled=false}
 }
}

function memberForm(s,member,done){
 panel(member?'重设家庭密码':'添加家庭成员','<form id="member-form">'+loginFields(false,true)+'</form>')
 const form=$('#member-form')
 if(member){
  form.elements.name.value=member.name
  form.elements.name.readOnly=true
  $('button',form).textContent='更新密码'
  form.insertAdjacentHTML('afterbegin','<p>保存后该成员要重新登录。</p>')
 }
 form.onsubmit=async e=>{
  e.preventDefault()
  const data=Object.fromEntries(new FormData(form))
  if(member)data.id=member.id
  $('button',form).disabled=true
  try{
   await api('members',data)
   if(data.id===s.user.id){location.reload();return}
   toast(member?'密码已更新':'已添加成员，可用新成员名登录')
   await done()
  }catch(err){$('.warn',form).textContent=err.message}
  finally{$('button',form).disabled=false}
 }
}

function voiceSwitch(d,standalone=false){
 const name=esc(d.name)
 return '<label class="voice-switch"><span>'+icon(standalone?'equalizer':'speaker',20)+
  '<bdi class="one-line">'+(standalone?'小爱点歌':name)+'</bdi></span>'+
  '<input type="checkbox" role="switch" aria-label="'+name+'的小爱点歌" data-speaker="'+esc(d.id)+'" '+(d.voice?'checked':'')+'></label>'
}
function bindVoice(refresh,onSaved){
 const notice='zaiting:voice-notice'
 for(const input of sheet.querySelectorAll('[data-speaker]'))input.onchange=async()=>{
  const enabled=input.checked
  const save=async()=>{
   input.disabled=true
   try{
    await api('speaker',{id:input.dataset.speaker,voice:enabled})
    input.checked=enabled
    if(enabled)try{localStorage.setItem(notice,'1')}catch{}
    onSaved?.(enabled)
    await refresh()
   }finally{input.disabled=false}
  }
  let seen=false
  try{seen=localStorage.getItem(notice)==='1'}catch{}
  if(enabled&&!seen){
   input.checked=false
   confirmPanel('开启小爱点歌？','在听会读取这台音箱最近的小爱对话来识别音乐指令，不保存对话原文。','开启',async button=>{await save();if(button.isConnected)backPanel()})
   return
  }
  try{await save()}catch(err){input.checked=!enabled;toast(err.message)}
 }
}
export function settings(s,refresh,diagnose,manageOutputs){
 const tools='<button class="setting-row" data-do="diagnostics">'+icon('pulse')+'播放诊断'+icon('right',16)+'</button>'
 const wire=()=>{$('[data-do=diagnostics]',sheet).onclick=diagnose}
 const done=async()=>{await refresh();dismiss()}
 if(s.demo){
  panel('静音体验','<p>这里用 20 首示例曲目模拟客厅和书房，不连接服务账号，也不会发出声音。</p><div class="subhead">模拟音箱</div>'+s.rooms.map(d=>'<div class="setting-row">'+icon('speaker')+esc(d.name)+' · '+esc(d.hardware)+'</div>').join('')+tools)
  wire()
  return
 }
 const admin=s.user.admin
 const identity=s.guest?'':'<div class="member-head"><span class="avatar">'+icon('person',20)+'</span><div><bdi>'+esc(s.user.name)+'</bdi><small>'+(admin?'管理员':'家庭成员')+'</small></div><button class="text" data-link="out">退出登录</button></div>'
 let html=identity+links(s)
 const speakers=s.rooms.filter(d=>!d.output),computers=s.rooms.filter(d=>d.output&&['windows','mac'].includes(d.output))
 if(admin&&(s.mi||speakers.length)){
  html+='<div class="subhead">小爱点歌'+(s.mi?'<button class="text" data-link="sync">同步音箱</button>':'')+'</div>'+speakers.map(d=>voiceSwitch(d)).join('')
 }
 if(computers.length){
  html+='<div class="subhead">电脑扬声器</div>'+computers.map(d=>'<div class="setting-row">'+icon(outputIcon(d))+esc(d.name)+' · '+(d.offline?'已离线':'在线')+'</div>').join('')+
   '<p>电脑登录后会自动连接。这里调节的是「在听」的播放音量，电脑的系统音量保持不变。</p>'
 }
 if(s.outputManagement&&manageOutputs)html+='<button class="setting-row" data-manage>'+icon('add')+'添加与管理播放设备'+icon('right',16)+'</button>'
 html+=accessSettings(s)
 if(admin)html+='<details id="household-members" '+(s.guestAccess?'':'open')+'><summary>家庭成员</summary>'+
  s.members.map((m,i)=>'<div class="setting-row">'+icon('person')+esc(m.name)+'<button class="text" data-person="'+i+'">重设密码</button></div>').join('')+
  '<button class="text" id="invite">添加成员</button></details>'
 if(admin&&(s.music.linked||s.mi))html+='<details><summary>管理连接</summary>'+(s.music.linked?'<button class="text" data-unlink="music">断开家庭网易云账号</button>':'')+(s.mi?'<button class="text" data-unlink="mi">断开家庭小米账号</button>':'')+'</details>'
 panel('家庭设置',html+tools)
 if($('[data-manage]',sheet))$('[data-manage]',sheet).onclick=manageOutputs
 wire()
 bindLinks(sheet,done)
 bindAccess(refresh)
 $('#invite')?.addEventListener('click',()=>memberForm(s,null,done))
 bindVoice(refresh)
 for(const b of sheet.querySelectorAll('[data-person]'))b.onclick=()=>memberForm(s,s.members[+b.dataset.person],done)
 for(const b of sheet.querySelectorAll('[data-unlink]'))b.onclick=()=>{
  const type=b.dataset.unlink
  confirmPanel('确认断开连接？',type==='mi'?'将断开全家的音箱和小爱点歌。':'家里的音箱和本机都将无法继续从这个账号获取音乐。只有管理员可以重新连接。','断开连接',async()=>{await api(type+'/unlink',{});await done()})
 }
}

export function voice(s,room,send,refresh){
 const hints=['随便放点音乐','播放我喜欢的音乐','播放邓紫棋的泡沫','下一首播放成都','只播放晴天','播放周杰伦的歌','换一首','继续播放','单曲循环','列表循环','随机播放','顺序播放']
 panel('一句话点歌','<div class="voice-header">'+icon('equalizer')+'<b>'+esc(room.name)+'</b><small>'+esc(voiceLabel(room,s.demo))+'</small></div>'+
 '<p>'+(room.local?'文字点歌只在当前网页播放，关闭标签页会停止本机播放。':s.demo?'输入一句话，试试小爱会怎么排歌，全程静音。':room.members?'发送后会控制整个组合。也可以对组合中已开启点歌的小爱说话。':room.output?'在这里输入一句话，控制选中的播放设备。':room.voice?'说给小爱听，或在这里输入一句话。发送后会控制这台音箱。':'可以在这里输入一句话控制音箱。启用小爱点歌后，也可以直接对音箱说。')+'</p>'+
 '<form id="request" class="lookup"><input name="phrase" aria-label="点歌指令" placeholder="播放周杰伦的晴天" maxlength="100" required autocomplete="off"><button class="primary">发送</button></form>'+
 '<div class="examples">'+hints.map(h=>'<button class="soft">'+h+'</button>').join('')+'</div>'+
 (!room.local&&!room.members&&!s.demo&&s.user.admin?voiceSwitch(room,true):''))
 const form=$('#request')
 const input=form.elements.phrase
 for(const b of sheet.querySelectorAll('.examples button'))b.onclick=()=>{input.value=b.textContent;input.focus()}
 form.onsubmit=async e=>{
  e.preventDefault()
  const btn=$('button',form)
  btn.disabled=true
  if(await send({kind:'speak',query:input.value.trim()})&&form.isConnected)dismiss()
  btn.disabled=false
 }
 const status=$('.voice-header small',sheet)
 bindVoice(refresh,enabled=>{status.textContent=enabled?'正在连接小爱':'小爱未接入'})
}
export function volume(room,send){
 if(room.local&&!room.canSetVolume){panel('本机音量','<p>请用这台设备的音量键调节声音。</p>');return}
 const v=room.player.volume
 if(v>=0){
  panel('音量 · '+room.name,'<div class="vol">'+icon('volume')+'<input id="quick-level" aria-label="音量" data-output="'+esc(room.id)+'" type="range" min="0" max="100" value="'+v+'" style="--progress:'+v+'%"><output for="quick-level">'+v+'%</output></div>')
  return
 }
 panel('音量 · '+room.name,'<form id="level"><div class="vol">'+icon('volume')+'<input type="range" aria-label="音量" min="0" max="100" value="'+(v>=0?v:20)+'"><b></b></div><p>'+(room.local?'只调节当前网页的音量。':v<0?'音箱还没有上报音量，调整后再应用。':'把音量调到 0 可以静音。')+'</p><button class="primary" '+(v<0?'disabled':'')+'>应用音量</button></form>')
 const form=$('#level'),input=$('input',form),button=$('button',form)
 const update=()=>{input.style.setProperty('--progress',input.value+'%');$('b',form).textContent=input.value+'%'}
 update()
 input.oninput=()=>{update();button.disabled=false}
 form.onsubmit=async e=>{
  e.preventDefault();button.disabled=true
  if(await send({kind:'volume',value:+input.value})&&form.isConnected)dismiss()
  button.disabled=false
 }
}
