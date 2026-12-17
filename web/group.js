import {$,api,esc,panel,sheet,toast} from './ui.js'
import {icon,outputIcon} from './icons.js'
import {voiceLabel,standalone} from './format.js'
import {drawLevel} from './volume.js'
import {rangeEvents} from './seek.js'

export function groupPanel(state,room,change,calibrate){
 const group=state.group
 const rooms=state.rooms.filter(d=>!standalone(d))
 const adjust=state.outputManagement&&rooms.some(d=>d.output)
 const abort=new AbortController()
 panel(group?'管理全屋播放':'全屋播放','<form id="group-form">'+
  '<div class="sync-note"><em class="beta">Beta</em><span>跨设备播放可能有延迟，蓝牙音箱尤其明显。</span>'+
  (adjust?'<button type="button" class="text" data-calibrate>延迟校准</button>':'')+'</div>'+
  '<p class="group-note">'+(group?'取消勾选即可移除音箱。只留一台也能接着听。':(state.demo?'静音体验 · 选择要播放的模拟音箱。':'选择要播放的音箱，最多 8 台。'))+'</p>'+
  '<div id="group-list" aria-live="polite"></div>'+(rooms.length<state.rooms.length?'<small>AirPlay 和 DLNA 目前仅支持单独播放。</small>':'')+
  '<div class="group-seed" hidden></div><p class="group-empty" role="status" hidden></p><p class="warn" role="alert"></p>'+
  '<div class="group-buttons">'+(group?'<button type="button" class="soft" data-end>结束全屋播放</button>':'')+
  '<button type="submit" class="primary" disabled>一起播放</button></div></form>',()=>abort.abort())
 const form=$('#group-form',sheet),list=$('#group-list',form),seed=$('.group-seed',form)
 if(adjust)$('[data-calibrate]',form).onclick=()=>calibrate(room.output&&!standalone(room)?room.id:'')
 const submit=$('.primary',form),end=$('[data-end]',form),warning=$('.warn',form),empty=$('.group-empty',form)
 let ready=[],pending=false,scanning=false
 const chosen=()=>[...form.querySelectorAll('input:checked')].map(b=>b.value)
 function edit(){
  const members=chosen()
  const options=state.rooms.filter(d=>members.includes(d.id))
  const source=group||options.find(d=>d.id===room.id&&d.player.current.song.id)||options.find(d=>d.player.playing)||options.find(d=>d.player.current.song.id)||options[0]
  return {source,members,play:!!(source?.player.current.song.id&&(!group||group.player.playing))}
 }
 function sync(){
  const {source,members,play}=edit()
  const unchanged=group&&members.length===group.members.length&&members.every(id=>group.members.includes(id))
  submit.disabled=pending||scanning||!members.length||!!unchanged
  submit.textContent=group?'确认更改':play?(members.length===1?'开始播放':'一起播放'):'创建组合'
  if(end)end.disabled=pending
  const rescan=$('.group-retry button',list)
  if(rescan)rescan.disabled=pending
  for(const b of form.querySelectorAll('input')){
   const joined=group?.members.includes(b.value)
   b.disabled=pending||(!ready.includes(b.value)&&!joined)||(!b.checked&&members.length>=8)
   const hint=$('small',b.closest('label'))
   hint.textContent=joined&&!b.checked?'将退出':group&&!joined&&b.checked?'将加入':hint.dataset.hint
  }
  empty.hidden=scanning||!!members.length||!list.querySelector('input:enabled')
  empty.textContent=group?'请至少保留一台，或选择「结束全屋播放」。':'请选择至少一台音箱。'
  const song=source?.player.current.song
  seed.hidden=!!group||!song?.id||!members.length
  if(!seed.hidden){
   seed.innerHTML=icon('queue',19)+'<span class="one-line">'+
    '接着播放 '+esc(source.name)+' 的《'+esc(song.title)+'》</span>'
  }
 }
 async function scan(){
  const previous=list.querySelector('input')?chosen():null
  scanning=true
  list.innerHTML='<div class="group-wait"><span class="spin"></span>正在查找音箱…</div>'
  sync()
  try{
   // If all rooms are already members, removing one needs no discovery.
   const allJoined=group&&rooms.every(d=>group.members.includes(d.id))
   let scanError=''
   if(allJoined)ready=group.members
   else try{ready=(await api('group',undefined,abort.signal)).devices}
   catch(e){if(abort.signal.aborted)return;ready=group?.members||[];scanError=e.message}
   if(abort.signal.aborted)return
   let initial=previous??group?.members??[room.id]
   initial=initial.filter(id=>ready.includes(id)||group?.members.includes(id)).slice(0,8)
   list.innerHTML=rooms.map(d=>{
    const found=ready.includes(d.id)
    const joined=group?.members.includes(d.id)
    const lost=joined&&group.player.playing&&group.levels?.[d.id]==null
    const unavailable=d.output?voiceLabel({...d,offline:true}):'暂未发现'
    const hint=lost?'连接中断':!found?unavailable:joined?(group.player.playing?'正在播放':'已加入'):d.player.playing?'正在播放 · '+d.player.current.song.title:d.output?voiceLabel({...d,offline:false}):state.demo?'模拟音箱':'妙播可用'
    return '<label class="group-speaker"><input type="checkbox" value="'+esc(d.id)+'" aria-label="'+esc(d.name)+'" '+(initial.includes(d.id)?'checked':'')+'>'+
     icon(outputIcon(d),24)+'<span><b class="one-line">'+esc(d.name)+'</b><small class="one-line" data-hint="'+esc(hint)+'"></small></span><i>'+icon('check',15)+'</i></label>'
   }).join('')
   if(scanError)retry(scanError)
   else if(!ready.length)retry('暂未发现在线音箱')
   else if(ready.length<rooms.length)retry('还有音箱没找到')
  }finally{scanning=false;if(!abort.signal.aborted)sync()}
 }
 function retry(message){
  list.insertAdjacentHTML('beforeend','<div class="group-retry"><span>'+esc(message)+'</span><button type="button" class="text">重试</button></div>')
  $('.group-retry button',list).onclick=scan
 }
 async function apply(body){
  pending=true;warning.textContent='';sync()
  submit.textContent=body.members.length?(group?'正在更新…':'正在连接…'):'正在结束…'
  try{await change(body)}
  catch(e){if(form.isConnected)warning.textContent=e.message;else toast(e.message)}
  finally{pending=false;if(form.isConnected)sync()}
 }
 form.onchange=()=>{warning.textContent='';sync()}
 form.onsubmit=e=>{
  e.preventDefault()
  if(submit.disabled||pending)return
  const {members,source,play}=edit()
  const origin=!group&&members.includes(room.id)?room.id:undefined
  apply({members,play,group:group?.id||'',origin,source:source.id,revision:source.player.revision})
 }
 if(end)end.onclick=()=>apply({group:group.id,members:[]})
 scan()
}

