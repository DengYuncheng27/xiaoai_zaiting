import {api,$,esc,toast,sheet} from './ui.js'
import {pushLayer} from './layers.js'
import {icon} from './icons.js'
import {sources} from './format.js'
import {row,listing,pending} from './library.js'

const glyphs={daily:'calendar',liked:'heart',lists:'lists',recent:'clock'}
const describe={daily:'网易云音乐',liked:'网易云音乐',lists:'网易云音乐',playlist:'我的歌单'}

// The library is a page, not a dialog. Its content lives in memory while
// the player is open. History contains depth only, never a playlist ID.
export function createLibrary(send){
 const page=$('#library'),shelf=$('.shelf',page)
 shelf.innerHTML='<nav class="categories" aria-label="音乐库分类">'+sources.map(([id,label])=>
  '<button data-category="'+id+'">'+icon(glyphs[id],19)+label+'</button>').join('')+
  '</nav><div class="catalog" tabindex="0" aria-label="音乐列表"></div>'
 const scroller=$('.catalog',page)
 const main=$('.page')
 const current=()=>view||category
 const create=(source,query='',title='')=>({source,query,title:title||sources.find(([id])=>id===source)[1],
  el:document.createElement('div'),top:0,limit:80})
 let category=create('daily'),view=null,leave,back,context,task
 const tabs=[...$('.pages').children]
 const nav=on=>{
  page.hidden=!on
  $('#hero').hidden=on
  main.classList.toggle('browsing',on)
  for(const b of tabs){
   if((b.dataset.do==='library')===on)b.setAttribute('aria-current','page')
   else b.removeAttribute('aria-current')
  }
  window.scrollTo(0,0)
 }
 function remember(){
  if(!current().el.isConnected)return
  current().top=scroller.scrollTop
  task?.abort()
  scroller.replaceChildren()
 }
 function highlight(){
  const el=current().el,id=context.room.player.current.song.id||''
  if(el.dataset.song===id)return
  el.dataset.song=id
  for(const b of el.querySelectorAll('.track')){
   if(b.parentElement.dataset.song===id)b.setAttribute('aria-current','true')
   else b.removeAttribute('aria-current')
  }
 }
 function mount(){
  const entry=current()
  for(const b of shelf.querySelectorAll('[data-category]')){
   if(b.dataset.category===category.source)b.setAttribute('aria-current','true')
   else b.removeAttribute('aria-current')
  }
  scroller.replaceChildren(entry.el)
  if(stale(entry))load(entry)
  else {scroller.scrollTop=entry.top;highlight()}
 }
 function enterDetail(){
  back=pushLayer(()=>{
   remember()
   back=null
   const pos=view.index
   view=null
   if(leave){
    mount()
    $('[data-list="'+pos+'"]',scroller)?.focus({preventScroll:true})
   }
  })
 }
 function open(){
  if(leave)return
  nav(true)
  leave=pushLayer(()=>{
   remember()
   leave=null
   nav(false)
   tabs[0].focus({preventScroll:true})
  })
  mount()
  if(view)enterDetail()
 }
 // Returning via the main tab preserves the exact nested playlist. Browser
 // Back instead unwinds the playlist before leaving the library.
 function close(){
  if(!leave)return
  const detail=view
  if(detail)detail.top=scroller.scrollTop
  leave()
  view=detail
 }
 function select(key){
  if(back)back()
  if(key===category.source)return
  remember()
  category=create(key)
  mount()
 }
 const stamp=()=>context.room.id+'|'+(context.room.player.current.song.id||'')
 const day=()=>Math.floor((Date.now()+8*3600000)/86400000)
 function stale(e){
  return !e.data||e.connected!==context.connected||(e.source==='recent'&&e.stamp!==stamp())||
   (e.source==='daily'&&e.day!==day())||Date.now()-e.loaded>300000
 }
 function banner(e){
  const {source,data}=e
  const count=data?.songs?.length||data?.lists?.length||0
  const canStart=count&&source!=='recent'&&source!=='lists'
  const label=source==='recent'?context.room.name:describe[source]
  return (e===view?'<button class="return-lists" data-up>'+icon('right',17)+'我的歌单</button>':'')+
   '<header class="panorama '+source+'"><div><small class="one-line">'+esc(label)+(count?'　·　'+count+(source==='lists'?' 张':' 首'):'')+
   '</small><h2>'+esc(e.title)+'</h2></div>'+
   (canStart?'<button data-all aria-label="播放全部" title="播放全部">'+icon('play',22)+'</button>':'')+'</header>'
 }
 function show(e,keep=0){
  const data=e.data,lists=e.source==='lists',rows=(lists?data.lists:data.songs)||[]
  const empty=lists?'还没有创建或收藏歌单':e.source==='recent'?'这里还没有播放记录':'这里还没有歌曲'
  e.el.innerHTML=banner(e)+'<div class="results'+(lists?' playlists':'')+'">'+
   (rows.length?rows.slice(0,e.limit).map((s,i)=>lists?listing(s,i):row(s,i)).join(''):'<p class="empty">'+empty+'</p>')+
   '</div>'+(rows.length>e.limit?'<button class="soft full" data-more>再看 80 '+(lists?'张':'首')+'</button>':'')
  delete e.el.dataset.song
  scroller.scrollTop=keep
  highlight()
 }
 async function load(e){
  task?.abort()
  const controller=task=new AbortController()
  const {room,connected,admin}=context
  const {source,query,el}=e
  e.data=null
  e.stamp=stamp()
  e.connected=connected
  if(!connected){
   el.innerHTML='<div class="link-library">'+icon('note',34)+'<h2>连接网易云音乐</h2>'+
    (admin?'<p>连接后全家共享推荐、红心和歌单。</p><button class="primary" data-do="settings">去连接</button>':'<p>请管理员在家庭设置里连接网易云音乐。</p>')+'</div>'
   return
  }
  pending(el)
  try{
   const data=source==='recent'&&room.local?{songs:room.recent.slice()}:
    await api('library?'+new URLSearchParams({source,query,room:room.id}),undefined,controller.signal)
   if(controller.signal.aborted)return
   e.data=data;e.loaded=Date.now();e.day=day()
   show(e,e.top)
  }catch(err){
   if(controller.signal.aborted)return
   el.innerHTML=banner(e)+'<div class="empty">'+esc(err.message)+'</div><button class="soft full" data-retry>重新读取</button>'
  }
 }
 function sync(room,state){
  const account=JSON.stringify([state.user.id,state.music.linked_ms,state.music.linked,state.music.expired])
  const reset=context&&context.account!==account
  context={room,account,admin:state.user.admin,connected:state.music.linked&&!state.music.expired}
  if(reset){
   close()
   category=create('daily');view=null
  }
  if(!leave)return
  const e=current()
  if(e.source==='recent'&&e.stamp!==stamp()){
   e.top=0
   load(e)
  }else highlight()
 }
 shelf.onclick=async event=>{
  const b=event.target.closest('button')
  if(!b||b.disabled||sheet.open)return
  const d=b.dataset,e=current(),{source,query,data}=e
  if(d.category){select(d.category);return}
  if('up'in d){back();return}
  if('retry'in d){load(e);return}
  if(!data||'do'in d)return
  if('more'in d){e.limit+=80;show(e,scroller.scrollTop);return}
  if('list'in d){
   const l=data.lists[+d.list]
   remember()
   view=create(l.liked?'liked':'playlist',l.liked?'':l.id,l.liked?'我喜欢的音乐':l.name)
   view.index=+d.list
   mount();enterDetail()
   scroller.focus({preventScroll:true})
   return
  }
  const track=data.songs?.[Number(d.index??d.add)]
  let act
  if('all'in d)act={kind:'start',source,query}
  else if(track&&('add'in d||source==='recent'))act={kind:'add'in d?'enqueue':'play',query:track.id}
  else if(track)act={kind:'start',source,query,value:+d.index,picked:true}
  if(!act)return
  const room=context.room
  b.disabled=true
  try{
   if(await send(act)&&act.kind==='enqueue')toast('已加入待播 · '+room.name)
  }finally{b.disabled=false}
 }
 document.addEventListener('keydown',e=>{
  if(e.key==='Escape'&&leave&&!e.defaultPrevented&&!sheet.open&&!$('.choice-menu')){
   e.preventDefault()
   if(back)back()
   else close()
  }
 })
 return {open,close,sync}
}
