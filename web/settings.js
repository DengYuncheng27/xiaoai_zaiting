import {$,esc,api,panel,sheet,toast,dismiss,backPanel} from './ui.js'
import {channel,endpoint,platforms,homeProfile,canLink} from './platforms.js'
import {avatar} from './avatars.js'
import {icon} from './icons.js'
import {links,bindLinks,loginFields,accessSettings,bindAccess} from './account.js'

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

function voiceSwitch(d){
 const name=esc(d.name)
 return '<label class="voice-switch"><span>'+icon('speaker',20)+
  '<bdi class="one-line">'+name+'</bdi></span>'+
  '<input type="checkbox" role="switch" aria-label="'+name+'的小爱点歌" data-speaker="'+esc(d.id)+'" '+(d.voice?'checked':'')+'></label>'
}
function bindVoice(refresh){
 const notice='zaiting:voice-notice:shared'
 for(const input of sheet.querySelectorAll('[data-speaker]'))input.onchange=async()=>{
  const enabled=input.checked
  const save=async()=>{
   input.disabled=true
   try{
    await api('speaker',{id:input.dataset.speaker,voice:enabled})
    input.checked=enabled
    if(enabled)try{localStorage.setItem(notice,'1')}catch{}
    await refresh()
   }finally{input.disabled=false}
  }
  let seen=false
  try{seen=localStorage.getItem(notice)==='1'}catch{}
  if(enabled&&!seen){
   input.checked=false
   confirmPanel('开启小爱点歌？','在听会读取这台音箱最近的小爱对话。识别出的音乐指令会在播放诊断中短暂显示，家庭成员和免登录访客都能看到。不会录音或将指令写入磁盘。','开启',async button=>{await save();if(button.isConnected)backPanel()})
   return
  }
  try{await save()}catch(err){input.checked=!enabled;toast(err.message)}
 }
}
function voicePicker(s){
 if(!(s.profiles?.length>1))return ''
 return '<label class="voice-profile">小爱点歌身份<select id="voice-profile">'+s.profiles.map(p=>
  '<option value="'+esc(p.id)+'" '+(p.id===s.voiceProfile?'selected':'')+'>'+esc(p.name)+'</option>').join('')+
  '</select><small>用这个身份点歌和读歌单，网页切换身份不影响小爱。</small></label>'
}
export function settings(s,refresh,diagnose,manageOutputs,pick){
 const devices=manageOutputs?'<button class="setting-row" data-manage>'+icon('devices')+'设备管理<small>'+(s.outputManagement?'默认设备、添加与校准':'默认设备与列表')+'</small>'+icon('right',16)+'</button>':''
 const tools=devices+'<button class="setting-row" data-do="diagnostics">'+icon('pulse')+'播放诊断'+icon('right',16)+'</button>'
 const wire=()=>{
  $('[data-do=diagnostics]',sheet).onclick=diagnose
  if(manageOutputs)$('[data-manage]',sheet).onclick=manageOutputs
 }
 const done=async()=>{await refresh();dismiss()}
 if(s.demo){
  panel('静音体验','<p>这里用 20 首示例曲目模拟客厅和书房，不连接服务账号，也不会发出声音。</p><div class="subhead">模拟音箱</div>'+s.rooms.map(d=>'<div class="setting-row">'+icon('speaker')+esc(d.name)+' · '+esc(d.hardware)+'</div>').join('')+tools)
  wire()
  return
 }
 const admin=s.user.admin
 const identity=s.guest?'':'<div class="member-head"><span class="avatar">'+icon('person',20)+'</span><div><bdi>'+esc(s.user.name)+'</bdi><small>'+(admin?'管理员':'家庭成员')+'</small></div><button class="text" data-link="out">退出登录</button></div>'
 let html=identity+(s.profile?'<button class="setting-row current-profile">'+avatar(s.profile.avatar)+
  '<bdi class="one-line">'+esc(s.profile.name)+'</bdi><small>切换音乐身份</small>'+icon('right',16)+'</button>':'')+links(s)
 const speakers=s.rooms.filter(d=>!d.output)
 if(admin&&(s.mi||speakers.length)){
  html+='<div class="subhead">小爱点歌'+(s.mi?'<button class="text" data-link="sync">同步音箱</button>':'')+'</div>'+voicePicker(s)+speakers.map(d=>voiceSwitch(d)).join('')
 }
 html+=accessSettings(s)
 if(admin)html+='<details id="household-members" '+(s.guestAccess?'':'open')+'><summary>家庭成员</summary>'+
  s.members.map((m,i)=>'<div class="setting-row">'+icon('person')+esc(m.name)+'<button class="text" data-person="'+i+'">重设密码</button></div>').join('')+
  '<button class="text" id="invite">添加成员</button></details>'
 const attached=canLink(s)?platforms(s).filter(p=>p.linked):[]
 if(attached.length||admin&&s.mi)html+='<details><summary>管理连接</summary>'+
  attached.map(p=>'<button class="text" data-unlink="'+esc(channel(p))+'">断开'+esc(p.label)+'账号</button>').join('')+
  (admin&&s.mi?'<button class="text" data-unlink="mi">断开家庭小米账号</button>':'')+'</details>'
 panel('家庭设置',html+tools)
 wire()
 $('.current-profile',sheet)?.addEventListener('click',pick)
 const voice=$('#voice-profile')
 if(voice){
  let current=voice.value
  voice.onchange=async()=>{
   voice.disabled=true
   try{
    await api('voice-profile',{id:voice.value})
    current=voice.value
    await refresh()
    toast('小爱点歌使用「'+voice.selectedOptions[0].textContent+'」')
   }catch(err){voice.value=current;toast(err.message)}
   finally{voice.disabled=false}
  }
 }
 bindLinks(sheet,done)
 bindAccess(refresh)
 $('#invite')?.addEventListener('click',()=>memberForm(s,null,done))
 bindVoice(refresh)
 for(const b of sheet.querySelectorAll('[data-person]'))b.onclick=()=>memberForm(s,s.members[+b.dataset.person],done)
 for(const b of sheet.querySelectorAll('[data-unlink]'))b.onclick=()=>{
  const type=b.dataset.unlink
  confirmPanel('确认'+b.textContent+'？',type==='mi'?'将断开全家的音箱和小爱点歌。':homeProfile(s)?'家庭默认身份将无法再用这个账号点歌。只有管理员可以重新连接。':'「'+s.profile.name+'」将无法再用这个账号点歌。其他身份不受影响。','断开连接',async()=>{await api(endpoint(type,'unlink'),{});await done()})
 }
}
