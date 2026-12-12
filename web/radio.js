import {$,esc} from './ui.js'
import {icon} from './icons.js'

// Use the same phrases the speaker understands. Examples only populate
// the existing text composer. Nothing here opens a mic or starts a queue.
const phrases=[
 ['signal','随便放点音乐','从熟歌开始，穿插几首推荐'],
 ['add','下一首播放成都','先听完这首，再放《成都》'],
 ['moon','播完这首就停','留着后面的歌，下次接着听']
]

export function radioPage(){
 return '<section class="station" aria-labelledby="station-title">'+
  '<div class="station-scene">'+
   '<div class="station-set" aria-hidden="true"><img src="/art/radio.svg" alt="" width="480" height="340"><i></i></div>'+
   '<div class="station-kicker">'+icon('signal',18)+'私人电台<span></span></div>'+
   '<h2 id="station-title">随便听听</h2>'+
   '<p class="station-caption"></p>'+
   '<div class="station-controls">'+
    '<button type="button" class="primary" data-radio-play></button>'+
    '<button type="button" data-radio-new hidden>'+icon('loop',16)+'换一批播放</button>'+
   '</div>'+
  '</div>'+
  '<div class="station-voice">'+
   '<header><h3>'+icon('speech',21)+'对小爱说</h3><small>点一句，填入文字点歌</small></header>'+
   phrases.map(([glyph,text,detail])=>'<button type="button" class="station-phrase" data-phrase="'+esc(text)+'" aria-label="填入文字点歌，'+esc(text)+'">'+
    '<i>'+icon(glyph,19)+'</i><b>“'+(glyph==='signal'?'小爱同学，':'')+esc(text)+'”</b>'+
    '<small>'+esc(detail)+'</small>'+icon('fill',16)+'</button>').join('')+
  '</div></section>'
}

// The global header and player dock own output selection and the queue.
// Only reveal the current song here, keeping focus intact across polls.
export function syncRadio(el,room,provider,waiting){
 const station=$('.station',el)
 if(!station)return
 const p=room.player,item=p.current,song=item.song
 const active=!!song.id&&!!provider&&p.mixProvider===provider
 const live=active&&p.playing&&!p.buffering
 const target=room.members?room.name+' · '+room.members.length+' 台':room.name
 const act=$('[data-radio-play]',station)
 const status=active?(p.ended?'重播这首':p.playing?'暂停播放':'继续播放'):'开始播放'
 const busy=waiting||p.busy
 const label=busy==='start'?'正在选歌…':status
 const action=active?(p.playing?'pause':'resume'):'start'
 if(act.textContent!==label){
  act.innerHTML=icon(action==='pause'?'pause':'play',16)+'<span>'+label+'</span>'
 }
 act.dataset.radioPlay=action
 act.disabled=!!busy
 act.setAttribute('aria-label',label+' · '+target)
 const replace=$('[data-radio-new]',station)
 replace.hidden=!active
 replace.disabled=!!busy||!active
 station.classList.toggle('on-air',live)
 const badge=$('.station-kicker span',station)
 const detail=active?(item.inserted?'临时点歌':item.reason):''
 const tag=detail?'· '+detail:''
 if(badge.textContent!==tag)badge.textContent=tag
 const caption=$('.station-caption',station)
 const line=active?[song.title,song.artist].filter(Boolean).join(' · '):'七分熟悉，三分新鲜。'
 if(caption.textContent!==line){caption.textContent=line;caption.title=line}
}
