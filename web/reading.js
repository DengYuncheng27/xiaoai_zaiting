import {$,api,esc,sheet,toast} from './ui.js'
import {pushLayer} from './layers.js'
import {icon} from './icons.js'
import {time} from './format.js'
import {lineAt,linesFor,communityLines} from './lrc.js'
import {wordView,canRender} from './word-view.js'
import {SungLine,restAt,restDots,lightDots} from './singing.js'

const stub=(text,retry=false)=>'<div class="read-message">'+icon('note',27)+'<span>'+esc(text)+'</span>'+(retry?'<button data-read="retry">重新加载</button>':'')+'</div>'
const prefs={
 get(k,def=''){try{return localStorage.getItem('zaiting:'+k)??def}catch{return def}},
 set(k,v){try{localStorage.setItem('zaiting:'+k,String(v))}catch{}}
}
const bounded=ms=>Math.min(10000,Math.max(-10000,Number(ms)||0))
const offsetLabel=ms=>(ms>0?'提前 ':ms<0?'延后 ':'')+(Math.abs(ms)/1000).toFixed(1)+' 秒'
function timeRow(speaker=false){
 const label=speaker?'这台音箱':'这首歌',prefix=speaker?'speaker-':'',step=speaker?'0.1':'0.2'
 return '<div class="time-row" role="group" aria-label="'+label+'的歌词时间"><span>'+label+'</span><div>'+
  '<button data-read="'+prefix+'earlier" aria-label="'+label+'的歌词提前 '+step+' 秒" title="提前 '+step+' 秒">提前</button>'+
  '<button class="reset-offset" data-read="'+prefix+'reset" title="重置'+label+'的歌词时间"></button>'+
  '<button data-read="'+prefix+'later" aria-label="'+label+'的歌词延后 '+step+' 秒" title="延后 '+step+' 秒">延后</button></div></div>'
}

