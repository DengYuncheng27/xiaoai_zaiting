import {scrubber,rangeEvents} from './seek.js'
import {choose,closeChoices} from './choices.js'
import {cycleMode,pickMode,setMode} from './modes.js'
import {api,$,app,esc,sheet,dismiss,toast} from './ui.js'
import {login,pairing} from './account.js'
import {shell,render,move} from './remote.js'
import {clock,canSkip,voiceLabel,standalone} from './format.js'
import {outputPanel,calibrate} from './outputs.js'
import {outputIcon} from './icons.js'
import {createLibrary} from './browse.js'
import {searchMusic,queue,syncLibrary} from './library.js'
import {voice,volume,settings} from './settings.js'

import {showReader,syncReader,readTime,closeReader} from './reading.js'
import {LocalPlayer} from './local.js'
import {diagnostics} from './diagnostics.js'
import {groupPanel,groupVolume,syncGroupVolume} from './group.js'

let local
const outputs=()=>state.group?[state.group,...state.rooms.filter(d=>!state.group.members.includes(d.id)),local]:[...state.rooms,local]
let state,room,selected='',waiting='',connected=true,stamp=0,flight=0
let scrubbing,library
const key=()=> 'zaiting:room:'+state.user.id
function accept(next){
 if(!next.user || next.pairOnly||next.user.id!==state.user.id){local.dispose();location.reload();return}
 if(next.music.linked_ms!==state.music.linked_ms||next.music.linked!==state.music.linked||next.music.expired!==state.music.expired){
  local.dispose();local=new LocalPlayer(next,paint);dismiss();closeReader()
 }
 state=next
 const last=room?.id
 const targets=outputs()
 room=targets.find(d=>d.id===selected)||targets[0]
 selected=room?.id||''
 if(last&&last!==selected)dismiss()
 connected=true;stamp=performance.now()
 paint()
}
function paint(){
 if(!room||!local||!$('#hero'))return
 const dragging=scrubbing()
 render({...state,rooms:outputs()},room,waiting,dragging,connected)
 syncReader(room,waiting,connected,dragging)
 syncLibrary(room,waiting,connected)
 syncGroupVolume()
 library.sync(room,state)
}
async function refresh(){
 const id=++flight
 try{
  const next=await api('state')
  if(id===flight)accept(next)
 }catch(e){
  if(id===flight){connected=false;paint()}
 }
}
async function send(a){
 if(waiting)return false
 if(!room){openSettings();return false}
 if(room.offline&&['start','resume','previous','next','volume'].includes(a.kind)){
  toast(room.name+(standalone(room)?' 已离线，请确认音箱与接收端在同一局域网':' 已离线，请确认电脑已登录、音响已接好'))
  await refresh();return false
 }
 if(!connected&&!(room.local&&['pause','stop','volume','seek'].includes(a.kind))){toast('正在重新连接家庭网络');await refresh();return false}
 waiting=a.kind;flight++;paint()
 const dest=room.id, output=room
 try{
  if(room.local){await output.act(a);return room===output}
  const next=await api('action',{room:dest,...a})
  accept(next)
  return room?.id===dest
 }catch(e){
  toast(e.message);await refresh()
  return false
 }finally{
  waiting='';paint()
 }
}
const outputActions={
 state:()=>state,
 async edit(body){
  const next=await api('outputs',body)
  flight++
  accept(next)
 },
 calibrate:id=>calibrate(outputActions,id)
}
const manageOutputs=()=>outputPanel(outputActions)
const openSettings=()=>settings(state,refresh,()=>handle('diagnostics'),manageOutputs)
function devices(button){
 const options=outputs().map(d=>({
  key:d.id,label:d.name,beta:!!d.members||standalone(d),glyph:d.player.playing&&!d.offline?'equalizer':outputIcon(d),
  hint:(d.player.playing&&!d.offline?'正在播放 · '+d.player.current.song.title:voiceLabel(d,state.demo))
 }))
 if(state.multiroom||state.group)options.push({key:'group',label:state.group?'管理全屋播放':'全屋播放',glyph:'whole',hint:'跨设备播放可能有延迟',action:true,beta:true})
 if(state.outputManagement)options.push({key:'outputs',label:'添加播放设备',glyph:'add',hint:state.discovered?'发现 '+state.discovered+' 台 · 管理与校准':'自动发现、手动添加与校准',action:true})
 choose(button,options,selected,id=>{
  if(waiting){toast('请等当前操作完成');return}
  if(id==='group'){groupPanel(state,room,changeGroup,outputActions.calibrate);return}
  if(id==='outputs'){manageOutputs();return}
  if(!outputs().some(d=>d.id===id)){toast('设备列表已变化，请重新选择');return}
  selected=id
  try{sessionStorage.setItem(key(),selected)}catch{}
  if(!room.local&&selected==='local')toast('音乐会在此浏览器播放')
  accept(state);refresh()
 },{title:'选择播放设备'})
}
async function changeGroup(edit){
 if(waiting)throw new Error('请等当前操作完成')
 waiting='group';flight++;paint()
 try{
  const next=await api('group',edit)
  selected=next.group?.id||state.group?.members[0]||''
  try{sessionStorage.setItem(key(),selected)}catch{}
  dismiss();accept(next)
  const only=next.group?.members.length===1&&next.rooms.find(d=>d.id===next.group.members[0])
  toast(only?'全屋播放 · '+only.name:next.group?'全屋播放 · '+next.group.members.length+' 台音箱':'已结束全屋播放')
 }finally{waiting='';paint()}
}
async function handle(kind,button){
 if(kind==='devices'){devices(button);return}
 if(kind==='player'){library.close();return}
 if(kind==='library'){library.open();return}
 if(kind==='diagnostics'){diagnostics(outputs(),room,state.demo);return}
 if(kind==='settings'||!room){openSettings();return}
 const p=room.player
 const linked=state.music.linked&&!state.music.expired
 if(kind==='lyrics'||kind==='comments'){showReader(kind,room,send,state.demo);paint();return}
 if(kind==='voice'){voice(state,room,send,refresh);return}
 if(kind==='volume'){
  if(room.fixedVolume){toast('请使用这台 DLNA 设备的音量键');return}
  if(room.members)groupVolume(state,room,send,()=>room)
  else volume(room,send)
  return
 }
 if(kind==='queue'){queue(room,send);return}
 if(kind==='search'){
  if(!linked){openSettings();return}
  searchMusic(room,send,state.demo,()=>handle('voice'),()=>{closeReader();library.close()})
  return
 }
 if(kind==='toggle'&&!p.current.song.id){
  if(!linked){openSettings();return}
  await send({kind:'start',source:'daily'})
  return
 }
 if(kind==='toggle')kind=p.playing?'pause':'resume'
 if(kind==='next'&&!canSkip(p))return
 await send({kind,revision:p.revision})
}

