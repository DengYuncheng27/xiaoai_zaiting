import {$,api,backPanel,dismiss,esc,panel,sheet,toast} from './ui.js'
import {avatar,avatarNames} from './avatars.js'
import {canLink,channel,endpoint,platforms} from './platforms.js'
import {links,bindLinks} from './account.js'
import {icon} from './icons.js'

function description(p){
 if(p.expired)return '网易云音乐 · 请重新扫码'
 if(p.linked)return '网易云音乐'+(p.vip?' · VIP':'')
 return '未连接网易云音乐'
}
function editProfile(state,select,edit){
 const p=state.profile
 const initial=edit?p.avatar:avatarNames.findIndex((_,i)=>!state.profiles.some(p=>p.avatar===i))
 panel(edit?'编辑身份':'创建身份','<form id="profile-form">'+
  '<label>名字<input name="name" maxlength="24" required autocomplete="off" placeholder="大家怎么称呼你" value="'+esc(edit?p.name:'')+'"></label>'+
  '<fieldset><legend>头像</legend><div class="profile-faces">'+avatarNames.map((name,i)=>
   '<label title="'+name+'"><input type="radio" name="avatar" value="'+i+'" aria-label="'+name+'" '+(i===Math.max(0,initial)?'checked':'')+'>'+avatar(i)+'</label>').join('')+
  '</div></fieldset><span class="warn" role="alert"></span>'+
  '<button class="primary full" type="submit">'+(edit?'保存':'创建并切换')+'</button></form>')
 const form=$('#profile-form')
 const button=$('button',form)
 const name=form.elements.name
 const warn=$('.warn',form)
 let created
 if(!edit)name.focus({preventScroll:true})
 form.onsubmit=async e=>{
  e.preventDefault()
  if(button.disabled)return
  if(!name.value.trim()){warn.textContent='请输入名字';name.focus();return}
  button.disabled=true
  warn.textContent=''
  try{
   if(!created){
    const result=await api(edit?'profile':'profiles',{name:name.value.trim(),avatar:Number(form.elements.avatar.value)})
    if(!edit)created=result.id
   }
   if(!form.isConnected)return
   await select(edit?p.id:created,!edit)
  }catch(err){
   if(created){
    name.disabled=$('fieldset',form).disabled=true
    button.textContent='重新切换'
   }
   warn.textContent=(created?'身份已创建，':'')+err.message
   button.disabled=false
  }
 }
}

export function profileMusic(s,refresh){
 const p=s.profile
 const attached=platforms(s).filter(p=>p.linked)
 panel('我的音乐账号','<div class="profile-owner">'+avatar(p.avatar)+
  '<bdi class="one-line">'+esc(p.name)+'</bdi></div>'+
  '<p class="profile-note">歌单、红心和推荐跟随这个身份。能打开在听的人都可以切换身份，查看和修改收藏。</p>'+
  links(s,true)+(canLink(s)&&attached.length?'<details><summary>管理连接</summary>'+
   attached.map(p=>'<button class="text" data-unlink="'+esc(channel(p))+'">断开'+esc(p.label)+'账号</button>').join('')+'</details>':''))
 const done=async()=>{dismiss();await refresh()}
 bindLinks(sheet,done)
 for(const b of sheet.querySelectorAll('[data-unlink]'))b.onclick=()=>{
  panel('确认'+b.textContent+'？','<p>「'+esc(p.name)+'」将无法再用该账号点歌。其他身份不受影响。</p>'+
   '<div class="buttons"><button class="soft">取消</button><button class="primary">断开连接</button></div>')
  $('.soft',sheet).onclick=backPanel
  $('.primary',sheet).onclick=async e=>{
   const submit=e.currentTarget
   submit.disabled=true
   try{await api(endpoint(b.dataset.unlink,'unlink'),{});if(submit.isConnected)await done()}
   catch(err){toast(err.message);submit.disabled=false}
  }
 }
}

export function profilePicker(state,select,refresh){
 const p=state.profile
 panel('切换身份','<div class="profile-list">'+state.profiles.map(item=>{
  const active=item.id===p.id
  return '<button type="button" data-profile="'+esc(item.id)+'" aria-pressed="'+active+'">'+avatar(item.avatar)+
   '<span class="profile-info"><bdi class="one-line">'+esc(item.name)+'</bdi>'+
   '<small>'+description(item)+'</small></span>'+(active?icon('check',21):'')+'</button>'
 }).join('')+'</div>'+
 '<button id="new-profile"><span aria-hidden="true">+</span>创建身份</button>'+
 '<div class="profile-tools"><button id="profile-music">'+icon('lists',19)+'我的音乐账号'+icon('right',16)+'</button>'+
 (canLink(state)?'<button id="edit-profile">编辑身份</button>':'')+'</div>'+
 '<p class="profile-note">身份可以自由切换。切换只改变这里的音乐库，设备继续播放。</p>')
 const list=$('.profile-list',sheet)
 list.onclick=async e=>{
  const b=e.target.closest('button[data-profile]')
  if(!b||list.inert)return
  if(b.dataset.profile===p.id){dismiss();return}
  list.inert=true
  try{await select(b.dataset.profile)}
  catch(err){list.inert=false;toast(err.message)}
 }
 $('#new-profile').onclick=()=>editProfile(state,select,false)
 $('#edit-profile')?.addEventListener('click',()=>editProfile(state,select,true))
 $('#profile-music').onclick=()=>profileMusic(state,refresh)
}
