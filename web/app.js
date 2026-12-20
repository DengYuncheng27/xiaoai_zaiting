import {primary,canLink} from './platforms.js'
import {scrubber} from './seek.js'
import {closeChoices} from './choices.js'
import {deviceMenu,syncDeviceMenu} from './device-menu.js'
import {connectionHelp,deviceFavorites,initialDevice,browserOnly,guestChoice,editGuest} from './devices.js'
import {cycleMode,pickMode,setMode} from './modes.js'
import {api,$,app,esc,sheet,dismiss,toast,rememberProfile,selectedProfile} from './ui.js'
import {profilePicker,profileMusic} from './profiles.js'
import {login,pairing} from './account.js'
import {shell,render,move} from './remote.js'
import {clock,canSkip} from './format.js'
import {outputPanel,deviceOptions,calibrate,syncOutputPanel} from './outputs.js'
import {createLibrary} from './browse.js'
import {mobilePlayer} from './mobile.js'
import {queue,syncQueue} from './library.js'
import {settings} from './settings.js'
import {createVolume} from './volume.js'
import {syncSaves} from './saves.js'

import {SongPanel} from './reading.js'
import {LocalPlayer} from './local.js'
import {diagnostics} from './diagnostics.js'
import {groupPanel,groupVolume,syncGroupVolume} from './group.js'