let refreshLevels
export function syncGroupVolume(){refreshLevels?.()}

export function groupVolume(state,group,volume,current){
 if(!group.player.playing&&!state.demo){
  panel('全屋音量','<p>开始播放后可以调节音量。</p>')
  return
 }
 const items=state.rooms.filter(d=>group.members.includes(d.id))
 const solo=items.length===1
 if(!solo)items.unshift({name:'全部音箱',id:''})
 const cleanup=new AbortController()
 panel('全屋音量','<div class="group-levels">'+items.map(({name,id},i)=>
  '<div><label for="gvol-'+i+'">'+icon(id?outputIcon(items[i]):'whole',18)+'<bdi class="one-line">'+esc(name)+'</bdi></label>'+
  '<div class="vol"><input type="range" id="gvol-'+i+'" min="0" max="100" data-member="'+esc(id)+'"><output for="gvol-'+i+'"></output></div></div>').join('')+'</div><small class="level-note"></small>',()=>{
   cleanup.abort()
   refreshLevels=null
  })
 const root=$('.group-levels',sheet)
 const inputs=[...root.querySelectorAll('input')]
 let editing=false
 function sync(draft){
  const g=current()
  if(!root.isConnected||g?.id!==group.id||(editing&&!draft))return
  const paused=!g.player.playing&&!state.demo
  const levels={...g.levels}
  const missing=g.members.some(id=>levels[id]==null||levels[id]<0)
  const note=$('.level-note',sheet)
  note.hidden=solo&&!paused&&!missing
  const message=paused?'恢复播放后可以调节音量。':missing?(solo?'音箱暂时断开。':'有音箱暂时断开，可以单独调节在线音箱。'):'调节全部音箱时，每台会设为相同音量。'
  if(note.textContent!==message)note.textContent=message
  // Overlay newer edits on each acknowledgement, including a drag in progress.
  for(const {source,value} of draft?[...volume.pending,draft]:volume.pending){
   for(const id of g.members){
    if((!source||source===id)&&levels[id]!=null&&levels[id]>=0)levels[id]=value
   }
  }
  const mean=missing?null:Math.round(g.members.reduce((sum,id)=>sum+levels[id],0)/g.members.length)
  for(const input of inputs){
   const id=input.dataset.member,v=id?levels[id]:mean
   input.disabled=paused||v==null||v<0
   drawLevel(input,input.disabled?null:v)
  }
 }
 refreshLevels=sync
 sync()
 const action=input=>({kind:'volume',source:input.dataset.member,value:+input.value})
 rangeEvents(root,'input[type=range]',{
  signal:cleanup.signal,
  begin(){editing=true},
  preview(input){sync(action(input))},
  cancel(){editing=false;sync()},
  async commit(input){
   editing=false
   if(!root.isConnected||current()?.id!==group.id)return
   await volume.adjust(action(input))
   sync()
  }
 })
}
