import {api,$,esc,panel,sheet,backPanel} from './ui.js'
import {artwork,spin} from './remote.js'
import {icon} from './icons.js'
import {time} from './format.js'
import {modes,pickMode,setMode} from './modes.js'
import {requester} from './avatars.js'

export function row(s,i,queue=false,profiles){
 const song=s.song||s
 const reason=queue&&s.reason?'<span class="mix-reason'+(s.fresh?' fresh':'')+'">'+esc(s.reason)+'</span>':''
 const btn=queue?'<button data-remove="'+i+'" title="移出队列" aria-label="移除 '+esc(song.title)+'">'+icon('close',19)+'</button>':'<button data-add="'+i+'" title="下一首播放" aria-label="下一首播放 '+esc(song.title)+'">'+icon('add',20)+'</button>'
 return '<div class="song-row" data-song="'+esc(song.id)+'"><button class="track" data-index="'+i+'" title="播放 '+esc(song.title)+'"><span class="mini">'+artwork(song)+'</span><span class="song-info"><b class="one-line">'+esc(song.title)+'</b><small class="one-line">'+reason+esc(song.artist)+'</small></span></button>'+requester(profiles?.find(p=>p.id===s.owner))+'<time>'+time(song.duration)+'</time>'+btn+'</div>'
}
export function listing(list,i){
 return '<button class="collection" data-list="'+i+'"><div class="mini">'+artwork(list)+'</div><div class="song-info"><b class="one-line">'+esc(list.liked?'我喜欢的音乐':list.name)+'</b><small>'+list.count+' 首</small></div>'+icon('right',18)+'</button>'
}
function status(node,text){
 node.innerHTML='<p class="empty">'+esc(text)+'</p>'
}
export function pending(node){node.innerHTML='<div class="pending">'+spin+' 正在读取…</div>'}

export function syncQueue(room,waiting,online){
 if(sheet.open&&!waiting&&online)watching?.(room)
}
function target(room){
 return '<span class="destination">'+icon(room.local?'device':'speaker',15)+'<bdi class="one-line">'+esc(room.name)+'</bdi></span>'
}
// Group adjacent rows in their actual playback order. Indexes still refer
// to the full server snapshot, including when a group crosses a page.
function upcoming(q,next,limit,profiles){
 return next.slice(0,limit).map((item,i)=>{
  const first=!i||!!next[i-1].inserted!==!!item.inserted
  if(!first)return row(item,i,true,profiles)
  const title=item.inserted?'预约播放':(i||q.current.inserted?'继续播放':'接下来')
  const source=!item.inserted&&item.from?' · '+item.from:''
  let end=i+1
  while(end<next.length&&!!next[end].inserted===!!item.inserted)end++
  return '<div class="subhead'+(item.inserted?' reserved':'')+'" role="heading" aria-level="3">'+icon(item.inserted?'add':'lists',16)+'<span class="one-line">'+esc(title+source)+'</span><small>'+(end-i)+' 首</small></div>'+row(item,i,true,profiles)
 }).join('')
}

// Only the handle/title owns vertical drags. The queue itself always scrolls
// natively, including when the first row is at the top.
function pullQueue(title,signal){
 let drag
 title.onpointerdown=e=>{
  if(!e.isPrimary||e.button!==0||e.target.closest('button')||getComputedStyle(title).touchAction!=='none')return
  if(e.isTrusted)title.setPointerCapture(e.pointerId)
  drag={id:e.pointerId,y:e.clientY,calm:matchMedia('(prefers-reduced-motion:reduce)').matches}
 }
 title.onpointermove=e=>{
  if(e.pointerId!==drag?.id||drag.calm)return
  sheet.classList.add('pulling-queue')
  sheet.style.translate='0 '+Math.max(0,e.clientY-drag.y)+'px'
 }
 title.ontouchmove=e=>{
  if(drag&&e.touches.length===1&&e.cancelable)e.preventDefault()
 }
 function reset(){
  drag=null
  sheet.style.removeProperty('translate')
  sheet.classList.remove('pulling-queue')
 }
 title.onpointerup=title.onpointercancel=title.onlostpointercapture=e=>{
  if(e.pointerId!==drag?.id)return
  const close=e.type==='pointerup'&&e.clientY-drag.y>Math.min(100,sheet.clientHeight*.23)
  if(close&&!drag.calm){
   // Keep the touch target alive through touchend and finish the same motion.
   drag=null
   const slide=sheet.animate([{translate:sheet.style.translate},{translate:'0 100%'}],{duration:155,easing:'ease-out'})
   signal.addEventListener('abort',()=>slide.cancel(),{once:true})
   slide.onfinish=()=>{if(title.isConnected)backPanel()}
   return
  }
  reset()
  if(close)backPanel()
 }
 signal.addEventListener('abort',reset)
 window.addEventListener('resize',reset,{signal})
}

