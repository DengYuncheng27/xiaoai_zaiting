import {$,app,api,esc,sheet,clearToast} from './ui.js'
import {pushLayer} from './layers.js'
import {icon} from './icons.js'
import {canSkip,time} from './format.js'
import {modePicker,syncMode} from './modes.js'
import {lineAt,linesFor} from './lrc.js'

const action=(key,name,glyph,n=21)=>'<button data-do="'+key+'" aria-label="'+name+'" title="'+name+'">'+icon(glyph,n)+'</button>'
const stub=(text,retry=false)=>'<div class="read-message">'+icon('note',27)+'<span>'+esc(text)+'</span>'+(retry?'<button data-read="retry">重新加载</button>':'')+'</div>'
const prefs={
 get(k,def=''){try{return localStorage.getItem('zaiting:'+k)??def}catch{return def}},
 set(k,v){try{localStorage.setItem('zaiting:'+k,String(v))}catch{}}
}

function template(){
 return '<div class="read-bg" aria-hidden="true"></div><div class="read-shell">'+
  '<header class="read-header"><button id="read-back" title="收起歌曲详情" aria-label="收起歌曲详情">'+icon('down',24)+'</button>'+
  '<div class="read-tabs" role="group" aria-label="歌曲详情"><button data-read="lyrics">歌词</button><button data-read="comments">评论</button></div>'+
  '<div class="read-device"></div></header>'+
  '<div class="read-main"><section class="read-album"><div class="read-art"></div><div class="read-meta"><h2></h2><p></p></div></section>'+
  '<section id="read-content"></section></div>'+
  '<footer class="read-player"><div class="read-time"><time></time><input type="range" id="reading-progress" min="0" step="1" aria-label="播放进度"><time></time></div>'+
  '<div class="read-controls">'+modePicker()+'<div class="read-middle">'+action('previous','上一首','previous',28)+action('toggle','播放','play',25)+action('next','下一首','next',28)+'</div>'+
  '<div class="read-side">'+action('volume','音量','volume')+action('queue','播放队列','queue',23)+'</div></div>'+
  '<button id="read-problem" data-do="diagnostics" hidden></button></footer></div>'
}

let reader
export function showReader(tab,room,send,demo){
 if(reader||!room.player.current.song.id)return
 clearToast()
 reader=new SongReader(tab,room,send,demo)
 reader.exit=pushLayer(()=>reader.close())
}
export function syncReader(room,waiting,online,dragging){
 if(!reader)return
 if(room.id!==reader.room.id||!room.player.current.song.id){reader.exit();return}
 reader.update(room,waiting,online,dragging)
}
export function readTime(ms){reader?.position(ms)}
export function closeReader(){reader?.exit()}
document.addEventListener('keydown',e=>{
 if(reader&&!sheet.open&&e.key==='Escape'){e.preventDefault();reader.exit()}
})

// A rotating square's bounding box grows as it turns. Use the record centre
// and the printed label's actual size so the two directions line up.
function recordBox(){
 const record=$('.record')?.getBoundingClientRect(),label=$('.label')
 if(!record||!label)return
 const width=label.offsetWidth
 return {width,left:record.left+(record.width-width)/2,top:record.top+(record.height-width)/2}
}
function moveCover(el,from,radius,duration){
 if(!el||!from?.width||from.top+from.width<=0||from.top>=innerHeight||matchMedia('(prefers-reduced-motion: reduce)').matches)return
 const to=el.getBoundingClientRect()
 if(!to.width||to.bottom<=0||to.top>=innerHeight)return
 const dx=from.left+from.width/2-to.left-to.width/2
 const dy=from.top+from.width/2-to.top-to.height/2
 el.animate([{transform:'translate('+dx+'px,'+dy+'px) scale('+from.width/to.width+')',borderRadius:radius},
  {transform:'none',borderRadius:getComputedStyle(el).borderRadius}],{duration,easing:'cubic-bezier(.2,.72,.18,1)'})
}