let local,favorites
function outputs(){
 const {group,rooms,deviceChoice}=state
 const visible=rooms.filter(d=>!group?.members.includes(d.id)&&!deviceChoice.hidden?.includes(d.id))
 return group?[group,...visible,local]:[...visible,local]
}
let state,room,selected='',waiting='',connected=true,stamp=0,flight=0
let scrubbing,library,volume,panel
const key=()=> 'zaiting:room:'+state.user.id+(state.profile&&state.profile.id!=='home'?':'+state.profile.id:'')
function lastDevice(){
 try{return sessionStorage.getItem(key())||localStorage.getItem(key())}catch{}
}
function rememberDevice(){
 try{sessionStorage.setItem(key(),selected);localStorage.setItem(key(),selected)}catch{}
}
function accept(next){
 if(!next.user || next.pairOnly||next.user.id!==state.user.id){local.dispose();location.reload();return}
 if(next.profile&&next.profile.id!==selectedProfile())return
 local.sync(next)
 if(!stamp||next!==state)stamp=performance.now()
 if(!next.group&&state.group?.origin&&selected===state.group.id){
  selected=state.group.origin
  rememberDevice()
 }
 if(next.profile?.id!==state.profile?.id)selected=''
 state=next
 state.deviceChoice=browserOnly(state)?guestChoice():state.deviceChoice||{}
 const last=room?.id
 const targets=outputs()
 room=targets.find(d=>d.id===selected)||initialDevice(targets,state.deviceChoice.default,lastDevice())
 selected=room?.id||''
 if(last&&last!==selected&&!$('form[data-login]',sheet))dismiss()
 connected=true
 paint()
}
function position(ms){
 move(ms)
 panel.position(ms)
}
function playhead(p){
 return clock(p,room.local||p.buffering||!connected?0:performance.now()-stamp)
}
// Use the same clock for lyrics and transport. Sample only the visible
// sentence at 30 Hz. Do not repaint the whole deck or poll the speaker faster.
let frame=0,lastWord=-Infinity,lastDeck=-Infinity
function tick(now){
 frame=0
 if(document.hidden||(waiting&&waiting!=='volume')||(!connected&&!room.local))return
 const reading=panel.lines?.[0]?.at!=null&&!panel.root.hidden&&!panel.el.hidden&&!sheet.open
 if(now-lastDeck>=300||reading&&now-lastWord>=32){
  const p=room.player
  if(!p.playing||p.buffering)return
  if(!scrubbing()){
   const ms=playhead(p)
   if(now-lastDeck>=300){move(ms);lastDeck=now}
   panel.position(ms)
  }
  lastWord=now
 }
 frame=requestAnimationFrame(tick)
}
function paint(){
 if(!room||!local||!$('#hero'))return
 const dragging=scrubbing()
 const busy=waiting==='volume'?'':waiting
 render({...state,rooms:outputs()},room,busy,connected)
 panel.update(room,state.demo)
 const p=room.player
 if(!dragging)position(playhead(p))
 if(!frame&&p.playing&&!p.buffering&&!busy&&!document.hidden)frame=requestAnimationFrame(tick)
 syncQueue(room,busy,connected)
 syncGroupVolume()
 syncDeviceMenu()
 syncOutputPanel()
 library.sync(room,state,busy)
 volume.sync()
 syncSaves(room.player.current.song,state,connected,library)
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
let switching=false
async function selectProfile(id,created=false){
 if(switching||waiting||local.busy)throw new Error('请等当前操作完成')
 switching=true
 const source=$('.inside',sheet)
 try{
  const next=await api('state',undefined,undefined,id)
  if(!source?.isConnected)return
  if(next.profile?.id!==id)throw new Error('身份已变化，请重新选择')
  const changed=id!==state.profile.id
  flight++
  dismiss()
  rememberProfile(id)
  accept(next)
  if(created)openMusic()
  else toast(changed?'已切换到「'+next.profile.name+'」':'已更新身份')
 }finally{switching=false}
}
const openProfiles=()=>profilePicker(state,selectProfile,refresh)
const openMusic=()=>profileMusic(state,refresh)
const connectMusic=()=>state.profile?(canLink(state)?openMusic():openProfiles()):openSettings()
async function send(a){
 if(waiting==='volume'&&volume.idle()){
  const id=room.id
  await volume.idle()
  if(room?.id!==id)return false
 }
 if(waiting)return false
 if(!room){openSettings();return false}
 if(room.offline&&['start','resume','previous','next','volume'].includes(a.kind)){
  toast(room.name+' 已离线，'+connectionHelp(room))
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
 refresh,
 state:()=>state,
 local:()=>local,
 selected:()=>selected,
 connected:()=>connected,
 favorites:()=>favorites,
 async devices(action,ids,name){
  if(browserOnly(state)){
   editGuest(action,ids[0])
   accept(state)
   return
  }
  const next=await api('devices',{action,ids,name})
  flight++
  accept(next)
 },
 async edit(body){
  const next=await api('outputs',body)
  flight++
  accept(next)
 },
 calibrate:id=>calibrate(outputActions,id)
}
const manageOutputs=()=>outputPanel(outputActions)
const openSettings=()=>settings(state,refresh,()=>handle('diagnostics'),manageOutputs,openProfiles)
function devices(button){
 deviceMenu(button,()=>({rooms:outputs(),state,selected,connected,favorites}),(id,more)=>{
  if(waiting){toast('请等当前操作完成');return}
  if(id==='group'){groupPanel(state,room,changeGroup,outputActions.calibrate);return}
  if(id==='outputs'){manageOutputs();return}
  const next=outputs().find(d=>d.id===id)
  if(!next){toast('设备列表已变化，请重新选择');return}
  if(more){deviceOptions(outputActions,next);return}
  if(next.offline){toast(connectionHelp(next));return}
  selected=id
  rememberDevice()
  if(!room.local&&selected==='local')toast('音乐会在此浏览器播放')
  accept(state);refresh()
 })
}
async function changeGroup(edit){
 if(waiting)throw new Error('请等当前操作完成')
 waiting='group';flight++;paint()
 try{
  const next=await api('group',edit)
  selected=next.group?.id||state.group?.origin||''
  rememberDevice()
  dismiss();accept(next)
  const only=next.group?.members.length===1&&next.rooms.find(d=>d.id===next.group.members[0])
  toast(only?'全屋播放 · '+only.name:next.group?'全屋播放 · '+next.group.members.length+' 台音箱':'已结束全屋播放')
 }finally{waiting='';paint()}
}
async function handle(kind,button,keyboard=false){
 if(kind==='profiles'){openProfiles();return}
 if(kind==='connect'){connectMusic();return}
 if(kind==='devices'){devices(button);return}
 if(kind==='player'){library.player(button);return}
 if(kind==='library'){library.open();return}
 if(kind==='diagnostics'){diagnostics(outputs(),room,state.demo);return}
 if(kind==='voice-trace'){
  const rooms=outputs(),source=rooms.find(d=>d.id===button.dataset.target)
  if(!source){toast('播放设备已变化，请重新选择');return}
  diagnostics(rooms,source,state.demo,{id:+button.dataset.run,when:+button.dataset.when})
  return
 }
 if(kind==='settings'||!room){openSettings();return}
 const p=room.player
 const linked=!!primary(state)
 if(kind==='comments'){
  const fromLibrary=!!button.closest('#dock')
  if(fromLibrary)library.player(button)
  panel.toggleComments(fromLibrary)
  return
 }
 if(kind==='volume'){
  if(room.fixedVolume){toast('请使用这台 DLNA 设备的音量键');return}
  if(room.members)groupVolume(state,room,volume,()=>room)
  else volume.open(button,keyboard)
  return
 }
 if(kind==='queue'){queue(room,send,state.profiles);return}
 if(kind==='search'){panel.closeTools();library.search();return}
 if(kind==='toggle'&&!p.current.song.id){
  if(!linked){connectMusic();return}
  await send({kind:'start',source:'mix'})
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
  }else if(b.dataset.do)handle(b.dataset.do,b,e.detail===0).catch(e=>toast(e.message))
 })
 document.addEventListener('error',e=>{
  if(e.target.closest?.('.reader-avatar')){e.target.remove();return}
  if(e.target.tagName==='IMG'&&!e.target.src.endsWith('/art/3.svg'))e.target.src='/art/3.svg'
 },true)
 document.addEventListener('keydown',e=>{
  if(e.defaultPrevented||e.isComposing||e.repeat||e.metaKey||e.ctrlKey||e.altKey||sheet.open||e.target.closest('input,select,textarea,[contenteditable]'))return
  if(e.key==='/'){e.preventDefault();handle('search')}
  if(e.code==='Space'&&!e.target.closest('button')){e.preventDefault();handle('toggle')}
 })
 scrubbing=scrubber(app,()=>room,position,send,paint)
 volume=createVolume(()=>room,send)
 sheet.addEventListener('close',paint)
 document.addEventListener('visibilitychange',()=>{if(!document.hidden&&!waiting)refresh()})
}
async function init(){
 state=await api('state')
 if(!state.user)return login(state.setup)
 if(state.pairOnly)return pairing(state)
 favorites=deviceFavorites(state.user.id)
 if(state.profile)rememberProfile(state.profile.id)
 local=new LocalPlayer(state,paint)
 window.addEventListener('zaiting:logout',()=>local.dispose())
 shell()
 panel=new SongPanel(send)
 library=createLibrary(send)
 mobilePlayer(library,()=>room)
 events()
 accept(state)
 // A direct link is a view only, with the same Back behaviour as the tab.
 if(location.hash==='#radio'&&room&&primary(state)){
  history.replaceState(history.state,'',location.pathname+location.search)
  library.open('mix')
 }else library.start()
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
