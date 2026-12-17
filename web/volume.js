import {$,toast} from './ui.js'
import {pushLayer} from './layers.js'
import {rangeEvents} from './seek.js'
import {icon} from './icons.js'

export function drawLevel(input,value){
 const text=value==null?'—':value+'%'
 if(+input.value!==(value??0))input.value=value??0
 if(input.getAttribute('aria-valuetext')===text)return
 input.style.setProperty('--progress',input.value+'%')
 input.setAttribute('aria-valuetext',text)
 $('output',input.parentElement).textContent=text
}

// Volume belongs to the selected output, even if the active song changes.
// Do not turn an unknown level into a real adjustment without confirmation.
export function createVolume(getRoom,send){
 let active,draining
 const pending=[]
 // Serialize writes across popover lifetimes. A master setting supersedes
 // all unsent edits, a member setting only supersedes its own previous edit.
 function adjust(action){
  const id=getRoom().id
  for(let i=pending.length-1;i>0;i--){
   if(!action.source||pending[i].source===action.source)pending.splice(i,1)
  }
  pending.push(action)
  return draining??=flush(id)
 }
 async function flush(id){
  try{
   while(pending.length&&getRoom()?.id===id){
    await send(pending[0])
    pending.shift()
   }
  }finally{
   pending.length=0
   draining=null
   sync()
  }
 }
 function place(){
  if(!active)return
  const {button,el,close}=active
  if(!button.getClientRects().length){close();return}
  const box=button.getBoundingClientRect(),v=window.visualViewport
  const x=v?.offsetLeft||0,y=v?.offsetTop||0,w=v?.width||innerWidth
  const center=box.left+box.width/2
  const left=Math.max(x+10,Math.min(x+w-10-el.offsetWidth,center-el.offsetWidth/2))
  el.style.left=left+'px'
  el.style.top=Math.max(y+8,box.top-el.offsetHeight-19)+'px'
  el.style.setProperty('--tip',(center-left)+'px')
 }
 function sync(){
  if(!active)return
  const {id,input,button,close}=active
  const room=getRoom()
  if(id!==room.id||!button.isConnected){close();return}
  if(active.editing||active.saving)return
  if(pending.length){drawLevel(input,pending.at(-1).value);return}
  if(room.player.volume>=0){
   drawLevel(input,room.player.volume)
  }
 }
 async function apply(input){
  const panel=active
  if(!panel||input!==panel.input||panel.id!==getRoom().id||panel.saving)return
  const focus=document.activeElement===input
  panel.saving=true
  input.disabled=true
  panel.confirm.disabled=true
  try{
   if(await send({kind:'volume',value:+input.value})&&panel.unknown)panel.close()
  }finally{
   panel.saving=false
   input.disabled=false
   if(panel===active){
    if(focus&&document.activeElement===document.body)input.focus({preventScroll:true})
    panel.confirm.disabled=false
    sync()
   }
  }
 }
 rangeEvents(document,'#quick-level',{
  begin(){if(active)active.editing=true},
  preview:input=>drawLevel(input,+input.value),
  commit(input){
   if(active?.input!==input)return
   active.editing=false
   if(active.unknown)active.confirm.disabled=false
   else adjust({kind:'volume',value:+input.value})
  },
  cancel(input){
   if(active?.input!==input)return
   active.editing=false
   sync()
  }
 })
 function open(button,keyboard){
  if(active){active.close();return}
  const room=getRoom()
  if(room.local&&!room.canSetVolume){toast('请用这台设备的音量键调节声音');return}
  const unknown=room.player.volume<0
  const el=document.createElement('div')
  el.className='level-pop'
  el.id='volume-panel'
  el.setAttribute('role','group')
  el.setAttribute('aria-label',room.name+'音量')
  el.innerHTML='<div class="vol">'+icon('volume',18)+
   '<input id="quick-level" aria-label="音量" type="range" min="0" max="100" value="20"><output for="quick-level"></output></div>'+
   '<div class="apply-level" hidden><span>音箱还没有上报音量</span><button disabled>应用音量</button></div>'
  const input=$('input',el),confirm=$('button',el)
  confirm.parentElement.hidden=!unknown
  confirm.onclick=()=>apply(input)
  button.setAttribute('aria-expanded','true')
  button.setAttribute('aria-controls',el.id)
  document.body.append(el)
  const stop=new AbortController()
  const opts={capture:true,signal:stop.signal}
  const close=pushLayer(()=>{
   active=null
   stop.abort()
   el.remove()
   button.removeAttribute('aria-controls')
   button.setAttribute('aria-expanded','false')
  })
  active={el,input,confirm,button,close,unknown,id:room.id}
  drawLevel(input,+input.value)
  sync()
  place()
  if(keyboard)input.focus({preventScroll:true})
  const outside=e=>{if(!el.contains(e.target)&&!button.contains(e.target))close()}
  document.addEventListener('pointerdown',outside,opts)
  document.addEventListener('focusin',outside,opts)
  document.addEventListener('keydown',e=>{
   if(e.key==='Tab'&&!confirm.disabled&&unknown&&((!e.shiftKey&&e.target===input)||(e.shiftKey&&e.target===confirm)))return
   if(e.key==='Escape'||e.key==='Tab'){
    e.stopPropagation()
    if(e.key==='Escape')e.preventDefault()
    close()
    button.focus({preventScroll:true})
   }
  },opts)
  window.addEventListener('resize',place,opts)
  window.addEventListener('scroll',place,opts)
  window.visualViewport?.addEventListener('resize',place,opts)
 }
 return {open,sync,adjust,pending,idle:()=>draining}
}