class SongReader{
 constructor(tab,room,send,demo){
  this.room=room
  this.tab=tab
  this.demo=demo
  this.send=send
  this.sort='hot'
  this.focus=document.activeElement
  this.scroll=window.scrollY
  const el=this.el=document.createElement('section')
  el.id='reader'
  el.setAttribute('aria-label','歌曲详情')
  el.innerHTML=template()
  this.content=$('#read-content',el)
  const origin=recordBox()
  $('.page').hidden=true
  app.append(el)
  el.addEventListener('click',e=>this.click(e))
  $('#read-back',el).onclick=()=>this.exit()
  this.onResize=()=>this.follow(false)
  window.addEventListener('resize',this.onResize)
  this.update(room,'',true,false)
  moveCover($('.read-art',el),origin,'50%',360)
  $('#read-back',el).focus({preventScroll:true})
 }
 close(){
  const art=$('.read-art',this.el)
  const from=art.getBoundingClientRect(),radius=getComputedStyle(art).borderRadius
  clearToast()
  this.cancel()
  window.removeEventListener('resize',this.onResize)
  this.el.remove()
  $('.page').hidden=false
  window.scrollTo(0,this.scroll)
  if(!sheet.open&&this.room.player.current.song.id===this.song.id)moveCover($('.label'),from,radius,280)
  const focus=this.focus?.isConnected?this.focus:$('.cover-zoom')||$('.go')
  focus?.focus({preventScroll:true})
  reader=null
 }
 cancel(){
  this.request?.abort()
  clearTimeout(this.resumeTimer)
  this.manual=false
  this.lines=null
  this.lyricBox=null
  this.active=-1
 }
 update(room,waiting,online,dragging){
  this.room=room
  const p=room.player
  const song=p.current.song
  const el=this.el
  const changed=this.song?.id!==song.id
  this.song=song
  if(changed){
   const src=esc(song.cover||'/art/3.svg')
   $('.read-art',el).innerHTML='<img alt="" src="'+src+'">'
   $('.read-bg',el).innerHTML='<img alt="" src="'+src+'">'
   const name=$('.read-meta h2',el)
   name.textContent=name.title=song.title
   const by=$('.read-meta p',el)
   by.textContent=by.title=[song.artist,song.album].filter(Boolean).join(' · ')
   this.match=false
   this.commentsCache=new Map()
   this.showingComments=null
   this.lyricData=new Map()
   this.key='offset:'+room.id+':'+song.id
   this.offset=Number(prefs.get(this.key,0))||0
   this.renderPage()
  }
  const busy=!!(waiting||p.busy)
  const disabled=!online||busy
  const btn=k=>$('[data-do="'+k+'"]',el)
  const device=$('.read-device',el)
  if(changed)device.innerHTML=icon(room.local?'device':'speaker',16)+'<span class="one-line">'+esc(room.name)+'</span>'
  const toggle=btn('toggle')
  const title=p.playing?'暂停':p.ended?'重新播放':'播放'
  const changing=busy&&!['volume','mode','finish','remove','enqueue'].includes(waiting||p.busy)
  const glyph=changing?'waiting':p.playing?'pause':'play'
  if(toggle.dataset.glyph!==glyph){
   toggle.innerHTML=changing?'<span class="spin"></span>':icon(glyph,25)
   toggle.dataset.glyph=glyph
  }
  toggle.title=title
  toggle.setAttribute('aria-label',title)
  toggle.disabled=busy||!online&&!(room.local&&p.playing)
  btn('previous').disabled=disabled||!p.hasPrevious
  btn('next').disabled=disabled||!canSkip(p)
  btn('volume').disabled=busy||!room.local&&!online
  syncMode($('.mode-picker',el),p.mode,disabled)
  const input=$('#reading-progress',el)
  input.max=Math.max(0,(song.duration||0)-1)
  input.disabled=busy||!song.duration||!online&&!room.local
  $('.read-time time:last-child',el).textContent=time(song.duration)
  const error=$('#read-problem',el)
  error.hidden=!p.problem&&online
  error.textContent=p.problem?p.problem+' · 查看过程':!online?'连接中断，正在重连':''
  if(!dragging||changed)this.position(p.position)
 }
 position(ms){
  this.ms=ms
  const input=$('#reading-progress',this.el)
  input.value=Math.min(+input.max,ms)
  input.style.setProperty('--progress',Math.min(100,100*ms/(Number(input.max)+1))+'%')
  input.setAttribute('aria-valuetext',time(ms))
  $('.read-time time:first-child',this.el).textContent=(this.room.player.estimated?'≈ ':'')+time(ms)
  if(!this.lines)return
  const i=lineAt(this.lines,ms+this.offset)
  if(this.active===i)return
  this.lyricBox.children[this.active]?.removeAttribute('aria-current')
  this.active=i
  this.lyricBox.children[i]?.setAttribute('aria-current','true')
  this.follow(true)
 }
 follow(smooth){
  if(!this.lyricBox||this.manual||this.lines[0]?.at==null)return
  const box=this.lyricBox,node=box.children[Math.max(0,this.active)]
  if(!node)return
  const top=node.offsetTop+node.offsetHeight/2-box.clientHeight*.45
  box.scrollTo({top,behavior:smooth&&!matchMedia('(prefers-reduced-motion: reduce)').matches?'smooth':'instant'})
 }
 browse(){
  if(!this.lyricBox||this.lines[0]?.at==null)return
  this.manual=true
  $('[data-read=follow]',this.el).hidden=false
  clearTimeout(this.resumeTimer)
  this.resumeTimer=setTimeout(()=>this.resume(),6000)
 }
 resume(){
  if(!this.lyricBox)return
  clearTimeout(this.resumeTimer)
  this.manual=false
  $('[data-read=follow]',this.el).hidden=true
  this.follow(true)
 }
 async click(e){
  const b=e.target.closest('button')
  if(!b||b.disabled||!this.el.isConnected)return
  const kind=b.dataset.read
  if(b.dataset.line!==undefined&&this.lines){
   const ms=this.lines[+b.dataset.line]?.at
   const p=this.room.player
   if(ms==null||$('#reading-progress',this.el).disabled||ms>=this.song.duration)return
   this.resume()
   const dest=Math.min(this.song.duration-1,Math.max(0,ms-this.offset))
   await this.send({kind:'seek',value:dest,revision:p.revision})
   return
  }
  switch(kind){
   case 'lyrics':case 'comments':
    if(this.tab!==kind){this.tab=kind;this.renderPage()}
    break
   case 'hot':case 'new':
    if(this.sort!==kind){this.sort=kind;this.renderPage()}
    break
   case 'match':case 'original':
    this.match=kind==='match'
    this.renderPage();break
   case 'retry':this.renderPage();break
   case 'more':this.commentPage(+b.dataset.offset);break
   case 'follow':this.resume();break
   case 'size':
    prefs.set('lyrics:size',((Number(prefs.get('lyrics:size'))||0)+1)%3)
    this.lyricOptions();break
   case 'translate':
    prefs.set('lyrics:translation',prefs.get('lyrics:translation')==='off'?'on':'off')
    this.lyricOptions();break
   case 'timing':{
    const pop=$('.time-adjust',this.el)
    pop.hidden=!pop.hidden
    b.setAttribute('aria-expanded',String(!pop.hidden))
    break
   }
   case 'reset':case 'earlier':case 'later':
    this.offset=kind==='reset'?0:Math.min(10000,Math.max(-10000,this.offset+(kind==='earlier'?200:-200)))
    prefs.set(this.key,this.offset)
    this.lyricOptions()
    this.position(this.ms)
    this.resume()
    break
  }
 }
 renderPage(){
  // Keep only this song's two comment tabs alive while the reader is open.
  // Never restore a half-loaded response after switching songs.
  if(this.showingComments&&!this.loadingComments){
   this.commentsCache.set(this.showingComments,{
    nodes:[...this.content.children],offset:$('.comment-scroll',this.content).scrollTop,seen:this.seen,
   })
  }
  this.showingComments=null
  this.cancel()
  for(const b of this.el.querySelectorAll('.read-tabs button'))b.setAttribute('aria-pressed',String(b.dataset.read===this.tab))
  if(this.tab==='lyrics')this.lyrics()
  else this.comments()
 }