let watching
export function queue(room,send,profiles){
 const controller=new AbortController()
 panel('播放队列','<div id="queue-view"></div>',()=>{
  watching=null
  controller.abort()
 })
 const node=$('#queue-view')
 const scroller=$('.inside',sheet)
 const title=$('.panel-title',sheet)
 const count=document.createElement('small')
 count.className='queue-count'
 $('#sheet-title',title).after(count)
 pullQueue(title,controller.signal)
 let loading=false,shown,limit=80
 const load=async(jumped=false)=>{
  if(loading||!node.isConnected)return
  loading=true
  if(!node.firstChild)pending(node)
  try{
   const {queue:q,revision}=room.local?{queue:room.q,revision:room.q.revision}:
    await api('queue?room='+encodeURIComponent(room.id),undefined,controller.signal)
   if(!node.isConnected)return
   shown=revision
   // A jump consumes every row through the selected song. Its immediate
   // successor is now the first row, not the old numerical scroll offset.
   const y=jumped?0:scroller.scrollTop
   const focus=document.activeElement
   const restore=focus.id==='queue-mode'?'#queue-mode':focus.matches('.end-mode')?'.end-mode':null
   const next=q.next||[]
   count.textContent=next.length?'待播 '+next.length+' 首':''
   const mode=Object.hasOwn(modes,q.mode)?q.mode:'order'
   const then=q.finish?'播完本首后暂停，待播歌曲会保留':mode==='one'?'当前歌曲自动重复，按下一首可切歌':q.dailyFor?'点歌结束后，接着听每日推荐':mode==='loop'?'播到末尾后，从列表开头继续':mode==='shuffle'?'本轮播完会重新打乱顺序':(q.current.reason||next.some(it=>it.reason))?'随便听听 · 这一批播完会自动接着选歌':''
   const header='<div class="queue-header">'+target(room)+'<button id="queue-mode" aria-haspopup="menu" aria-expanded="false" data-mode="'+mode+'">'+icon(mode,18)+modes[mode]+icon('down',15)+'</button></div>'
   node.innerHTML=header+(q.current.song.id?
    '<div class="now-row">'+artwork(q.current.song)+'<div class="song-info"><b class="one-line">'+esc(q.current.song.title)+'</b><small class="one-line">'+esc([q.current.song.artist,q.current.from,q.current.reason].filter(Boolean).join(' · '))+'</small></div>'+requester(profiles?.find(p=>p.id===q.current.owner))+icon('equalizer')+'</div>'+
    '<button class="end-mode" role="switch" aria-checked="'+q.finish+'"><span>播完这首就停</span><i></i></button>'+
    (then?'<div class="note queue-note">'+icon('note',18)+then+'</div>':'')+'<div id="up-next"></div>'+
    (then||next.length?'':'<p class="empty">已经是最后一首</p>'):'<p class="empty">队列还是空的，去点首喜欢的歌吧</p>')
   function show(){
    if(!q.current.song.id)return
    $('#up-next',node).innerHTML=upcoming(q,next,limit,profiles)+(next.length>limit?'<button class="soft full" data-more>再看 80 首</button>':'')
   }
   show()
   const current=$('.now-row',node)
   if(current){
    current.setAttribute('aria-current','true')
    current.setAttribute('role','status')
    current.setAttribute('aria-label','当前曲目')
    if(jumped)current.classList.add('queue-changed')
   }
   scroller.scrollTop=y
   if(restore)$(restore,node)?.focus({preventScroll:true})
   if(focus.matches('[data-index],[data-remove]')){
    const key=focus.hasAttribute('data-index')?'index':'remove'
    const index=jumped?0:Math.min(+focus.dataset[key],next.length-1)
    const button=$('#up-next [data-'+key+'="'+index+'"]',node)||$('.end-mode',node)||$('#queue-mode',node)
    button.focus({preventScroll:true})
   }
   const change=async(kind,value)=>{
    if(loading||!node.isConnected)return
    loading=true
    node.setAttribute('aria-busy','true')
    if(kind==='jump')$('[data-index="'+value+'"]',node).classList.add('queue-starting')
    let ok=false
    try{
     ok=kind==='mode'?await setMode(send,revision,value):await send({kind,value,revision})
    }finally{
     loading=false
     await load(ok&&kind==='jump')
     node.removeAttribute('aria-busy')
    }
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
   count.textContent=''
   if(!node.isConnected)return
   node.onclick=null
   status(node,err.message)
   node.insertAdjacentHTML('beforeend','<button class="soft full" data-retry>重新读取</button>')
   $('[data-retry]',node).onclick=()=>load()
   shown=undefined
  }finally{loading=false}
 }
 watching=target=>{
  if(target.id===room.id&&shown!==undefined&&target.player.revision!==shown&&!target.player.busy)load()
 }
 load()
}