function events(){
 const selectMode=e=>{
  const b=e.target.closest('.mode-picker')
  if(!b||!room)return
  e.preventDefault()
  const revision=room.player.revision
  pickMode(b,query=>setMode(send,revision,query))
 }
 app.addEventListener('contextmenu',selectMode)
 app.addEventListener('keydown',e=>{
  if(!e.repeat&&(e.key==='ArrowDown'||e.key==='ArrowUp'))selectMode(e)
 })
 app.addEventListener('click',e=>{
  const b=e.target.closest('button')
  if(!b||b.disabled)return
  if(b.matches('.mode-picker')){
   if(b.getAttribute('aria-expanded')==='true')closeChoices(true)
   else cycleMode(b,send,room.player.revision)
  }else if(b.dataset.do)handle(b.dataset.do,b).catch(e=>toast(e.message))
 })
 document.addEventListener('error',e=>{
  if(e.target.closest?.('.reader-avatar')){e.target.remove();return}
  if(e.target.tagName==='IMG'&&!e.target.src.endsWith('/art/3.svg'))e.target.src='/art/3.svg'
 },true)
 document.addEventListener('keydown',e=>{
  if(e.defaultPrevented||e.repeat||e.metaKey||e.ctrlKey||e.altKey||sheet.open||e.target.closest('input,select,textarea,[contenteditable]'))return
  if(e.key==='/'){e.preventDefault();handle('search')}
  if(e.code==='Space'&&!e.target.closest('button')){e.preventDefault();handle('toggle')}
 })
 scrubbing=scrubber(app,()=>room,ms=>{move(ms);readTime(ms)},send,paint)
 rangeEvents(sheet,'#quick-level',{
  preview(input){
   input.style.setProperty('--progress',input.value+'%')
   $('output',input.parentElement).textContent=input.value+'%'
  },
  async commit(input){
   if(!input.isConnected||input.dataset.output!==room.id)return
   input.disabled=true
   try{await send({kind:'volume',value:+input.value})}
   finally{input.disabled=false;reset(input)}
  },
  cancel:reset
 })
 function reset(input){
  if(!input.isConnected||input.dataset.output!==room.id)return
  input.value=room.player.volume
  input.style.setProperty('--progress',input.value+'%')
  $('output',input.parentElement).textContent=input.value+'%'
 }
 document.addEventListener('visibilitychange',()=>{if(!document.hidden&&!waiting)refresh()})
}
async function init(){
 state=await api('state')
 if(!state.user)return login(state.setup)
 if(state.pairOnly)return pairing(state)
 local=new LocalPlayer(state,paint)
 try{selected=sessionStorage.getItem(key())||localStorage.getItem(key())||''}catch{}
 window.addEventListener('zaiting:logout',()=>local.dispose())
 shell()
 library=createLibrary(send)
 events()
 accept(state)
 setInterval(()=>{
  const p=room?.player
  if(p?.playing&&!scrubbing()&&!waiting&&(connected||room.local)&&!document.hidden){
   const ms=clock(p,room.local?0:performance.now()-stamp)
   move(ms);readTime(ms)
  }
 },350)
 async function poll(){
  if(!document.hidden&&!waiting)await refresh()
  setTimeout(poll,room?.player.playing||room?.player.busy?1750:3500)
 }
 setTimeout(poll,2200)
}
init().catch(err=>{
 app.innerHTML='<div class="loading">'+esc(err.message)+'<button class="soft">重新连接</button></div>'
 app.querySelector('button').onclick=()=>location.reload()
})
