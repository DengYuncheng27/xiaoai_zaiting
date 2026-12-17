import {api,$,esc,toast,sheet} from './ui.js'
import {pushLayer} from './layers.js'
import {icon,outputIcon} from './icons.js'
import {compact as mobile} from './mobile.js'
import {available,primary,platformTabs,accountKey,canLink} from './platforms.js'
import {sources} from './format.js'
import {createSearch,examples} from './search.js'
import {row,listing,pending} from './library.js'
import {radioPage,syncRadio} from './radio.js'

const glyphs={mix:'radio',daily:'calendar',liked:'heart',lists:'lists',recent:'clock'}
const compact={mix:'随便听听',daily:'日推',liked:'红心',lists:'歌单',recent:'最近'}
const selectionLabel='选择音乐平台'

// The library is a page, not a dialog. Its content lives in memory while
// the player is open. History contains depth only, never a playlist ID.
export function createLibrary(send){
 const page=$('#library'),shelf=$('.shelf',page)
 shelf.innerHTML='<nav class="categories" aria-label="音乐库分类">'+
  sources.map(([id,label])=>'<button data-category="'+id+'" aria-label="'+label+'">'+icon(glyphs[id],19)+
  '<span>'+label+'</span><span class="compact" aria-hidden="true">'+compact[id]+'</span></button>').join('')+
  '</nav><div class="catalog" tabindex="0" aria-label="音乐列表"></div>'
 const mixButton=$('[data-category=mix]',shelf)
 const scroller=$('.catalog',page)
 function pin(){
  const title=$('.panorama:has([data-all])',scroller)
  if(title)title.classList.toggle('pinned',mobile.matches&&title.getBoundingClientRect().bottom<=scroller.getBoundingClientRect().top+60)
 }
 scroller.addEventListener('scroll',pin,{passive:true})
 new ResizeObserver(pin).observe(scroller)
 const main=$('.page')
 const current=()=>result||view||category
 const create=(source,query='',title='')=>({source,query,title:title||sources.find(([id])=>id===source)[1],
  el:document.createElement('div'),top:0,limit:80})
 let category=create('daily'),view=null,leave,back,context,task
 let result,timer,originY,selected=''
 let lower,landing,underSearch,root=false
 const fold=$('.fold'),hero=$('#hero')
 function provider(e){
  if(e.source==='recent'||e.source==='speak')return ''
  if(e===view||e.source==='mix'&&e.platform)return e.platform
  return selected
 }
 const tabsFor=e=>!provider(e)||e===view?'':platformTabs(context.live,provider(e),'platform',selectionLabel)
 function station(e){
  // Follow a voice-started station even if the library was browsing a
  // different service. A deliberate platform switch stays put on polls.
  const {room,live,waiting}=context
  const active=room.player.mixProvider
  if(e.output!==room.id||e.active!==active){
   e.output=room.id
   e.active=active
   e.platform=live.some(p=>p.id===active)?active:selected
   for(const tab of e.el.querySelectorAll('[data-platform]')){
    tab.setAttribute('aria-pressed',String(tab.dataset.platform===e.platform))
   }
  }
  syncRadio(e.el,room,e.platform,waiting)
 }
 function loading(e){
  pending(e.el)
  e.el.insertAdjacentHTML('afterbegin',tabsFor(e))
 }
 const search=createSearch(preview,send)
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
  clearTimeout(timer)
  task?.abort()
  scroller.replaceChildren()
 }
 // On phones, the player is a layer over the live catalog. Keep the same
 // rows mounted so return needs neither a request nor a scroll estimate.
 function player(trigger){
  if(lower)return
  if(!mobile.matches||page.hidden){close();return}
  $('#keyword').blur()
  $('.top').classList.remove('finding')
  raise(true)
  lower=pushLayer(()=>{
   lower=null
   raise(false)
   $('.top').classList.toggle('finding',search.active())
   if(trigger?.isConnected&&!trigger.disabled)trigger.focus({preventScroll:true})
   else scroller.focus({preventScroll:true})
  })
  fold.focus({preventScroll:true})
 }
 function raise(on){
  const label=on&&result?result.title:on&&view?'歌单':'音乐库'
  $('span',fold).textContent=label
  fold.setAttribute('aria-label','收起播放器，返回'+label)
  main.classList.toggle('raised',on)
  main.classList.remove('pulling')
  main.style.removeProperty('--pull')
  page.inert=on
  if(!on){nav(true);return}
  hero.hidden=false
  tabs[1].removeAttribute('aria-current')
  tabs[0].setAttribute('aria-current','page')
 }
 function find(){
  if(result)lower?.()
  search.open()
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
 // The catalog and mini player are reused for search. Remember the page
 // underneath, even when it was a playlist nested inside the library.
 function preview(source,query='',immediate=false){
  if(!source){
   if(!result)return
   remember()
   result=null
   page.classList.remove('finding')
   if(leave)mount()
   else {nav(false);window.scrollTo({top:originY,behavior:'instant'})}
   if(underSearch){
    lower=underSearch
    underSearch=null
    raise(true)
   }
   return
  }
  if(result?.source===source&&result.query===query){
   if(immediate&&timer)run(result)
   return
  }
  if(!result){
   originY=window.scrollY
   // A search started from the player returns to that same player on
   // cancel. Its results can open their own player above the search.
   if(lower){underSearch=lower;lower=null;raise(false)}
  }
  remember()
  result=create(source,query,source==='search'?'搜索结果':'一句话点歌')
  page.classList.add('finding')
  if(!leave)nav(true)
  mount(immediate)
 }
 function run(e){
  clearTimeout(timer);timer=null
  if(current()===e)load(e)
 }
 function mount(immediate=false){
  const entry=current()
  for(const b of shelf.querySelectorAll('[data-category]')){
   if(!result&&b.dataset.category===category.source)b.setAttribute('aria-current','true')
   else b.removeAttribute('aria-current')
  }
  scroller.replaceChildren(entry.el)
  if(entry.source==='search'&&!immediate){
   loading(entry)
   timer=setTimeout(()=>run(entry),320)
  }else if(stale(entry))run(entry)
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
 // On a phone the library is the root. An existing song can be controlled
 // immediately, without fetching recommendations until the first fold.
 function start(){
  if(!mobile.matches||!context)return
  if(!context.room.player.current.song.id){enter(true);return}
  landing=pushLayer(()=>{
   landing=null
   enter(true)
  })
 }
 function open(initial){
  if(lower){lower();return}
  search.close()
  if(leave)return
  if(initial==='mix'&&context?.connected){
   category=create('mix')
   view=null
  }
  if(landing){landing();return}
  enter(mobile.matches)
 }
 function enter(asRoot){
  root=asRoot
  nav(true)
  const hide=()=>{
   remember()
   leave=null
   root=false
   nav(false)
   if(!mobile.matches)tabs[0].focus({preventScroll:true})
  }
  leave=root?hide:pushLayer(hide)
  mount()
  if(view)enterDetail()
 }
 // Returning via the main tab preserves the exact nested playlist. Browser
 // Back instead unwinds the playlist before leaving the library.
 function close(){
  lower?.()
  search.close()
  lower?.()
  if(!leave)return
  const detail=view
  if(detail)detail.top=scroller.scrollTop
  if(root)back?.()
  leave()
  view=detail
 }
 function select(key){
  search.close()
  if(!leave)open()
  if(back)back()
  if(key===category.source)return
  remember()
  category=create(key)
  mount()
 }
 const stamp=()=>context.room.id+'|'+(context.room.player.current.song.id||'')
 const day=()=>Math.floor((Date.now()+8*3600000)/86400000)
 function stale(e){
  return !e.data||e.platform!==provider(e)||e.connected!==context.connected||(e.source==='recent'&&e.stamp!==stamp())||
   (e.source==='daily'&&e.day!==day())||Date.now()-e.loaded>300000
 }
 function banner(e){
  if(e===result){
   const {room}=context
   const songs=e.data?.songs,artist=songs?.some(s=>s.artist.includes(e.query))
   const output='<button class="search-output" data-do="devices" aria-haspopup="menu" aria-expanded="false">'+icon(outputIcon(room),16)+'<bdi class="one-line">'+esc(room.name)+'</bdi>'+icon('down',14)+'</button>'
   return '<header class="find-heading"><h2>'+esc(e.title)+'</h2>'+
    (songs?.length?'<small role="status">'+songs.length+' 首</small>':'')+output+'</header>'+
    (artist?'<button class="play-artist" data-artist>'+icon('play',15)+'<span class="one-line">播放「'+esc(e.query)+'」的歌</span></button>':'')
  }
  const {source,data}=e
  const count=data?.songs?.length||data?.lists?.length||0
  const canStart=count&&source!=='recent'&&source!=='lists'
  const label=source==='recent'?context.room.name:context.live.find(p=>p.id===e.platform)?.label||'我的歌单'
  return (e===view?'<button class="return-lists" data-up>'+icon('right',17)+'我的歌单</button>':'')+
   '<header class="panorama '+source+'"><div><small class="one-line">'+esc(label)+(count?'　·　'+count+(source==='lists'?' 张':' 首'):'')+
   '</small><h2>'+esc(e.title)+'</h2></div>'+
   (canStart?'<button data-all aria-label="播放全部" title="播放全部">'+icon('play',22)+'</button>':'')+'</header>'
 }
 function show(e,keep=0){
  const data=e.data,lists=e.source==='lists',rows=(lists?data.lists:data.songs)||[]
  const empty=e===result?'没有找到歌曲，换个歌名或歌手试试':lists?'还没有创建或收藏歌单':e.source==='recent'?'这里还没有播放记录':'这里还没有歌曲'
  const skipped=data.omitted?'<small class="skipped">已跳过 '+esc(data.omitted)+' 首缺少歌曲信息的曲目</small>':''
  e.el.innerHTML=tabsFor(e)+banner(e)+skipped+'<div class="results'+(lists?' playlists':'')+'">'+
   (rows.length?rows.slice(0,e.limit).map((s,i)=>lists?listing(s,i):row(s,i)).join(''):'<p class="empty">'+empty+'</p>')+
   '</div>'+(rows.length>e.limit?'<button class="soft full" data-more>再看 80 '+(lists?'张':'首')+'</button>':'')
  delete e.el.dataset.song
  scroller.scrollTop=keep
  highlight()
 }
 async function load(e){
  task?.abort()
  const controller=task=new AbortController()
  const {room,connected,editable,profile}=context
  const {source,query,el}=e
  e.data=null
  e.stamp=stamp()
  e.connected=connected
  e.platform=provider(e)
  if(!connected){
   el.innerHTML='<div class="link-library">'+icon('note',34)+'<h2>连接音乐平台</h2>'+
    (editable?'<p>扫码连接网易云音乐，查看你的歌单、红心和推荐。</p><button class="primary" data-do="connect">去连接</button>':
     '<p>请管理员连接家庭账号，或创建自己的音乐身份。</p>'+(profile?'<button class="primary" data-do="profiles">选择音乐身份</button>':''))+'</div>'
   return
  }
  if(source==='speak'){
   el.innerHTML=banner(e)+'<p>选一句试试，点发送后生效。</p>'+examples(context.live)
   return
  }
  // Opening the radio never generates a batch or changes any output.
  if(source==='mix'){
   el.innerHTML=tabsFor(e)+radioPage()
   station(e)
   scroller.scrollTop=e.top
   return
  }
  loading(e)
  try{
   const data=source==='recent'&&room.local?{songs:room.recent.slice()}:
    await api('library?'+new URLSearchParams({source,query,room:room.id,provider:e.platform}),undefined,controller.signal)
   if(controller.signal.aborted)return
   e.data=data;e.loaded=Date.now();e.day=day()
   show(e,e.top)
  }catch(err){
   if(controller.signal.aborted)return
   el.innerHTML=tabsFor(e)+banner(e)+'<div class="empty">'+esc(err.message)+'</div><button class="soft full" data-retry>重新读取</button>'
  }
 }
 function sync(room,state,waiting){
  const account=accountKey(state)
  const reset=context&&context.account!==account
  // Popping a page also pops any open dialog above it. Wait until the
  // dialog closes when a background poll notices an account change.
  if(reset&&sheet.open){task?.abort();return}
  const switched=context&&context.profile?.id!==state.profile?.id
  const changed=context&&room.id!==context.room.id
  const live=available(state)
  if(reset||!context)selected=primary(state)?.id||''
  context={room,account,editable:canLink(state),profile:state.profile,connected:live.length>0,live,waiting}
  mixButton.hidden=!context.connected
  if(reset){
   const reopen=switched&&!!leave&&!lower
   const source=switched?category.source:'daily'
   close()
   task?.abort()
   category=create(source==='mix'&&!context.connected?'daily':source)
   view=null
   if(reopen)enter(mobile.matches)
  }
  if(result){
   if(changed){
    if(result.source==='speak')load(result)
    else if(result.data)show(result,scroller.scrollTop)
   }
   highlight()
   return
  }
  if(!leave)return
  const e=current()
  if(e.source==='mix'){
   station(e)
   return
  }
  if(e.source==='recent'&&e.stamp!==stamp()){
   e.top=0
   load(e)
  }else highlight()
 }
 shelf.onclick=async event=>{
  const b=event.target.closest('button')
  if(!b||b.disabled||sheet.open)return
  const d=b.dataset,e=current(),{source,query,data}=e
  if(source==='mix'&&d.phrase){search.compose(d.phrase);return}
  if(source==='mix'&&(d.radioPlay||'radioNew'in d)){
   const {room}=context,revision=room.player.revision
   const kind=d.radioPlay||'start'
   if(kind==='start')await send({kind,source,provider:e.platform,revision})
   else await send({kind,revision})
   return
  }
  if(d.platform){
   if(provider(e)===d.platform||e===view||!context.live.some(p=>p.id===d.platform))return
   selected=d.platform
   if(source==='mix')e.platform=selected
   e.top=0;e.limit=80
   run(e)
   return
  }
  if('example'in d){search.fill(b.textContent);return}
  if(d.category){select(d.category);return}
  if('up'in d){back();return}
  if('retry'in d){load(e);return}
  if(!data||'do'in d)return
  if('more'in d){e.limit+=80;show(e,scroller.scrollTop);return}
  if('list'in d){
   const l=data.lists[+d.list]
   remember()
   view=create(l.liked?'liked':'playlist',l.liked?'':l.id,l.liked?'我喜欢的音乐':l.name)
   view.platform=e.platform
   view.index=+d.list
   mount();enterDetail()
   scroller.focus({preventScroll:true})
   return
  }
  const track=data.songs?.[Number(d.index??d.add)]
  let act
  if('artist'in d)act={kind:'start',source:'artist',query}
  else if('all'in d)act={kind:'start',source,query}
  else if(track&&('add'in d||source==='recent'||source==='search'))act={kind:'add'in d?'enqueue':'play',query:track.id}
  else if(track)act={kind:'start',source,query,value:+d.index,picked:true}
  if(!act)return
  if(act.kind==='start'&&e.platform)act.provider=e.platform
  // A second browser can replace this identity's login while the list is visible.
  const sourceID=track?.provider||e.platform
  if(context.profile)act.linked_ms=context.live.find(p=>p.id===sourceID)?.linked_ms
  const room=context.room
  b.disabled=true
  try{
   if(!await send(act))return
   if(act.kind==='enqueue')toast('已加入待播 · '+room.name)
   else if(!sheet.open&&e===current()&&!page.hidden&&!lower&&data===e.data&&context.room.id===room.id){
    if(mobile.matches&&(e===result||track))player(b)
    else if(e===result)search.close()
   }
  }finally{b.disabled=false}
 }
 scroller.addEventListener('keydown',e=>{
  if(result?.source!=='search'||!e.target.matches('.track')||!['ArrowUp','ArrowDown'].includes(e.key))return
  const row=e.target.closest('.song-row'),up=e.key==='ArrowUp'
  const sibling=up?row.previousElementSibling:row.nextElementSibling
  e.preventDefault()
  if(sibling)sibling.querySelector('.track')?.focus()
  else if(up)search.open()
 })
 document.addEventListener('keydown',e=>{
  if(e.key==='Escape'&&(landing||leave||search.active())&&!e.isComposing&&e.keyCode!==229&&!e.defaultPrevented&&!sheet.open&&!$('.choice-menu')){
   e.preventDefault()
   if(lower)lower()
   else if(search.active())search.close()
   else if(back)back()
   else if(landing)landing()
   else if(!root||!mobile.matches)close()
  }
 })
 function invalidate(){
  for(const e of [category,view]){
   if(!e||!['lists','liked','playlist'].includes(e.source))continue
   e.loaded=0
   if(leave&&e===current())load(e)
  }
 }
 return {open,close,sync,invalidate,start,search:find,player,fold:()=>open()}
}
