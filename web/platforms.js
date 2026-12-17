// The household preference controls new voice requests. A library tab only
// changes what this browser browses, never the source of a queued track.
import {esc} from './ui.js'

export const linked=p=>!!p?.linked&&!p.expired
export const platforms=s=>s.platforms||[{id:'netease',label:'网易云音乐',...s.music}]
export const available=s=>platforms(s).filter(linked)
export const primary=s=>available(s).find(p=>p.id===s.defaultProvider)||available(s)[0]
export const accountKey=s=>JSON.stringify([s.user.id,s.profile?.id,s.preferred,...platforms(s).map(p=>[p.id,p.linked_ms,p.linked,p.expired])])
export const homeProfile=s=>!s.profile||s.profile.id==='home'
export const canLink=s=>!homeProfile(s)||s.user.admin
export const readOnly=s=>s.guest&&homeProfile(s)
export const channel=p=>p.id==='netease'?'music':p.id
export const endpoint=(type,action)=>type==='mi'?'mi/'+action:'music/'+action+(type==='music'?'':'?provider='+encodeURIComponent(type))

export function platformTabs(list,selected,attr,label){
 if(list.length<2)return ''
 const buttons=list.map(p=>'<button type="button" data-'+attr+'="'+esc(p.id)+'" aria-pressed="'+(selected===p.id)+'">'+
  '<i class="platform-dot '+esc(p.id)+'" aria-hidden="true"></i>'+esc(p.label)+'</button>').join('')
 return '<div class="platform-tabs" role="group" aria-label="'+esc(label)+'">'+buttons+'</div>'
}
export function currentChanged(before,next,song){
 const id=song?.provider||'netease'
 const was=platforms(before).find(p=>p.id===id)
 const now=platforms(next).find(p=>p.id===id)
 return linked(was)&&(!linked(now)||was.linked_ms!==now.linked_ms)
}
export function attribution(song){
 return song?.provider==='qq'?'QQ 音乐':song?.provider==='netease'?'网易云音乐':''
}
