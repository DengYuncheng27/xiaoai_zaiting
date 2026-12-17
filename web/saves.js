import {$,api,esc,panel,sheet,toast} from './ui.js'
import {icon} from './icons.js'
import {readOnly} from './platforms.js'

// The playing version can come from another service even when the library
// tab hasn't changed. Pin both the exact ID and login to each pending action.
let current,writing=false
const query=(item,extra={},signal)=>api('song-save?'+new URLSearchParams({...item.target,...extra}),undefined,signal,item.profile)
const cover=url=>'<img src="'+esc(url||'/art/3.svg')+'" loading="lazy" alt="">'
const controls='<div class="song-actions" role="group" aria-label="收藏歌曲">'+
 '<button type="button" data-save="heart">'+icon('saveSong',23)+'</button>'+
 '<button type="button" data-save="list" aria-haspopup="dialog">'+icon('saveList',23)+'</button></div>'

function describe(button,label){
 button.title=label
 button.setAttribute('aria-label',label)
}
function paint(){
 if(!current)return
 const {buttons,label,liked,reading,online,access}=current
 const heart=$('[data-save=heart]',buttons),add=$('[data-save=list]',buttons)
 const unknown=typeof liked!=='boolean'
 const action=unknown?(reading?'正在读取红心':'重新读取红心'):liked?'取消喜欢':'喜欢这首歌'
 describe(heart,action+' · '+label)
 describe(add,'添加到歌单 · '+label)
 if(unknown)heart.removeAttribute('aria-pressed')
 else heart.setAttribute('aria-pressed',String(liked))
 heart.dataset.pending=String(unknown&&!!reading||writing===heart)
 heart.dataset.failed=String(unknown&&!reading)
 heart.disabled=!!writing||!online||unknown&&!!reading&&access
 add.disabled=!!writing||!online
}

async function refreshHeart(item,manual=false){
 if(item.reading||item!==current||!item.online||!item.access)return
 const task=item.reading=new AbortController()
 paint()
 try{
  const result=await query(item,{},task.signal)
  if(!task.signal.aborted)item.liked=result.liked
 }catch(e){
  if(!task.signal.aborted){
   item.liked=undefined
   if(manual)toast(e.message)
  }
 }finally{
  if(item.reading===task){
   item.reading=null
   item.checked=Date.now()
   if(item===current)paint()
  }
 }
}

export function syncSaves(song,state,online,library){
 const deck=$('#hero .deck')
 if(!song?.id||!deck){current?.reading?.abort();current=null;return}
 const platform=song.id.includes(':')?song.id.split(':')[0]:'netease'
 const account=state.platforms?.find(p=>p.id===platform)||(platform==='netease'?state.music:null)
 const label=state.demo?'示例曲库':account?.label||(platform==='qq'?'QQ 音乐':'网易云音乐')
 const target={song:song.id,linked_ms:account?.linked_ms||0}
 const access=!!account?.linked&&!account.expired
 const key=JSON.stringify([target,access,state.guest,state.profile?.id])
 if(current?.key!==key||!current.buttons.isConnected){
  current?.reading?.abort()
  $('.song-actions',deck)?.remove()
  $('.transport',deck).insertAdjacentHTML('beforebegin',controls)
  const buttons=$('.song-actions',deck)
  const item=current={key,buttons,label,target,access,online,library,song:{...song},guest:readOnly(state),profile:state.profile?.id}
  buttons.onclick=event=>{
   const b=event.target.closest('[data-save]')
   if(!b||b.disabled||item!==current||writing)return
   if(!access){toast(platform==='qq'&&!account?'切换到家庭默认身份，使用 QQ 音乐收藏':'请先为当前身份连接'+label);return}
   if(b.dataset.save==='list'){showLists(item);return}
   if(item.guest){toast('切换到自己的身份或登录家庭账号后再收藏');return}
   if(typeof item.liked!=='boolean'){refreshHeart(item,true);return}
   change(item,b,{liked:!item.liked})
  }
  paint()
  refreshHeart(item)
 }else{
  const reconnect=!current.online&&online
  current.online=online
  paint()
  if(!writing&&(reconnect||Date.now()-current.checked>90000))refreshHeart(current)
 }
}

document.addEventListener('visibilitychange',()=>{
 if(!document.hidden&&current&&!writing)refreshHeart(current)
})