 lyricOptions(){
  const root=this.content
  const scale=Number(prefs.get('lyrics:size'))||0
  const translate=prefs.get('lyrics:translation')!=='off'
  this.lyricBox.dataset.scale=String(scale)
  this.lyricBox.classList.toggle('translated',translate)
  $('[data-read=translate]',root).setAttribute('aria-pressed',String(translate))
  $('[data-read=size]',root).textContent=['标准','大字','特大'][scale]+' A'
  $('[data-read=reset]',root).textContent=this.offset===0?'已对齐':(this.offset>0?'提前 ':'延后 ')+Math.abs(this.offset/1000).toFixed(1)+' 秒'
  this.follow(false)
 }
 async lyrics(){
  const root=this.content
  root.innerHTML=stub(this.match?'正在网易云核对歌手和版本…':'正在读取歌词…')
  const signal=(this.request=new AbortController()).signal
  try{
   const data=this.lyricData.get(this.match)||await api('lyrics?id='+encodeURIComponent(this.song.id)+(this.match?'&match=1':''),undefined,signal)
   if(signal.aborted)return
   this.lyricData.set(this.match,data)
   const lines=linesFor(data)
   if(!lines.length){
    const empty=data.instrumental?'纯音乐，请欣赏':this.match?'网易云里没有找到匹配的同版歌词':'这首歌暂时没有歌词'
    root.innerHTML=stub(empty)
    if(data.canMatch&&!this.match&&!data.instrumental){
     $('.read-message',root).insertAdjacentHTML('beforeend','<button data-read="match">找同版歌词</button>')
    }
    return
   }
   const timed=lines[0].at!=null
   const bilingual=lines.some(s=>s.translation)
   const duration=this.song.duration
   const text=lines.map((l,i)=>{
    const words=esc(l.text)+(l.translation?'<small>'+esc(l.translation)+'</small>':'')
    return timed&&l.at<duration?'<button data-line="'+i+'" title="跳至 '+time(l.at)+'">'+words+'</button>':'<div>'+words+'</div>'
   }).join('')
   const source=data.fromAlbum?'网易云匹配 · '+esc(data.fromAlbum):''
   root.innerHTML=(source?'<div class="lyric-source"><span class="one-line" title="'+source+'">'+source+'</span><button data-read="original" aria-label="隐藏匹配的歌词">隐藏</button></div>':'')+
    '<div class="lyric-frame">'+
    '<div class="lyric-lines'+(timed?' synced':'')+'" tabindex="0" aria-label="歌词内容">'+text+'</div>'+
    '<button data-read="follow" hidden>'+icon('equalizer',15)+'回到当前</button></div>'+
    '<div class="lyric-options">'+
    (this.demo?'<small>示例歌词</small>':!timed?'<small>暂无逐句时间</small>':'')+
    '<button data-read="translate" '+(bilingual?'':'hidden')+' aria-label="显示译文">译文</button>'+
    '<button data-read="size" aria-label="切换歌词字号"></button>'+
    '<button data-read="timing" '+(timed?'':'hidden')+' aria-expanded="false">'+icon('clock',15)+'校准</button>'+
    '<div class="time-adjust" hidden><button data-read="earlier">提前 0.2 秒</button><button data-read="reset" aria-label="重置歌词时间" title="重置歌词时间"></button><button data-read="later">延后 0.2 秒</button></div></div>'
   this.lines=lines
   this.lyricBox=$('.lyric-lines',root)
   for(const ev of ['wheel','touchmove','pointerdown'])this.lyricBox.addEventListener(ev,()=>this.browse(),{passive:true})
   this.lyricBox.onkeydown=e=>{if(['ArrowUp','ArrowDown','Home','End','PageDown','PageUp','Tab'].includes(e.key))this.browse()}
   this.lyricOptions()
   this.position(this.ms)
   this.follow(false)
  }catch(err){
   if(!signal.aborted)root.innerHTML=stub(err.message,true)
  }
 }
 comments(){
  this.showingComments=this.sort
  this.loadingComments=false
  const saved=this.commentsCache.get(this.sort)
  if(saved){
   this.content.replaceChildren(...saved.nodes)
   this.seen=saved.seen
   $('.comment-scroll',this.content).scrollTop=saved.offset
   return
  }
  this.seen=new Set()
  this.content.innerHTML='<div class="comment-filter"><button data-read="hot">热门</button><button data-read="new">最新</button><small></small></div>'+
   '<div class="comment-scroll" tabindex="0" aria-label="评论列表"><div class="comments"></div><div class="comment-end"></div></div>'
  for(const b of this.content.querySelectorAll('.comment-filter button'))b.setAttribute('aria-pressed',String(b.dataset.read===this.sort))
  this.commentPage(0)
 }
 async commentPage(offset){
  this.loadingComments=true
  const tail=$('.comment-end',this.content),items=$('.comments',this.content)
  const more=(label,next=offset)=>'<button data-read="more" data-offset="'+next+'">'+label+'</button>'
  tail.innerHTML='<small>正在读取评论…</small>'
  const signal=(this.request=new AbortController()).signal
  try{
   const params=new URLSearchParams({id:this.song.id,sort:this.sort,offset})
   const data=await api('comments?'+params,undefined,signal)
   if(signal.aborted)return
   $('.comment-filter small',this.content).textContent=(this.demo?'示例 · ':'')+(this.sort==='hot'?'热门 ':'全部 ')+data.total.toLocaleString('zh-CN')+' 条'
   for(const c of data.items){
    if(this.seen.has(c.id))continue
    this.seen.add(c.id)
    const user=c.name||'云村听友'
    const date=c.time>0?new Date(c.time).toLocaleDateString('zh-CN'):''
    const initials=esc(Array.from(user)[0])
    const avatar=c.avatar?'<img alt="" width="34" height="34" loading="lazy" src="'+esc(c.avatar)+'">':''
    items.insertAdjacentHTML('beforeend','<article><div class="reader-avatar" aria-hidden="true">'+initials+avatar+'</div>'+
     '<div class="comment-text"><header><b class="one-line">'+esc(user)+'</b><time>'+esc(date)+'</time></header>'+
     '<p>'+esc(c.text)+'</p>'+(c.reply?'<blockquote>'+esc(c.reply)+'</blockquote>':'')+
     '<span class="read-likes" title="赞同数">'+icon('thumb',14)+c.likes.toLocaleString('zh-CN')+'</span></div></article>')
   }
   tail.innerHTML=data.next>offset?more('查看更多评论',data.next):this.seen.size?'<small>已经到底了</small>':stub(this.sort==='hot'?'还没有热门评论，看看最新吧':'这首歌暂时没有评论')
  }catch(err){
   if(!signal.aborted)tail.innerHTML='<small>'+esc(err.message)+'</small>'+more('重试')
  }finally{
   if(!signal.aborted)this.loadingComments=false
  }
 }
}
