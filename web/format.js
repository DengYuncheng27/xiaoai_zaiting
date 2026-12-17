export function time(ms){
 const t=Math.max(0,Math.floor((Number(ms)||0)/1000))
 return Math.floor(t/60)+':'+String(t%60).padStart(2,'0')
}
export function clock(p,elapsed=0){
 const t=p.position+(p.playing?elapsed:0)
 const d=p.current.song.duration
 return d?Math.min(t,d):t
}
export const standalone=d=>['airplay','dlna'].includes(d?.output||d?.kind)
function outputHost(d){
 return (!standalone(d)&&d.computer)||({mac:'Mac',windows:'Windows',airplay:'AirPlay',dlna:'DLNA'})[d.output||d.kind]
}
export const reconnectBluetooth=d=>'请在「'+outputHost(d)+'」上重新连接蓝牙音箱，并确认在听接收端正在运行。'
export function outputLabel(d){
 const kind=d.output||d.kind
 const host=outputHost(d)
 const label={usb:'USB 音响',builtin:'内置扬声器',hdmi:'HDMI',headphones:'耳机',bluetooth:'蓝牙',audio:'音频输出',airplay:'单独播放',dlna:'单独播放'}
 if(d.offline||d.online===false){
  const bus=d.bus==='bluetooth'?'蓝牙':d.bus==='usb'?'USB ':''
  return host+' · '+bus+'已离线'
 }
 return host+' · '+(label[d.bus||kind]||(kind==='mac'?'内置扬声器':'有线音响'))
}
export function voiceLabel(room,demo){
 if(room?.members)return room.members.length+' 台音箱 · '+(demo?'静音体验':room.members.some(id=>id.startsWith('out-'))?'同步播放':'妙播')
 if(demo)return '静音体验'
 if(!room)return '连接音箱'
 if(room.local)return '跟随浏览器音频输出'
 if(room.output)return outputLabel(room)
 if(!room.voice)return '小爱未接入'
 return {offline:'小爱连接中断',ready:'小爱已接入',account:'需连接音乐平台'}[room.listening]||'正在连接小爱'
}
export function canSkip(p){
 return p.next>0||!!p.dailyAfter||!!p.cycles
}
export function playbackText(p,pending){
 if(pending==='seek')return '正在跳转'
 if(pending&&pending!=='volume')return '处理中'
 if(p.buffering)return '缓冲中'
 if(p.ended)return '播放结束'
 return p.finish?'播完这首就停':''
}
export const sources=[['mix','随便听听'],['daily','每日推荐'],['liked','我喜欢的音乐'],['lists','我的歌单'],['recent','最近播放']]
