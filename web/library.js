import {api,$,esc,panel,sheet,dismiss,toast} from './ui.js'
import {artwork,spin} from './remote.js'
import {icon} from './icons.js'
import {time,canSkip} from './format.js'
import {modes,pickMode,setMode} from './modes.js'

export function row(s,i,queue=false){
 const song=s.song||s
 const btn=queue?'<button data-remove="'+i+'" title="移出队列" aria-label="移除 '+esc(song.title)+'">'+icon('close',19)+'</button>':'<button data-add="'+i+'" title="下一首播放" aria-label="下一首播放 '+esc(song.title)+'">'+icon('add',20)+'</button>'
 return '<div class="song-row" data-song="'+esc(song.id)+'"><button class="track" data-index="'+i+'" title="播放 '+esc(song.title)+'"><span class="mini">'+artwork(song)+'</span><span class="song-info"><b class="one-line">'+esc(song.title)+'</b><small class="one-line">'+esc(song.artist)+'</small></span></button>'+'<time>'+time(song.duration)+'</time>'+btn+'</div>'
}
export function listing(list,i){
 return '<button class="collection" data-list="'+i+'"><div class="mini">'+artwork(list)+'</div><div class="song-info"><b class="one-line">'+esc(list.liked?'我喜欢的音乐':list.name)+'</b><small>'+list.count+' 首</small></div>'+icon('right',18)+'</button>'
}
function status(node,text){
 node.innerHTML='<p class="empty">'+esc(text)+'</p>'
}
export function pending(node){node.innerHTML='<div class="pending">'+spin+' 正在读取…</div>'}

// Library sheets keep their scroll position while transport controls follow
// the actual player. A refreshed speaker snapshot replaces the previous object.
let playback
export function syncLibrary(room,waiting,online){
 playback={room,waiting,online}
 if(!sheet.open)return
 if(!waiting&&online)watching?.(room)
 refreshDock()
}
function refreshDock(){
 const dock=$('.mini-player',sheet)
 if(!dock||!playback)return
 const {room,waiting,online}=playback
 const p=room.player,song=p.current.song
 dock.hidden=!song.id
 if(!song.id)return
 if(dock.dataset.song!==song.id){
  dock.dataset.song=song.id
  $('.mini-now',dock).innerHTML='<span class="mini">'+artwork(song)+'</span><span class="song-info"><b class="one-line">'+esc(song.title)+'</b><small class="one-line">'+esc(song.artist)+' · '+esc(room.name)+'</small></span>'
 }
 const pause=$('[data-mini=toggle]',dock)
 const label=p.playing?'暂停':'播放'
 if(pause.getAttribute('aria-label')!==label){
  pause.innerHTML=icon(p.playing?'pause':'play',19)
  pause.setAttribute('aria-label',label)
 }
 pause.disabled=!!waiting||!!p.busy||(!online&&!(room.local&&p.playing))
 $('[data-mini=next]',dock).disabled=!!waiting||!!p.busy||!online||!canSkip(p)
 const results=$('.results',sheet)
 if(results&&results.dataset.song!==song.id){
  results.dataset.song=song.id
  for(const b of results.querySelectorAll('.track')){
   if(b.parentElement.dataset.song===song.id)b.setAttribute('aria-current','true')
   else b.removeAttribute('aria-current')
  }
 }
}
sheet.addEventListener('panelrestore',refreshDock)
function addDock(room,send,onReturn){
 sheet.insertAdjacentHTML('beforeend','<footer class="mini-player" hidden><button class="mini-now" data-mini="return" aria-label="回到播放器"></button>'+
  '<button data-mini="toggle"></button><button data-mini="next" aria-label="下一首">'+icon('next',21)+'</button></footer>')
 const dock=$('.mini-player',sheet)
 dock.onclick=e=>{
  const b=e.target.closest('button')
  if(!b||b.disabled||playback.room.id!==room.id)return
  if(b.dataset.mini==='return'){dismiss();onReturn();return}
  const p=playback.room.player
  send({kind:b.dataset.mini==='toggle'?(p.playing?'pause':'resume'):'next',revision:p.revision})
 }
 refreshDock()
}