async function change(item,button,edit,name){
 if(writing||button.disabled)return false
 writing=button
 button.disabled=true
 button.setAttribute('aria-busy','true')
 if(!edit.list){
  item.reading?.abort()
  item.reading=null
 }
 paint()
 try{
  const result=await api('song-save',{...item.target,...edit},undefined,item.profile)
  if(current?.profile!==item.profile)return false
  if(edit.list?result.present!==true:result.liked!==edit.liked)throw new Error('平台未确认结果，请刷新后核对')
  if(!edit.list){
   item.liked=result.liked
   item.checked=Date.now()
  }
  item.library.invalidate()
  const message=edit.list?'已加入「'+name+'」':edit.liked?'已加入我喜欢的音乐':'已取消喜欢'
  toast(item.label+' · '+message)
  return true
 }catch(e){
  if(current?.profile===item.profile)toast(e.message)
  if(!edit.list)refreshHeart(item)
  return false
 }finally{
  button.removeAttribute('aria-busy')
  button.disabled=false
  writing=false
  if(current&&current!==item&&current.key===item.key)refreshHeart(current)
  paint()
 }
}

// Only check visible playlists, at most two at once. A song that advances
// while the sheet is open must not change the target shown in its header.
async function showLists(item){
 const {song,label,guest}=item
 const controller=new AbortController(),{signal}=controller
 let observer
 panel('添加到歌单','<div class="save-summary">'+cover(song.cover)+
  '<div><b class="one-line">'+esc(song.title)+'</b><small class="one-line">'+esc([label,song.artist].filter(Boolean).join(' · '))+'</small></div></div>'+
  (guest?'<p class="save-guest">切换到自己的身份或登录家庭账号后可以添加歌曲</p>':'')+
  '<div class="save-lists"><p class="empty">正在读取歌单…</p></div>',()=>{controller.abort();observer?.disconnect()})
 const root=$('.save-lists',sheet)
 const retry=async()=>{
  root.innerHTML='<p class="empty">正在读取歌单…</p>'
  let lists
  try{
   const data=await query(item,{lists:1},signal)
   lists=data.lists
  }catch(e){
   if(signal.aborted)return
   root.innerHTML='<p class="empty">'+esc(e.message)+'</p><button class="soft full">重新读取</button>'
   $('button',root).onclick=retry
   return
  }
  if(signal.aborted)return
  const rows=[{name:'我喜欢的音乐'},...lists]
  root.innerHTML=rows.map((l,i)=>'<button type="button" class="save-row" data-index="'+i+'">'+
   (l.id?cover(l.cover):'<span class="save-favorite">'+icon('heart',21)+'</span>')+
   '<span class="save-detail"><b class="one-line">'+esc(l.name)+'</b>'+
   (l.id?'<small>'+l.count+' 首</small>':'')+'</span><span class="save-indicator"></span></button>').join('')+
   (lists.length?'':'<p class="empty">还没有可添加的自建歌单</p>')
  const queue=new Set()
  let active=0
  const update=(button,status)=>{
   const row=rows[+button.dataset.index]
   button.dataset.status=status
   const present=status==='present'
   button.disabled=guest||present||status==='saving'
   const title=present?'已添加':status==='saving'?'正在添加':status==='unknown'?'未能确认，点击添加':'添加'
   describe(button,title+' · '+row.name)
   $('.save-indicator',button).innerHTML=present?icon('check',20):status==='saving'?'<i class="spin"></i>':icon('saveList',20)
  }
  async function check(b){
   const row=rows[+b.dataset.index]
   let status
   try{
    const r=await query(item,row.id?{list:row.id}:{},signal)
    status=(row.id?r.present:r.liked)?'present':'absent'
   }catch{status='unknown'}
   if(!signal.aborted&&b.dataset.status==='checking')update(b,status)
  }
  function pump(){
   while(!signal.aborted&&active<2&&queue.size){
    const b=queue.values().next().value
    queue.delete(b)
    if(b.dataset.status!=='checking')continue
    observer.unobserve(b)
    active++
    check(b).finally(()=>{active--;pump()})
   }
  }
  observer=new IntersectionObserver(entries=>{
   for(const {target,isIntersecting} of entries){
    if(isIntersecting)queue.add(target)
    else queue.delete(target)
   }
   pump()
  },{root:$('.inside',sheet)})
  for(const b of root.querySelectorAll('.save-row')){
   const l=rows[+b.dataset.index]
   if(!l.id&&typeof item.liked==='boolean')update(b,item.liked?'present':'absent')
   else if(l.count===0)update(b,'absent')
   else {update(b,'checking');observer.observe(b)}
   b.onclick=async()=>{
    if(writing||b.disabled||guest)return
    observer.unobserve(b)
    queue.delete(b)
    b.dataset.status='saving'
    $('.save-indicator',b).innerHTML='<i class="spin"></i>'
    const success=await change(item,b,l.id?{list:l.id}:{liked:true},l.name)
    if(signal.aborted)return
    update(b,success?'present':'checking')
    if(!success)await check(b)
   }
  }
 }
 await retry()
}
