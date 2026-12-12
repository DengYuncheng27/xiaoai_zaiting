import {$,app,brand,esc} from './ui.js'
import {primary,attribution} from './platforms.js'
import {modePicker,syncMode} from './modes.js'
import {searchBar} from './search.js'
import {icon,outputIcon} from './icons.js'
import {time,playbackText,voiceLabel,canSkip} from './format.js'

export const artwork=s=>'<img src="'+esc(s.cover||'/art/3.svg')+'" alt="" width="512" height="512" decoding="async" loading="lazy">'
export const spin='<span class="spin" aria-label="处理中"></span>'
const control=(kind,title,html,cls='')=>'<button type="button" class="'+cls+'" data-do="'+kind+'" aria-label="'+esc(title)+'" title="'+esc(title)+'">'+html+'</button>'

function record(song){
 return '<div class="record" aria-hidden="true"><span class="platter" aria-hidden="true"></span>'+
  '<div class="pressing"><div class="label">'+artwork(song)+'</div></div>'+
  '<i class="spindle"></i><i class="pivot"></i><i class="rest"></i>'+
  '<div class="arm" aria-hidden="true"><i class="arm-tube"></i><i class="bearing"></i><i class="headshell"><i></i></i></div></div>'
}

function transport(withSaves=false){
 const mode=modePicker(),volume=control('volume','调节音量',icon('volume'),'minor level-btn')
 const middle='<div class="middle">'+control('previous','上一首',icon('previous',30),'skip')+
  control('toggle','播放',icon('play',30),'go')+control('next','下一首',icon('next',30),'skip')+'</div>'
 const comments=control('comments','查看评论',icon('comment',21)+'<span>评论</span>','minor comments-btn')
 const queue=control('queue','播放队列',icon('queue',24)+'<small></small>','minor qbtn')
 return '<div class="transport">'+(withSaves?comments+mode+middle+queue+volume:mode+volume+middle+comments+queue)+'</div>'
}
export function shell(){
 app.innerHTML='<div class="page"><div class="atmosphere" aria-hidden="true"></div>'+
  '<header class="top">'+brand+'<button class="fold" data-do="library" aria-label="收起播放器，返回音乐库">'+icon('down',23)+'<span>音乐库</span></button><nav class="pages" aria-label="主导航">'+
  control('player','播放器',icon('disc',19)+'播放器')+control('library','音乐库',icon('lists',20)+'音乐库')+'</nav>'+searchBar()+
  '<div class="utilities"><button class="search" data-do="search" type="button" aria-label="搜索与点歌" aria-controls="keyword" aria-expanded="false">'+icon('search',20)+'</button>'+
  '<button class="room" data-do="devices" aria-haspopup="menu" aria-expanded="false"></button>'+
  control('settings','家庭设置',icon('settings',20),'account')+'</div></header>'+
  '<section id="hero" aria-label="播放器"></section>'+
  '<section id="library" aria-label="音乐库" hidden><div class="shelf"></div>'+
  '<button id="library-problem" data-do="diagnostics" hidden></button>'+
  '<footer id="dock"><button class="mini-now" data-do="player" aria-label="展开播放器"></button>'+transport()+'</footer></section></div>'
 $('.pages [data-do=player]').setAttribute('aria-current','page')
}
function stage(song,multiple){
 const has=!!song.id
 const source=multiple?attribution(song):''
 return '<div class="album">'+record(song)+
  (has?'<button class="album-art" aria-label="切换到唱片" title="切换到唱片">'+artwork(song)+icon('disc',18)+'</button>':'')+
  '<div class="info"><h1 title="'+esc(song.title)+'">'+esc(song.title||'今天听点什么？')+'</h1>'+
  (has?'<div class="by">'+
   '<span class="one-line" title="'+esc([song.artist,song.album].filter(Boolean).join(' · '))+'">'+esc(song.artist||'未知歌手')+'</span>'+
   (source?'<span class="source-label">'+esc(source)+'</span>':'')+'</div>':'<div class="by" id="empty-hint"></div>')+'</div></div>'+
  (has?'<button class="to-lyrics" aria-label="切换到歌词"><span>'+icon('lyrics',16)+'歌词</span></button>'+
   '<section id="read-content" aria-label="歌词和评论"><div id="lyrics"></div><div id="comments" hidden></div></section>':'')+
  '<footer class="deck" aria-label="播放控制">'+
  '<div id="problem" role="alert" hidden><span></span>'+control('diagnostics','查看播放诊断','查看过程'+icon('right',14),'issue-link')+'</div>'+
  '<div class="slider-row"><span id="status" role="status"></span><time id="elapsed">0:00</time>'+
  '<input type="range" id="progress" min="0" max="'+Math.max(0,(song.duration||0)-1)+'" step="1" aria-label="播放进度"><time>'+time(song.duration)+'</time></div>'+
  transport(has)+'</footer>'
}
export function move(ms){
 const input=$('#progress')
 if(!input)return
 input.value=Math.min(+input.max,ms)
 const fraction=input.max>0?Math.min(1,Math.max(0,ms/(Number(input.max)+1))):0
 input.style.setProperty('--progress',fraction*100+'%')
 // The pickup moves from the first groove to the runout with the playhead.
 $('#dock').style.setProperty('--position',fraction*100+'%')
 $('.record').style.setProperty('--needle',(8+14*fraction).toFixed(3)+'deg')
 input.setAttribute('aria-valuetext',time(ms))
 $('#elapsed').textContent=(input.dataset.approx==='yes'?'≈ ':'')+time(ms)
}
function setIfChanged(node,html){
 if(node._html!==html){node.innerHTML=html;node._html=html}
}
const btn=(id,root=app)=>$('[data-do="'+id+'"]',root)
function setLabel(el,label){el.title=label;el.setAttribute('aria-label',label)}
export function render(s,room,busy,online) {
 const p=room.player,song=p.current.song
 const hero=$('#hero')
 const connected=!!primary(s)
 const device=icon(outputIcon(room),17)+'<bdi class="one-line">'+esc(room.name)+'</bdi>'+icon('down',14)
 const button=$('.utilities .room')
 setIfChanged(button,device)
 button.dataset.output=room.id
 button.classList.toggle('ready',!!room.output?!room.offline:!room.local&&room.listening==='ready')
 setLabel(button,'切换播放设备 · '+room.name+' · '+voiceLabel(room,s.demo))
 setLabel($('.account'),'家庭设置 · '+s.user.name)
 const dock=$('#dock')
 dock.classList.toggle('idle',!song.id)
 dock.classList.toggle('running',!!p.playing&&!p.buffering)
 setIfChanged($('.mini-now',dock),song.id?
  '<span class="mini">'+artwork(song)+'</span><span class="song-info"><b class="one-line">'+esc(song.title)+'</b><small class="one-line">'+esc(song.artist)+'</small></span>':
  '<span class="empty-disc">'+icon('disc',23)+'</span><span class="song-info"><b>还没播放</b><small class="one-line">'+esc(room.name)+'</small></span>')
 const multiple=s.platforms?.filter(p=>p.linked).length>1||song.provider==='qq'
 const key=JSON.stringify([multiple,room.id,song.provider,song.id,song.duration,song.cover,song.title,song.artist,song.album])
 if(hero.dataset.key!==key){
  const replacing=!!hero.dataset.key
  const previous=document.activeElement
  const focus=hero.contains(previous)?previous:null
  hero.innerHTML=stage(song,multiple);hero.dataset.key=key
  if(focus){
   const control=focus.classList.contains('mode-picker')?$('.mode-picker',hero):
    focus.dataset.do?btn(focus.dataset.do):focus.id?document.getElementById(focus.id):null
   control?.focus({preventScroll:true})
  }
  hero.classList.toggle('replaced',replacing)
  hero.classList.toggle('idle',!song.id)
  $('.atmosphere').innerHTML=song.cover?artwork(song):''
 }
 $('h1',hero).dataset.long=(song.title||'').length>16?'yes':'no'
 const waiting=busy||p.busy
 const updating=['volume','mode','finish','remove','enqueue'].includes(waiting)
 const state=room.offline?'设备已离线':online?playbackText(p,updating?'':waiting):'连接中断'
 hero.classList.toggle('playing',!!p.playing&&!p.buffering&&(online||room.local))
 const status=$('#status')
 if(status.textContent!==state)status.textContent=state
 if(!song.id)$('#empty-hint').textContent=!connected?(s.user.admin?'先连接一个音乐平台。':'等待管理员连接音乐平台。'):room.local?'按下播放，在这台设备随便听听。':'按下播放，从熟悉的歌开始。'
 $('#progress').dataset.approx=p.estimated?'yes':'no'
 if(room.offline&&!song.id)$('#empty-hint').textContent='请确认电脑已登录，音响已接好。'
 $('#elapsed').title=p.estimated&&!room.output&&!room.members?'按音箱的取流时间估算，实际进度可能有几秒偏差':''
 $('#progress').disabled=!!room.offline||!song.id||!song.duration||!!waiting||(!online&&!room.local)
 const unavailable=!online||!!waiting||!!room.offline
 const toggle=p.playing?'暂停':!song.id?(connected?'随便听听':s.user.admin?'连接音乐平台':'查看家庭音乐服务'):p.ended?'重新播放':'播放'
 for(const controls of [hero,dock]){
  const knob=btn('volume',controls),vol=p.volume
  setIfChanged(knob,icon(vol===0?'mute':'volume',20))
  setLabel(knob,'调节音量'+(vol>=0?'，当前 '+vol:''))
  knob.disabled=!!waiting||(!online&&!room.local)||!!room.offline
  btn('comments',controls).disabled=!song.id
  syncMode($('.mode-picker',controls),p.mode,unavailable)
  btn('previous',controls).disabled=!p.hasPrevious||unavailable
  const next=btn('next',controls)
  next.disabled=!canSkip(p)||unavailable
  setLabel(next,!canSkip(p)?'队列后面没有歌了':'下一首')
  const play=btn('toggle',controls)
  play.disabled=!!waiting||(!online&&!(room.local&&p.playing))||!!room.offline&&!p.playing
  setLabel(play,toggle)
  setIfChanged(play,waiting&&!updating?spin:icon(p.playing?'pause':'play',30))
  const queue=btn('queue',controls)
  setLabel(queue,'播放队列'+(p.next?'，待播 '+p.next+' 首':''))
  $('small',queue).textContent=p.next>0?String(Math.min(p.next,99))+(p.next>99?'+':''):''
 }
 const issue=$('#problem')
 issue.hidden=!p.problem
 $('span',issue).textContent=p.problem||''
 const alert=$('#library-problem')
 alert.hidden=online&&!p.problem
 alert.textContent=online?(p.problem?p.problem+' · 查看过程':''):'连接中断，正在重试'
 alert.disabled=!online
}