function target(room){
 return '<span class="destination">'+icon(room.local?'device':'speaker',15)+'<bdi class="one-line">'+esc(room.name)+'</bdi></span>'
}
export function searchMusic(room,send,demo,onVoice,onReturn){
 let c,waiting=false,controller,timer,term=''
 const hint=demo?'演示曲库里有晴天、泡沫、成都等 20 首歌':'输入歌曲名或歌手名'
 panel('搜索与点歌','<form class="lookup"><input aria-label="搜歌曲或歌手" type="search" name="q" maxlength="96" placeholder="搜歌曲或歌手" autocomplete="off"><button class="primary">搜索</button></form><button class="text" data-do="voice">'+icon('speech',17)+'用一句话点歌</button><div class="results"></div>',()=>{
  clearTimeout(timer)
  controller?.abort()
 })
 const node=$('.results',sheet)
 addDock(room,send,onReturn)
 $('[data-do=voice]',sheet).onclick=onVoice
 const action=async a=>{
  if(waiting||!node.isConnected)return
  waiting=true
  try{
   node.classList.add('waiting')
   const success=await send(a)
   if(!node.isConnected||!success)return
   if(a.kind==='enqueue')toast('已加入待播 · '+room.name)
   else dismiss()
  }finally{node.classList.remove('waiting');waiting=false}
 }
 const fetchList=async()=>{
  controller?.abort()
  if(!term.trim()){status(node,hint);return}
  controller=new AbortController()
  const signal=controller.signal
  pending(node)
  const q=new URLSearchParams({source:'search',query:term,room:room?.id||''})
  try{
   const result=await api('library?'+q,undefined,signal)
   if(signal.aborted)return
   c=result
   if(!c.songs?.length){status(node,'没有找到这首歌，换一个关键词试试');return}
   let html='<div class="list-top"><small>'+c.songs.length+' 首</small>'+target(room)+'</div>'
   if(c.songs.some(s=>s.artist.includes(term.trim()))){
    html+='<button class="text" data-artist>'+icon('play',14)+'播放「'+esc(term.trim())+'」的歌</button>'
   }
   html+='<p class="instructions">点歌立即插播，原来的队列会保留</p>'
   const more=()=>'<button class="soft full" data-more>再看 80 首</button>'
   let limit=80
   const renderPage=()=>{
    node.innerHTML=html+c.songs.slice(0,limit).map((s,i)=>row(s,i)).join('')+(c.songs.length>limit?more():'')
    delete node.dataset.song
    refreshDock()
   }
   renderPage()
   node.onclick=e=>{
    const b=e.target.closest('button')
    if(!b||waiting)return
    const d=b.dataset
    if('more' in d){limit+=80;renderPage();return}
    if('artist'in d){action({kind:'start',source:'artist',query:term.trim()});return}
    const s=c.songs[Number(d.index??d.add)]
    if(s)action({kind:'add'in d?'enqueue':'play',query:s.id})
   }
  }catch(err){
   if(signal.aborted)return
   status(node,err.message)
   node.insertAdjacentHTML('beforeend','<button class="soft full" data-retry>重新读取</button>')
   $('[data-retry]',node).onclick=fetchList
  }
 }
 {
  const form=$('.lookup',sheet)
  const input=$('input',form)
  input.focus()
  let composing=false
  form.onsubmit=e=>{
   e.preventDefault()
   if(composing)return
   clearTimeout(timer)
   term=input.value
   fetchList()
  }
  const schedule=()=>{
   controller?.abort();clearTimeout(timer)
   term=input.value
   if(!term.trim()){status(node,hint);return}
   // Old rows must not submit a new query or a stale list position.
   pending(node)
   timer=setTimeout(fetchList,320)
  }
  // Some input methods don't send a final non-composing input event.
  // Register composition events explicitly and coalesce either event order.
  input.addEventListener('compositionstart',()=>{
   composing=true
   controller?.abort()
   clearTimeout(timer)
  })
  input.addEventListener('compositionend',()=>{composing=false;schedule()})
  input.oninput=e=>{if(!composing&&!e.isComposing)schedule()}
 }

 fetchList()
}

