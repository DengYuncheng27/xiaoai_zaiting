import {openMenu,closeChoices} from './choices.js'
import {esc} from './ui.js'
import {icon,outputIcon} from './icons.js'
import {standalone,voiceLabel} from './format.js'
import {connectionHelp,deviceHint,deviceSections,deviceState} from './devices.js'
import {playingOwner,requester} from './avatars.js'

const beta='<em class="beta">Beta</em>'
const item='<button type="button" tabindex="-1" role="menuitem" '

function menuHTML({rooms,selected,state,connected},favorites,expanded){
 const preferred=state.deviceChoice.default
 const groups=deviceSections(rooms,selected,favorites,connected)
 // Keep the default in sight even during a temporary switch.
 const pinned=groups.other.find(d=>d.id===preferred)
 if(pinned)groups.other=groups.other.filter(d=>d!==pinned)
 const row=d=>{
  const current=d.id===selected
  const status=deviceState(d,connected)
  const offline=status==='offline'
  const hint=deviceHint(d,state.demo,connected)
  const label=voiceLabel(d,state.demo)
  const detail=hint===label?hint:hint+' · '+label
  const glyph=status==='playing'?'equalizer':status==='buffering'?'clock':outputIcon(d)
  const owner=status==='playing'?playingOwner(d,state):null
  const compact=!current&&(status==='idle'||status==='unknown')
  const more=d.members?'':item+'class="device-more" data-more="'+esc(d.id)+'" aria-label="'+esc(d.name)+' · 更多操作" aria-haspopup="dialog">'+icon('more')+'</button>'
  const badge=d.id===preferred?'<em class="default-badge">默认</em>':''
  return '<div class="device-line-item"><button type="button" tabindex="-1" role="menuitemradio" aria-checked="'+current+'" data-choice="'+esc(d.id)+
   '" class="device-row'+(compact?' compact':'')+'" data-status="'+status+'" title="'+esc(d.name+' · '+detail+(owner?' · '+owner.name+'点播':''))+'"'+(offline?' aria-disabled="true"':'')+'>'+
   icon(glyph,21)+'<span class="choice-word"><b><bdi>'+esc(d.name)+'</bdi>'+badge+requester(owner)+(d.members||standalone(d)?beta:'')+'</b>'+
   '<small class="one-line">'+esc(hint)+'</small></span>'+
   (current?'<span class="device-current"><span>当前控制</span>'+icon('check',16)+'</span>':'')+
   (offline?'<small class="device-help">'+esc(connectionHelp(d))+'</small>':'')+'</button>'+more+'</div>'
 }
 const fold=(key,title,glyph,rows)=>{
  if(!rows.length)return ''
  const open=expanded.has(key)
  return item+'class="device-fold" data-fold="'+key+'" aria-expanded="'+open+'" aria-controls="devices-'+key+'">'+
   icon(glyph,20)+title+'<span>'+rows.length+'</span>'+icon('right',16)+'</button>'+
   '<div role="group" aria-label="'+title+'" id="devices-'+key+'"'+(open?'':' hidden')+'>'+rows.map(row).join('')+'</div>'
 }
 const found=state.outputManagement&&state.discovered?'新发现 '+state.discovered+' 台':''
 const group=state.group?'管理全屋播放':'全屋播放'
 const groupHint=state.group?'已加入 '+state.group.members.length+' 台':'跨设备播放可能有延迟'
 return '<div class="device-heading"><b>播放设备</b>'+item+'data-choice="outputs" aria-haspopup="dialog">'+
  (found?'<small>'+esc(found)+'</small>':'')+'设备管理'+icon('right',15)+'</button></div>'+
  '<div class="device-scroll">'+groups.current.map(row).join('')+groups.active.map(row).join('')+(pinned?row(pinned):'')+
  (groups.favorites.length?'<div role="group" aria-label="常用" class="device-favorites"><div class="device-caption-small">'+icon('favorite',14)+'常用</div>'+groups.favorites.map(row).join('')+'</div>':'')+
  (groups.other.length||groups.offline.length?'<div class="device-line"></div>':'')+
  fold('other','其他设备','devices',groups.other)+fold('offline','已离线','offline',groups.offline)+'</div>'+
  (state.multiroom||state.group?'<div class="device-footer">'+item+'data-choice="group" aria-haspopup="dialog">'+icon('whole',20)+
   '<span>'+group+'</span>'+beta+'<small>'+groupHint+'</small>'+icon('right',16)+'</button></div>':'')
}

let update
export function syncDeviceMenu(){update?.()}
export function deviceMenu(trigger,get,onPick){
 const favorites=get().favorites
 const expanded=new Set()
 let ids=favorites.read()
 const content=()=>menuHTML(get(),ids,expanded)
 let html=content()
 const menu=openMenu(trigger,html,{title:'选择播放设备',devices:true})
 if(!menu)return
 const {list,position,signal}=menu
 // Don't rebuild a focused menu on every position tick. Keep the reader's
 // place if a device starts playing, disappears, or changes connection.
 update=(active=document.activeElement)=>{
  const next=content()
  if(next===html)return
  html=next
  const scroll=list.querySelector('.device-scroll')
  const top=scroll.scrollTop
  const offset=scroll.contains(active)?active.getBoundingClientRect().top:null
  list.innerHTML=html
  position()
  const buttons=[...list.querySelectorAll('button')].filter(b=>b.getClientRects().length)
  const match=buttons.find(b=>active.dataset.more?b.dataset.more===active.dataset.more:active.dataset.fold?b.dataset.fold===active.dataset.fold:active.dataset.choice&&b.dataset.choice===active.dataset.choice)
  const focus=match||list.querySelector('[aria-checked=true]')
  const area=list.querySelector('.device-scroll')
  area.scrollTop=top
  if(match&&offset!=null)area.scrollTop+=match.getBoundingClientRect().top-offset
  focus?.focus({preventScroll:true})
  if(!match)focus?.scrollIntoView({block:'nearest'})
 }
 list.onclick=e=>{
  const b=e.target.closest('button')
  if(!b||b.getAttribute('aria-disabled')==='true')return
  const {fold,choice,more}=b.dataset
  if(fold){
   if(expanded.has(fold))expanded.delete(fold)
   else expanded.add(fold)
   update(b)
   const section=list.querySelector('#devices-'+fold)
   if(!section.hidden)section.querySelector('button')?.scrollIntoView({block:'nearest'})
   return
  }
  closeChoices(true)
  if(more)onPick(more,true)
  else if(choice!==get().selected)onPick(choice)
 }
 window.addEventListener('storage',e=>{
  if(!e.key||e.key===favorites.key){ids=favorites.read();update()}
 },{signal})
 signal.addEventListener('abort',()=>{update=null},{once:true})
}
