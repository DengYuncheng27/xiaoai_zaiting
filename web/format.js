export function time(ms){
 const t=Math.max(0,Math.floor((Number(ms)||0)/1000))
 return Math.floor(t/60)+':'+String(t%60).padStart(2,'0')
}
export function clock(p,elapsed=0){
 const t=p.position+(p.playing?elapsed:0)
 const d=p.current.song.duration
 return d?Math.min(t,d):t
}
export function voiceLabel(room,demo){
 if(demo)return '静音体验'
 if(!room)return '连接音箱'
 if(room.local)return '文字点歌'
 if(!room.voice)return '小爱未接入'
 return {offline:'小爱连接中断',ready:'小爱已接入',account:'需连接网易云'}[room.listening]||'正在连接小爱'
}
export function canSkip(p){
 return p.next>0||!!p.dailyAfter||!!p.cycles
}
export function playbackText(p,pending){
 if(pending==='seek')return '正在跳转'
 if(pending&&pending!=='volume')return '处理中'
 if(p.buffering)return '缓冲中'
 if(p.playing)return '正在播放'
 if(p.ended)return '播放结束'
 return p.current.song.id?'已暂停':'等待点歌'
}
export const sources=[['daily','每日推荐'],['liked','我喜欢的音乐'],['lists','我的歌单'],['recent','最近播放']]