// One player owns the clock and transport. Only the words beside the
// record change when opening comments. Their scroll areas stay independent.
export class SongPanel{
 constructor(send){
  this.send=send
  this.el=$('#hero')
  this.sort='hot'
  this.calm=matchMedia('(prefers-reduced-motion: reduce)')
  this.calm.addEventListener('change',()=>{
   this.mountView()
   this.position(this.ms)
   this.follow(false)
  })
  document.addEventListener('visibilitychange',()=>this.position(this.ms))
  this.resize=new ResizeObserver(()=>{
   if(this.leaveTools&&!this.el.hidden&&!this.trigger.offsetWidth)this.closeTools()
   if(this.manual&&this.lyricBox&&!this.lyricBox.clientHeight)this.resume(false)
   this.viewer?.layout()
   this.position(this.ms)
   this.follow(false)
  })
  this.el.addEventListener('input',e=>{
   if(this.manual&&e.target.id==='progress')this.resume(false)
  })
  this.el.addEventListener('click',e=>this.click(e))
  document.addEventListener('fullscreenchange',()=>this.screenChange())
  document.addEventListener('pointerdown',e=>{
   if(!e.target.closest('.lyric-options,.type-btn'))this.closeTools()
  })
  document.addEventListener('keydown',e=>{
   if(e.key!=='Escape'||e.defaultPrevented||sheet.open||this.el.hidden||e.isComposing||$('.choice-menu'))return
   if(this.closeTools())this.trigger?.focus({preventScroll:true})
   else if(this.exit)this.exit()
   else return
   e.preventDefault()
  })
 }
 screenChange(){
  const screen=$('[data-read=fullscreen]',this.el)
  if(!screen)return
  const full=!!document.fullscreenElement
  screen.hidden=!document.fullscreenEnabled
  screen.setAttribute('aria-label',screen.title=full?'退出全屏':'全屏')
  screen.innerHTML='<span>'+screen.title+'</span>'+icon(full?'contract':'expand',17)
 }
 closeTools(){
  if(this.leaveTools){this.leaveTools();return true}
  return this.closeTiming()
 }
 closeTiming(){
  const pop=$('.time-adjust:not([hidden])',this.el)
  if(!pop)return false
  pop.hidden=true
  $('[data-read=timing]',this.el).setAttribute('aria-expanded','false')
  return true
 }
 reset(){
  this.viewer?.close()
  this.viewer=this.pendingScore=null
  this.leaveTools?.()
  this.lyricRequest?.abort()
  this.commentRequest?.abort()
  this.resize.disconnect()
  clearTimeout(this.resumeTimer)
  this.manual=false
  this.cue=null
  this.lines=this.lyricBox=this.root=null
  this.active=this.upcoming=-1
  this.ink=this.dots=this.trigger=null
  this.commentsCache=new Map()
  this.showingComments=null
  this.lyricData=new Map()
 }
 mountView(){
  this.viewer?.close()
  this.viewer=null
  if(!this.lyricBox||!this.lines||this.calm.matches||!canRender(this.lines))return
  this.viewer=wordView(this.lyricBox,this.lines,{
   choose:i=>this.lyricBox.children[i]?.closest('button')?.click(),
   preview:i=>{
    if(this.manual&&this.lyricBox.matches('.has-view:not(:focus-within)'))this.previewLine(this.lyricBox.children[i])
   },
   browse:()=>this.browse(),dismiss:()=>this.closeTools()
  })
 }
 update(room,demo){
  this.room=room
  const root=$('#lyrics',this.el)
  if(root===this.root){
   if(this.manual)this.cue.disabled=$('#progress',this.el).disabled
   return
  }
  this.reset()
  if(!root){
   this.exit?.()
   return
  }
  this.demo=demo
  this.root=root
  this.content=$('#comments',this.el)
  this.song=room.player.current.song
  this.ms=room.player.position
  this.match=false
  this.key='offset:'+room.id+':'+this.song.id
  this.songOffset=bounded(prefs.get(this.key))
  // Group audio follows the sender's clock. Never inherit a member's delay.
  this.speakerKey=room.local||room.members?'':'lyrics:output:'+room.id
  this.speakerOffset=this.speakerKey?bounded(prefs.get(this.speakerKey)):0
  this.showTab()
  this.lyrics()
 }
 toggleComments(openOnly=false){
  if(!this.root)return
  if(this.exit){
   if(!openOnly)this.exit()
   return
  }
  this.closeTools()
  this.exit=pushLayer(()=>{
   this.exit=null
   this.showTab()
   if(!this.el.hidden&&!sheet.open)$('.comments-btn',this.el)?.focus({preventScroll:true})
  })
  this.showTab()
  $('[data-read="'+this.sort+'"]',this.content)?.focus({preventScroll:true})
 }
 showTab(){
  const comments=!!this.exit
  this.el.classList.toggle('discussing',comments)
  if(!this.root)return
  const button=$('.comments-btn',this.el)
  button.innerHTML=icon(comments?'lyrics':'comment',21)+'<span>'+(comments?'歌词':'评论')+'</span>'
  button.setAttribute('aria-label',button.title=comments?'返回歌词':'查看评论')
  button.setAttribute('aria-controls','read-content')
  this.root.hidden=comments
  this.content.hidden=!comments
  this.position(this.ms)
  if(comments){
   if(!this.showingComments)this.comments()
  }else{
   this.resume(false)
  }
 }
 get offset(){return this.songOffset+this.speakerOffset}
 position(ms){
  const jump=Math.abs(this.ms-ms)>950
  this.ms=ms
  if(this.pendingScore)this.upgradeLyrics()
  if(this.lines?.[0]?.at==null)return
  const t=ms+this.offset
  const visible=!this.el.classList.contains('vinyl')&&!this.root.hidden&&!this.el.hidden&&!document.hidden
  this.viewer?.clock(t,visible&&!sheet.open&&this.el.classList.contains('playing'),jump)
  if(!visible)return
  const i=lineAt(this.lines,t),gap=restAt(this.lines,i,t)
  const current=gap?-1:i,upcoming=gap?.index??-1
  if(current!==this.active||upcoming!==this.upcoming){
   const rows=this.lyricBox.children
   rows[this.active]?.removeAttribute('aria-current')
   this.ink?.clear()
   this.dots?.remove()
   this.ink=this.dots=null
   this.active=current
   this.upcoming=upcoming
   if(gap){
    this.dots=restDots()
    rows[upcoming].prepend(this.dots)
   }else if(i>=0){
    const row=rows[i]
    row.setAttribute('aria-current','true')
    const until=this.lines[i+1]?.at??(this.song.duration||Infinity)
    if(this.lines[i].words)this.ink=new SungLine($('.verse',row),this.lines[i],until)
   }
   this.follow(!jump)
  }
  if(gap)lightDots(this.dots,gap.progress,this.calm.matches)
  else this.ink?.update(t,this.calm.matches)
 }
 follow(smooth){
  if(!this.lyricBox||this.root.hidden||this.el.hidden||this.el.classList.contains('vinyl')||this.manual||this.lines[0]?.at==null)return
  const box=this.lyricBox,node=box.children[Math.max(0,this.active,this.upcoming)]
  if(node)this.center(node,smooth)
 }
 center(node,smooth){
  const box=this.lyricBox
  const top=node.offsetTop+node.offsetHeight/2-box.clientHeight*.45
  box.scrollTo({top,behavior:smooth&&!this.calm.matches?'smooth':'instant'})
 }
 // One Tab stop for a whole song, even if it has hundreds of timestamps.
 // Arrow keys browse without seeking. Only activate a line on click or Enter.
 browseKey(e){
  if(e.defaultPrevented||e.altKey||e.metaKey||e.ctrlKey)return
  const box=this.lyricBox
  if(e.key==='PageDown'||e.key==='PageUp'){this.browse();return}
  if(!['ArrowUp','ArrowDown','Home','End'].includes(e.key))return
  const options=box.querySelectorAll('button[data-line]')
  if(!options.length)return
  const at=Number(e.target.dataset.line??Math.max(this.active,this.upcoming))
  const i=e.key==='Home'?0:e.key==='End'?options.length-1:at+(e.key==='ArrowUp'?-1:1)
  const target=options[Math.min(options.length-1,Math.max(0,i))]
  e.preventDefault()
  this.browse()
  target.focus({preventScroll:true})
  this.center(target,false)
  this.previewLine(target)
 }
 browse(){
  if(!this.lyricBox||this.lines[0]?.at==null)return
  this.manual=true
  this.cue.parentElement.hidden=false
  clearTimeout(this.resumeTimer)
  this.resumeTimer=setTimeout(()=>this.resume(),6000)
 }
 // The line intersecting the same 45% anchor as follow() can have any
 // height (translations, wrapped lines). Never estimate from row count.
 previewScroll(){
  if(!this.manual||!this.lyricBox.clientHeight)return
  this.browse() // Inertial scrolling extends the reading window.
  const box=this.lyricBox,rows=box.children,y=box.scrollTop+box.clientHeight*.45
  let lo=0,hi=rows.length-1
  while(lo<hi){
   const mid=(lo+hi+1)>>>1
   if(rows[mid].offsetTop<=y)lo=mid
   else hi=mid-1
  }
  this.previewLine(rows[lo])
 }
 lineTime(ms){
  // An output offset belongs to the display clock and must not trim a syllable.
  return Math.min(this.song.duration-1,Math.max(0,ms-this.songOffset))
 }
 previewLine(row){
  const i=row?.dataset.line
  const cue=this.cue
  if(cue.dataset.index===i)return
  this.lyricBox.children[cue.dataset.index]?.classList.remove('cue-line')
  delete cue.dataset.index
  cue.hidden=i===undefined
  if(cue.hidden)return
  row.classList.add('cue-line')
  cue.dataset.index=i
  cue.disabled=$('#progress',this.el).disabled
  const label=time(this.lineTime(this.lines[i].at))
  $('time',cue).textContent=label
  cue.setAttribute('aria-label','从 '+label+' 播放，'+this.lines[i].text)
 }
 resume(smooth=true){
  if(!this.lyricBox)return
  clearTimeout(this.resumeTimer)
  if(this.manual)this.viewer?.follow()
  this.manual=false
  this.previewLine(null)
  this.cue.parentElement.hidden=true
  this.upgradeLyrics()
  this.follow(smooth)
 }
 async click(e){
  const b=e.target.closest('button')
  if(!b||b.disabled||!this.el.isConnected)return
  const kind=b.dataset.read
  if((kind==='cue'||b.dataset.line!==undefined)&&this.lines){
   const ms=this.lines[kind==='cue'?b.dataset.index:b.dataset.line]?.at
   const p=this.room.player
   if(ms==null||$('#progress',this.el).disabled||ms>=this.song.duration||!this.root.contains(b))return
   const dest=this.lineTime(ms)
   this.resume()
   await this.send({kind:'seek',value:dest,revision:p.revision})
   return
  }
  switch(kind){
   case 'fullscreen':
    try{
     if(document.fullscreenElement)await document.exitFullscreen()
     else await document.documentElement.requestFullscreen()
     this.closeTools()
    }catch{toast('当前浏览器无法切换全屏')}
    break
   case 'lyrics':this.exit?.();break
   case 'hot':case 'new':
    if(this.sort!==kind){
     this.commentRequest?.abort()
     if(!this.loadingComments)this.commentsCache.set(this.sort,{
      nodes:[...this.content.children],offset:$('.comment-scroll',this.content).scrollTop,seen:this.seen,
     })
     this.sort=kind
     this.comments()
     $('[data-read="'+kind+'"]',this.content).focus({preventScroll:true})
    }
    break
   case 'match':case 'original':
    this.match=kind==='match'
    this.lyrics();break
   case 'retry':this.lyrics();break
   case 'more':this.commentPage(+b.dataset.offset);break
   case 'follow':this.resume();break
   case 'size':
    prefs.set('lyrics:size',b.dataset.size)
    this.lyricOptions();break
   case 'translate':
    prefs.set('lyrics:translation',prefs.get('lyrics:translation')==='off'?'on':'off')
    this.lyricOptions();break
   case 'community':
    prefs.set('lyrics:community',prefs.get('lyrics:community')==='off'?'on':'off')
    this.lyrics();break
   case 'tools':
    if(this.leaveTools)this.leaveTools()
    else{
     b.setAttribute('aria-expanded','true')
     this.leaveTools=pushLayer(()=>{
      this.leaveTools=null
      b.setAttribute('aria-expanded','false')
      this.closeTiming()
      queueMicrotask(()=>this.upgradeLyrics())
     })
     if(!e.detail)$('[data-read=size][aria-pressed=true]',this.root).focus({preventScroll:true})
    }
    break
   case 'timing':{
    const pop=$('.time-adjust',this.el)
    pop.hidden=!pop.hidden
    b.setAttribute('aria-expanded',String(!pop.hidden))
    break
   }
   case 'reset':case 'earlier':case 'later':
   case 'speaker-reset':case 'speaker-earlier':case 'speaker-later':{
    const speaker=kind.startsWith('speaker-')
    if(speaker&&!this.speakerKey)return
    const step=speaker?100:200
    const field=speaker?'speakerOffset':'songOffset'
    this[field]=kind.endsWith('reset')?0:bounded(this[field]+(kind.endsWith('earlier')?step:-step))
    prefs.set(speaker?this.speakerKey:this.key,this[field])
    this.lyricOptions()
    this.position(this.ms)
    this.resume()
    break
   }
  }
 }
 lyricOptions(){
  const root=this.root
  const scale=['0','1','2'].indexOf(prefs.get('lyrics:size'))
  const translate=prefs.get('lyrics:translation')!=='off'
  this.lyricBox.dataset.scale=String(Math.max(0,scale))
  this.lyricBox.classList.toggle('translated',translate)
  $('[data-read=translate]',root).setAttribute('aria-pressed',String(translate))
  for(const b of root.querySelectorAll('[data-read=size]'))b.setAttribute('aria-pressed',String(b.dataset.size===this.lyricBox.dataset.scale))
  $('[data-read=reset]',root).textContent=offsetLabel(this.songOffset)
  if(this.speakerKey)$('[data-read=speaker-reset]',root).textContent=offsetLabel(this.speakerOffset)
  $('[data-read=timing] span',root).textContent=this.offset?offsetLabel(this.offset):this.songOffset?'已抵消':'默认'
  this.viewer?.layout()
  this.follow(false)
 }
 upgradeLyrics(){
  // A slower source must never pull the user out of a verse or an open menu.
  if(!this.pendingScore||this.manual||this.leaveTools||this.lyricBox?.contains(document.activeElement))return
  const {data,lines,track}=this.pendingScore
  this.pendingScore=null
  this.showLyrics(data,lines,track)
 }
 async lyrics(){
  const root=this.root
  this.viewer?.close()
  this.viewer=this.pendingScore=null
  this.closeTools()
  this.trigger=null
  root.innerHTML=stub(this.match?'正在网易云核对歌手和版本…':'正在读取歌词…')
  this.lyricRequest?.abort()
  this.resize.disconnect()
  clearTimeout(this.resumeTimer)
  this.manual=false
  this.lines=this.lyricBox=null
  this.active=this.upcoming=-1
  this.ink=this.dots=null
  const signal=(this.lyricRequest=new AbortController()).signal
  const id=encodeURIComponent(this.song.id)
  const enabled=!this.demo&&!this.match&&prefs.get('lyrics:community')!=='off'
  const extra=enabled?(this.lyricData.get('words')||api('lyrics/words?id='+id,undefined,signal).then(track=>{
   if(!signal.aborted)this.lyricData.set('words',track)
   return track
  },()=>null)):null
  try{
   const url='lyrics?id='+id+(this.match?'&match=1':'')
   let data=this.lyricData.get(this.match)
   if(!data){
    try{
     data=await api(url,undefined,signal)
     if(!signal.aborted)this.lyricData.set(this.match,data)
    }catch(err){
     if(!extra||signal.aborted)throw err
     const track=await extra
     if(!communityLines(track,[],this.song.duration))throw err
     data={}
    }
   }
   if(signal.aborted)return
   const lines=linesFor(data)
   if(!extra||data.instrumental)return this.showLyrics(data,lines)
   if(lines.length&&!this.lyricData.has('words'))this.showLyrics(data,lines)
   const track=await extra
   if(signal.aborted)return
   const upgraded=communityLines(track,lines,this.song.duration)
   if(upgraded){
    this.pendingScore={data,lines:upgraded,track}
    this.upgradeLyrics()
   }else if(!this.lyricBox)this.showLyrics(data,lines)
  }catch(err){
   if(!signal.aborted&&!this.lyricBox)root.innerHTML=stub(err.message,true)
  }
 }
 showLyrics(data,lines,track){
   const root=this.root
   this.viewer?.close()
   this.viewer=this.ink=this.dots=null
   this.resize.disconnect()
   this.active=this.upcoming=-1
   if(!lines.length){
    const empty=data.instrumental?'纯音乐，请欣赏':this.match?'网易云里没有找到匹配的同版歌词':'这首歌暂时没有歌词'
    root.innerHTML=stub(empty)
    if(data.canMatch&&!this.match&&!data.instrumental){
     $('.read-message',root).insertAdjacentHTML('beforeend','<button data-read="match">找同版歌词</button>')
    }
    return
   }
   const timed=lines[0].at!=null
   const detail=track?'AMLL 逐字歌词'+(track.author?' · @'+esc(track.author):''):
    !timed?'纯文本歌词':lines.some(l=>l.words)?'平台逐字歌词':'逐句歌词'
   const bilingual=lines.some(s=>s.translation)
   const duration=this.song.duration
   const text=lines.map((l,i)=>{
    const words='<span class="verse">'+esc(l.text)+'</span>'+(l.translation?'<small>'+esc(l.translation)+'</small>':'')
    return timed&&l.at<duration?'<button tabindex="-1" data-line="'+i+'" title="跳至 '+time(l.at)+'">'+words+'</button>':'<div>'+words+'</div>'
   }).join('')
   const source=data.fromAlbum?'网易云匹配 · '+esc(data.fromAlbum):''
   root.innerHTML=(source?'<div class="lyric-source"><span class="one-line" title="'+source+'">'+source+'</span><button data-read="original" aria-label="隐藏匹配的歌词">隐藏</button></div>':'')+
    '<div class="lyric-frame">'+
    '<div class="lyric-lines'+(timed?' synced':'')+'" tabindex="0" role="group" aria-label="歌词内容"'+
     (timed&&duration?' aria-description="上下键选择歌词，回车跳转"':'')+'>'+text+'</div>'+
    '<div class="read-jump" hidden><button data-read="cue" hidden>'+icon('play',16)+'<time></time>从这句播放</button>'+
    '<button data-read="follow">'+icon('equalizer',15)+'回到当前</button></div></div>'+
    '<div class="lyric-bar"><button class="type-btn" data-read="tools" aria-label="歌词设置" title="歌词设置" aria-expanded="false" aria-controls="lyric-settings">A<span>a</span></button>'+
    '<div class="lyric-options" id="lyric-settings" role="group" aria-label="歌词设置">'+
    '<div class="size-row">歌词字号<div role="group" aria-label="歌词字号">'+['标准','大','特大'].map((name,i)=>'<button data-read="size" data-size="'+i+'">'+name+'</button>').join('')+'</div></div>'+
    '<button data-read="translate" '+(bilingual?'':'hidden')+'>显示译文<i aria-hidden="true"></i></button>'+
    '<button data-read="timing" '+(timed?'':'hidden')+' aria-controls="lyric-offset" aria-expanded="false">歌词时间<span></span>'+icon('down',15)+'</button>'+
    '<div class="time-adjust" id="lyric-offset" hidden>'+timeRow()+(this.speakerKey?timeRow(true):'')+'</div>'+
    '<button data-read="fullscreen" aria-label="全屏" hidden></button>'+
    (this.demo||this.match?'':'<button data-read="community" aria-pressed="'+(prefs.get('lyrics:community')!=='off')+'" title="向 AMLL 公开曲库查询当前歌曲编号">优先社区逐字歌词<i></i></button>')+
    '<small>'+(this.demo?'示例 · ':'')+detail+' <a href="/amll/source.html" target="_blank" rel="noopener" aria-label="AMLL 源码与许可">源码与许可</a></small></div></div>'
   this.lines=lines
   this.trigger=$('.type-btn',root)
   this.lyricBox=$('.lyric-lines',root)
   this.cue=$('[data-read=cue]',root)
   this.resize.observe(this.lyricBox)
   this.screenChange()
   for(const ev of ['wheel','touchmove'])this.lyricBox.addEventListener(ev,()=>this.browse(),{passive:true})
   this.lyricBox.onscroll=()=>this.previewScroll()
   this.lyricBox.onkeydown=e=>this.browseKey(e)
   this.lyricBox.addEventListener('focusout',()=>queueMicrotask(()=>this.upgradeLyrics()))
   this.lyricOptions()
   this.mountView()
   this.position(this.ms)
   this.follow(false)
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
  this.content.innerHTML='<div class="comment-filter"><button data-read="hot">热门</button><button data-read="new">最新</button><small></small><button data-read="lyrics" aria-label="返回歌词" title="返回歌词">'+icon('close',18)+'</button></div>'+
   '<div class="comment-scroll" tabindex="0" aria-label="评论列表"><div class="comments"></div><div class="comment-end"></div></div>'
  for(const b of this.content.querySelectorAll('.comment-filter button:not([data-read=lyrics])'))b.setAttribute('aria-pressed',String(b.dataset.read===this.sort))
  this.commentPage(0)
 }
 async commentPage(offset){
  this.loadingComments=true
  const tail=$('.comment-end',this.content),items=$('.comments',this.content)
  const more=(label,next=offset)=>'<button data-read="more" data-offset="'+next+'">'+label+'</button>'
  tail.innerHTML='<small>正在读取评论…</small>'
  const signal=(this.commentRequest=new AbortController()).signal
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