// Group adjacent rows in their actual playback order. Indexes still refer
// to the full server snapshot, including when a group crosses a page.
function upcoming(q,next,limit){
 return next.slice(0,limit).map((item,i)=>{
  const first=!i||!!next[i-1].inserted!==!!item.inserted
  if(!first)return row(item,i,true)
  const title=item.inserted?'预约播放':(i||q.current.inserted?'继续播放':'接下来')
  const source=!item.inserted&&item.from?' · '+item.from:''
  let end=i+1
  while(end<next.length&&!!next[end].inserted===!!item.inserted)end++
  return '<div class="subhead"><span class="one-line">'+esc(title+source)+'</span><small>'+(end-i)+' 首</small></div>'+row(item,i,true)
 }).join('')
}
let watching
export function queue(room,send){
 const controller=new AbortController()
 panel('播放队列','<div id="queue-view"></div>',()=>{
  watching=null
  controller.abort()
 })
 const node=$('#queue-view')
 const scroller=$('.inside',sheet)
 let loading=false,shown,limit=80
 const load=async()=>{
  if(loading||!node.isConnected)return
  loading=true
  if(!node.firstChild)pending(node)
  try{
   const {queue:q,revision}=room.local?{queue:room.q,revision:room.q.revision}:
    await api('queue?room='+encodeURIComponent(room.id),undefined,controller.signal)
   if(!node.isConnected)return
   shown=revision
   const y=scroller.scrollTop
   const focus=document.activeElement
   const restore=focus.id==='queue-mode'?'#queue-mode':focus.matches('.end-mode')?'.end-mode':null
   const next=q.next||[]
   const mode=Object.hasOwn(modes,q.mode)?q.mode:'order'
   const then=q.finish?'播完本首后暂停，待播歌曲会保留':mode==='one'?'当前歌曲自动重复，按下一首可切歌':q.dailyFor?'点歌结束后，接着听每日推荐':mode==='loop'?'播到末尾后，从列表开头继续':mode==='shuffle'?'本轮播完会重新打乱顺序':''
   const header='<div class="queue-header">'+target(room)+'<button id="queue-mode" aria-haspopup="menu" aria-expanded="false" data-mode="'+mode+'">'+icon(mode,18)+modes[mode]+icon('down',15)+'</button></div>'
   node.innerHTML=header+(q.current.song.id?
    '<div class="now-row">'+artwork(q.current.song)+'<div class="song-info"><b class="one-line">'+esc(q.current.song.title)+'</b><small class="one-line">'+esc([q.current.song.artist,q.current.from].filter(Boolean).join(' · '))+'</small></div>'+icon('equalizer')+'</div>'+
    '<button class="end-mode" role="switch" aria-checked="'+q.finish+'"><span>播完这首就停</span><i></i></button>'+
    (then?'<div class="note queue-note">'+icon('note',18)+then+'</div>':'')+'<div id="up-next"></div>'+
    (then||next.length?'':'<p class="empty">已经是最后一首</p>'):'<p class="empty">队列还是空的，去点首喜欢的歌吧</p>')
   function show(){
    if(!q.current.song.id)return
    $('#up-next',node).innerHTML=upcoming(q,next,limit)+(next.length>limit?'<button class="soft full" data-more>再看 80 首</button>':'')
   }
   show()
   scroller.scrollTop=y
   if(restore)$(restore,node)?.focus({preventScroll:true})
   const change=async(kind,value)=>{
    if(loading||!node.isConnected)return
    loading=true
    node.classList.add('waiting')
    const ok=kind==='mode'?await setMode(send,revision,value):await send({kind,value,revision})
    node.classList.remove('waiting')
    loading=false
    if(!node.isConnected)return
    if(ok&&kind==='jump'){dismiss();return}
    load()
   }
   node.onclick=e=>{
    const b=e.target.closest('button')
    if(!b||loading)return
    if(b.id==='queue-mode'){pickMode(b,key=>change('mode',key));return}
    const d=b.dataset
    if('more'in d){limit+=80;show();return}
    if(b.classList.contains('end-mode'))change('finish',Number(!q.finish))
    else if('remove'in d)change('remove',Number(d.remove))
    else if('index'in d)change('jump',Number(d.index))
   }
  }catch(err){
   if(!node.isConnected)return
   node.onclick=null
   status(node,err.message)
   node.insertAdjacentHTML('beforeend','<button class="soft full" data-retry>重新读取</button>')
   $('[data-retry]',node).onclick=load
   shown=undefined
  }finally{loading=false}
 }
 watching=target=>{
  if(target.id===room.id&&shown!==undefined&&target.player.revision!==shown&&!target.player.busy)load()
 }
 load()
}
