import {time} from './format.js'

// A touch on WebKit can emit input and pointerup without change. Use the
// final value once per gesture, whether change arrives early, late or never.
// Keyboard and assistive controls can still use native change directly.
export function rangeEvents(root,selector,{begin,preview,commit,cancel,signal}){
 const valid=el=>el.matches?.(selector)&&!el.disabled
 let pointer
 const settled=new WeakSet()
 root.addEventListener('pointerdown',e=>{
  if(!valid(e.target)||e.button!==0||!e.isPrimary)return
  if(pointer)end(pointer,!pointer.released)
  settled.delete(e.target)
  pointer={input:e.target,id:e.pointerId,changed:false}
  begin?.(e.target)
 })
 root.addEventListener('input',e=>{
  if(!valid(e.target))return
  settled.delete(e.target)
  if(pointer?.input===e.target)pointer.changed=true
  preview(e.target)
 })
 root.addEventListener('change',e=>{
  if(!valid(e.target)||settled.has(e.target))return
  if(pointer?.input===e.target){pointer.changed=true;return}
  commit(e.target)
 })
 const end=(p,abort)=>{
  if(p!==pointer||signal?.aborted)return
  pointer=null
  const input=p.input
  settled.add(input)
  if(abort||!p.changed||!input.isConnected||!valid(input))cancel(input)
  else commit(input)
 }
 window.addEventListener('pointerup',e=>{
  const p=pointer
  if(!p||p.id!==e.pointerId)return
  // Finish before the next input can overwrite this gesture. WebKit taps
  // can deliver their first input only after pointerup.
  p.released=true
  if(p.changed)end(p,false)
  else setTimeout(()=>end(p,false),0)
 },{signal})
 window.addEventListener('pointercancel',e=>{
  if(pointer?.id===e.pointerId)end(pointer,true)
 },{signal})
 window.addEventListener('blur',()=>{if(pointer)end(pointer,true)},{signal})
}

// A request belongs to the track and output at the start of the gesture.
// Polls may replace the room object or the player while the finger is down.
export function scrubber(root,getRoom,preview,send,paint){
 const hint=document.createElement('output')
 hint.className='seek-preview'
 hint.hidden=true
 hint.setAttribute('aria-hidden','true')
 document.body.append(hint)
 let edit=null
 let hover=null
 const slider=el=>el.matches?.('#progress')&&!el.disabled
 const same=(r,s)=>r?.id===s.id&&r.player.current.song.id===s.song&&r.player.revision===s.revision
 function hide(){hover=null;hint.hidden=true}
 function cancel(){
  hide()
  if(edit)clearTimeout(edit.timer)
  edit=null
 }
 function begin(input){
  if(edit?.input===input)return
  cancel()
  const room=getRoom(),p=room.player
  edit={input,id:room.id,song:p.current.song.id,revision:p.revision}
 }
 function show(input,ms){
  hover=input
  const rect=input.getBoundingClientRect()
  const fraction=ms/Math.max(1,+input.max)
  const x=rect.left+6+(rect.width-12)*fraction
  hint.textContent='跳到 '+time(ms)
  hint.style.left=Math.max(53,Math.min(innerWidth-53,x))+'px'
  hint.style.top=Math.max(44,rect.top-3)+'px'
  hint.hidden=false
 }
 function slide(input){
  begin(input)
  show(input,+input.value)
  preview(+input.value)
 }
 function commit(input){
  if(edit?.input!==input||!same(getRoom(),edit))return
  clearTimeout(edit.timer)
  const request=edit,value=+input.value
  request.timer=setTimeout(async()=>{
   if(edit!==request)return
   cancel()
   if(same(getRoom(),request))await send({kind:'seek',value,revision:request.revision})
   paint()
  },145)
 }
 root.addEventListener('pointermove',e=>{
  if(!slider(e.target)||edit||e.pointerType==='touch')return
  const r=e.target.getBoundingClientRect()
  const fraction=Math.min(1,Math.max(0,(e.clientX-r.left-6)/Math.max(1,r.width-12)))
  show(e.target,Math.round(fraction*Number(e.target.max)))
 })
 root.addEventListener('pointerout',e=>{if(e.target===hover&&!edit)hide()})
 rangeEvents(root,'#progress',{
  begin(input){cancel();begin(input)},
  preview:slide,commit,
  cancel(){cancel();paint()}
 })
 root.addEventListener('keydown',e=>{
  if(!slider(e.target)||e.ctrlKey||e.altKey||e.metaKey)return
  const steps={ArrowRight:5,ArrowLeft:-5,ArrowUp:5,ArrowDown:-5}
  if(!Object.hasOwn(steps,e.key))return
  e.preventDefault()
  e.target.value=+e.target.value+1000*steps[e.key]
  slide(e.target)
  commit(e.target)
 })
 window.addEventListener('scroll',hide,{passive:true})
 window.addEventListener('resize',hide)
 return ()=>{
  if(hover&&(!hover.isConnected||!hover.getClientRects().length||hover.disabled))hide()
  if(edit&&(!edit.input.isConnected||!same(getRoom(),edit)))cancel()
  return !!edit
 }
}
