import {voiceLabel,standalone,reconnectBluetooth} from './format.js'

// A voice listener watches Xiaoai conversations. Its status cannot tell us
// whether the speaker itself is reachable. Only receivers report offline.
export function deviceState(d,connected=true){
 if(!connected&&!d.local)return 'unknown'
 if(d.offline||d.online===false)return 'offline'
 if(d.player?.buffering)return 'buffering'
 return d.player?.playing?'playing':'idle'
}

// Only choose automatically on entry, identity changes or loss of a room.
// A late reconnect or another speaker starting must not retarget controls.
export function initialDevice(rooms,preferred,last){
 const online=rooms.filter(d=>deviceState(d)!=='offline')
 const matches=id=>d=>d.id===id||d.members?.includes(id)
 const playing=online.filter(d=>deviceState(d)==='playing')
 return online.find(matches(preferred))||playing.find(matches(last))||playing[0]||
  online.find(matches(last))||online[0]
}

const guestKey='zaiting:guest-devices'
export const browserOnly=s=>s.guest&&(!s.profile||s.profile.id==='home')
export function guestChoice(){
 try{
  const {hidden,default:id}=JSON.parse(localStorage.getItem(guestKey))
  return {hidden:Array.isArray(hidden)?hidden:[],default:id}
 }catch{return {}}
}
export function editGuest(action,id){
 const pref=guestChoice()
 if(action==='default'||action==='clear')pref.default=action==='default'?id:''
 else{
  pref.hidden=(pref.hidden||[]).filter(v=>v!==id)
  if(action==='hide')pref.hidden.push(id)
 }
 try{localStorage.setItem(guestKey,JSON.stringify(pref))}
 catch{throw new Error('偏好未保存，请允许浏览器使用本地存储')}
}

export function deviceHint(d,demo,connected=true){
 const state=deviceState(d,connected)
 if(state==='unknown')return '连接中断，正在重试'
 if(state==='playing'||state==='buffering'){
  const song=d.player.current?.song?.title
  const action=state==='playing'?'正在播放':'缓冲中'
  const total=d.members?.length
  const reporting=total&&d.levels?d.members.filter(id=>d.levels[id]!=null).length:total
  const count=total?(reporting===total?total:reporting+'/'+total)+' 台 · ':''
  return count+action+(song?' · '+song:'')
 }
 return voiceLabel(d,demo)
}

export function connectionHelp(d){
 if(standalone(d))return '请确认音箱与接收端在同一局域网。'
 if(d.bus==='bluetooth')return reconnectBluetooth(d)
 const host=d.computer||((d.output||d.kind)==='mac'?'Mac':'Windows')
 return '请确认「'+host+'」已唤醒、接收端正在运行，并检查'+(d.bus==='usb'?' USB ':'音响')+'连接。'
}

// Each target appears once. Selection survives a disconnect, while other
// offline favorites rejoin their section only after reconnecting.
export function deviceSections(rooms,selected,favorites,connected=true){
 const sections={current:[],active:[],favorites:[],other:[],offline:[]}
 for(const d of rooms){
  const state=deviceState(d,connected)
  if(d.id===selected)sections.current.push(d)
  else if(state==='offline')sections.offline.push(d)
  else if(state==='playing'||state==='buffering')sections.active.push(d)
  else if(!d.members&&favorites.has(d.id))sections.favorites.push(d)
  else sections.other.push(d)
 }
 return sections
}

// Preferences are private to this browser and this member. Never send a
// personal choice to /api/outputs, where edits affect the whole household.
export function deviceFavorites(user){
 const key='zaiting:favorite-devices:'+user
 function read(){
  try{
   const ids=JSON.parse(localStorage.getItem(key))
   if(Array.isArray(ids))return new Set(ids.filter(id=>typeof id==='string'))
  }catch{}
  return new Set()
 }
 function set(id,on){
  const ids=read()
  if(on)ids.add(id)
  else ids.delete(id)
  localStorage.setItem(key,JSON.stringify([...ids]))
 }
 return {key,read,set}
}
