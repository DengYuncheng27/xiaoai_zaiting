import {$,sheet} from './ui.js'
import {icon} from './icons.js'

export const compact=matchMedia('(max-width:710px)')
const portrait=matchMedia('(max-width:539px), (orientation:portrait)')
const calm=matchMedia('(prefers-reduced-motion:reduce)')

// Keep one copy of the record, one lyric clock and one set of controls.
// The same player survives a song change, a comment thread and rotation.
function sleeve(hero,guard){
 let vinyl=false,lastCover
 function sync(){
  const cover=$('.album-art',hero)
  const show=!!cover&&vinyl&&portrait.matches&&!hero.classList.contains('discussing')
  hero.classList.toggle('vinyl',show)
  if(!cover)return
  if(cover!==lastCover){
   lastCover=cover
   guard($('.album',hero))
   guard($('.to-lyrics',hero))
  }
  const record=$('.record',hero),target=$(show?'.to-lyrics':'.album',hero)
  if(record.parentElement!==target)target.prepend(record)
  const title=show?'切换到歌词':'切换到唱片'
  cover.disabled=hero.classList.contains('discussing')
  if(cover.title!==title){
   cover.title=title
   cover.setAttribute('aria-label',title)
   $('svg',cover).outerHTML=icon(show?'lyrics':'disc',18)
  }
 }
 new MutationObserver(sync).observe(hero,{childList:true,attributeFilter:['class']})
 portrait.addEventListener('change',sync)
 hero.addEventListener('click',e=>{
  const button=e.target.closest('.album-art,.to-lyrics')
  if(!button||button.disabled)return
  vinyl=!vinyl
  sync()
  if(e.detail===0)$('.album-art',hero).focus({preventScroll:true})
 })
}

export function mobilePlayer(library,getRoom){
 const main=$('.page'),hero=$('#hero'),mini=$('.mini-now')
 sleeve(hero,guard)
 guard(mini)
 guard($('.fold'))
 const cue=document.createElement('div')
 cue.className='swipe-cue'
 cue.hidden=true
 cue.setAttribute('aria-hidden','true')
 main.append(cue)
 let drag,blockClick=false
 function clear(){
  if(!drag)return
  drag.target.style.removeProperty('--shift')
  drag.target.classList.remove('sliding')
  main.classList.remove('pulling')
  main.style.removeProperty('--pull')
  cue.hidden=true
  drag=null
 }
 function fresh(d){
  const room=getRoom()
  return !sheet.open&&compact.matches&&d.target.isConnected&&room?.id===d.room&&
   room.player.revision===d.rev&&room.player.current.song.id===d.song&&
   d.raised===main.classList.contains('raised')&&d.mini===hero.hidden
 }
 // Capture only after an unambiguous drag. A tap still goes to its native
 // button, including when a user operates it with the keyboard.
 main.addEventListener('pointerdown',e=>{
  blockClick=false
  if(drag){clear();return}
  if(!compact.matches||e.button!==0||!e.isPrimary||sheet.open||e.clientX<16||e.clientX>innerWidth-16)return
  const target=e.target.closest('.mini-now,.album,.to-lyrics,.fold')
  if(!target||e.target.closest('.song-actions, [data-save], input, .deck'))return
  const room=getRoom()
  if(!room)return
  drag={id:e.pointerId,start:e.clientX,y:e.clientY,time:e.timeStamp,target,mini:target===mini,
   raised:main.classList.contains('raised'),room:room.id,song:room.player.current.song.id,rev:room.player.revision}
 })
 main.addEventListener('pointermove',e=>{
  const d=drag
  if(!d||d.id!==e.pointerId)return
  if(!fresh(d)){clear();return}
  const x=e.clientX-d.start,y=e.clientY-d.y
  if(!d.axis){
   if(Math.hypot(x,y)<9)return
   blockClick=true
   if(Math.abs(x)>Math.abs(y)*1.3&&d.song&&!d.target.matches('.fold'))d.axis='x'
   else if(Math.abs(y)>Math.abs(x)*1.3&&(d.mini?y<0:y>0&&!$('.top').classList.contains('finding')))d.axis='y'
   else {clear();return}
   if(e.isTrusted)d.target.setPointerCapture(e.pointerId)
  }
  const horizontal=d.axis==='x'
  const delta=horizontal?x:d.mini?Math.min(y,0):Math.max(y,0)
  if(!horizontal&&!d.mini){
   main.classList.add('pulling')
   main.style.setProperty('--pull',(calm.matches?0:delta*.88)+'px')
   return
  }
  const kind=horizontal?(delta>0?'previous':'next'):'player'
  const button=horizontal?$('[data-do='+kind+']',hero):mini
  const direction=button.disabled?(kind==='previous'?'已经是第一首':'没有下一首'):button.title||'展开播放器'
  if(cue.textContent!==direction)cue.textContent=direction
  cue.hidden=false
  d.target.classList.add('sliding')
  if(!calm.matches){
   const amount=Math.tanh(delta/150)*(button.disabled?14:horizontal?83:40)
   d.target.style.setProperty('--shift',horizontal?amount+'px 0':'0 '+amount+'px')
  }
 })
 // Suppress browser fling only on our gesture surfaces. Otherwise a fast
 // swipe can consume the next tap, even on a different transport button.
 function guard(surface){
  surface.addEventListener('touchmove',e=>{
   if(drag?.axis&&e.cancelable&&e.touches.length===1)e.preventDefault()
  },{passive:false})
 }
 main.addEventListener('pointerup',e=>{
  const d=drag
  if(!d||d.id!==e.pointerId)return
  clear()
  if(!d.axis||!fresh(d))return
  const dx=e.clientX-d.start,dy=e.clientY-d.y
  const delta=d.axis==='x'?Math.abs(dx):d.mini?-dy:dy
  const threshold=d.axis==='x'?Math.min(96,innerWidth*.23):d.mini?55:Math.min(135,innerHeight*.16)
  if(delta<threshold&&(delta<36||delta/(e.timeStamp-d.time)<.55))return
  if(d.axis==='y'){
   if(d.mini)library.player(mini)
   else if(calm.matches)library.fold()
   else {
    const timing={duration:155,easing:'ease-out'}
    const slide=hero.animate([{translate:'0 '+dy*.88+'px'},{translate:'0 100%'}],timing)
    if(d.raised)$('#library').animate([{visibility:'visible',clipPath:'inset(0 0 calc(100% - '+dy*.88+'px) 0)'},
     {visibility:'visible',clipPath:'inset(0 0 0 0)'}],timing)
    slide.onfinish=()=>{if(fresh(d))library.fold()}
   }
   return
  }
  const button=$(dx>0?'[data-do=previous]':'[data-do=next]',hero)
  if(button.disabled)return
  button.click()
 })
 main.addEventListener('click',e=>{
  if(!blockClick||!e.detail)return
  e.preventDefault()
  e.stopPropagation()
  blockClick=false
 },true)
 for(const event of ['pointercancel','lostpointercapture'])main.addEventListener(event,e=>{
  if(event==='pointercancel'||(e.pointerId===drag?.id&&e.target===drag.target))clear()
 })
 for(const event of ['blur','resize','popstate'])window.addEventListener(event,clear)
 document.addEventListener('visibilitychange',clear)
}
