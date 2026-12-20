import {icon} from './icons.js'
import {esc} from './ui.js'
import {pushLayer} from './layers.js'

// A single open menu, attached to the active modal when there is one.
// The top layer also avoids clipping by the album and scrolling panels.
let active=null
export function closeChoices(focus=false){
 if(!active)return
 active.focus=focus
 active.leave()
}
function removeMenu(){
 const {trigger,list,stop,focus}=active
 active=null
 stop.abort()
 list.remove()
 trigger.setAttribute('aria-expanded','false')
 trigger.removeAttribute('aria-controls')
 if(focus&&trigger.isConnected)trigger.focus({preventScroll:true})
}

export function choose(trigger,options,selected,onPick,{title='',wide=false}={}){
 if(!options.length)return
 const html=(title?'<div class="choice-title">'+esc(title)+'</div>':'')+options.map(({key,label,glyph,hint})=>
  '<button type="button" tabindex="-1" role="menuitemradio" aria-checked="'+(key===selected)+'" data-choice="'+esc(key)+'">'+
  (glyph?icon(glyph,21):'')+'<span class="choice-word"><b>'+esc(label)+'</b>'+(hint?'<small>'+esc(hint)+'</small>':'')+'</span>'+
  '<span class="choice-check">'+icon('check',17)+'</span></button>').join('')
 const menu=openMenu(trigger,html,{title,wide})
 if(!menu)return
 menu.list.onclick=e=>{
  const b=e.target.closest('button')
  if(!b||!trigger.isConnected||trigger.disabled){closeChoices();return}
  const key=b.dataset.choice
  closeChoices(true)
  if(key!==selected)onPick(key)
 }
}

// Reuse the same layer, focus return and positioning for the device picker.
// Its visible buttons can change while an arrow key is held down.
export function openMenu(trigger,html,{title='',wide=false,devices=false}={}){
 if(trigger.disabled)return
 const toggle=active?.trigger===trigger
 closeChoices()
 if(toggle)return
 const list=document.createElement('div')
 list.className='choice-menu'+(wide?' stretch':'')+(devices?' device-menu':'')
 list.setAttribute('role','menu')
 list.setAttribute('aria-label',title||trigger.getAttribute('aria-label')||'选择')
 list.id='choice-popup'
 if('showPopover' in list)list.popover='manual'
 list.innerHTML=html
 const parent=trigger.closest('dialog[open]')||document.body
 parent.append(list)
 list.showPopover?.()
 const stop=new AbortController()
 const ops={capture:true,signal:stop.signal}
 // Back dismisses just the menu. The current page or queue remains underneath.
 active={list,trigger,stop,focus:true,leave:pushLayer(removeMenu)}
 trigger.setAttribute('aria-expanded','true')
 trigger.setAttribute('aria-controls',list.id)
 const position=()=>{
  if(!trigger.isConnected||!trigger.getClientRects().length||trigger.disabled||trigger.getAttribute('aria-disabled')==='true'){closeChoices();return}
  const box=trigger.getBoundingClientRect()
  const padding=12,gap=8
  const x=window.visualViewport?.offsetLeft||0, y=window.visualViewport?.offsetTop||0
  const w=window.visualViewport?.width||innerWidth, h=window.visualViewport?.height||innerHeight
  list.style.width=Math.min(w-2*padding,wide?Math.max(box.width,220):devices?326:218)+'px'
  const above=box.top-y-gap-padding, below=h+y-box.bottom-gap-padding
  const up=below<Math.min(list.scrollHeight+2,340)&&above>below
  list.style.maxHeight=Math.min(devices?608:380,Math.max(90,up?above:below))+'px'
  const left=wide?box.left:box.left+box.width/2-list.offsetWidth/2
  list.style.left=Math.max(padding+x,Math.min(left,w+x-padding-list.offsetWidth))+'px'
  list.style.top=Math.max(padding+y,Math.min(up?box.top-list.offsetHeight-gap:box.bottom+gap,h+y-padding-list.offsetHeight))+'px'
  list.style.transformOrigin=up?'bottom':'top'
 }
 position()
 const focus=b=>{
  b.focus({preventScroll:true})
  b.scrollIntoView({block:'nearest'})
 }
 focus(list.querySelector('[aria-checked=true]')||list.querySelector('button'))
 const outside=e=>{
  if(!list.contains(e.target)&&!trigger.contains(e.target))closeChoices()
 }
 document.addEventListener('pointerdown',outside,ops)
 document.addEventListener('focusin',outside,ops)
 document.addEventListener('keydown',e=>{
  if(e.key==='Escape'){e.preventDefault();e.stopPropagation();closeChoices(true);return}
  if(e.key==='Tab'){closeChoices(true);return}
  if(devices&&(e.key==='ArrowRight'||e.key==='ArrowLeft')){
   const row=document.activeElement.closest('.device-line-item')
   const target=row?.querySelector(e.key==='ArrowRight'?'[data-more]':'[data-choice]')
   if(target){e.preventDefault();e.stopPropagation();focus(target)}
   return
  }
  if(!['ArrowUp','ArrowDown','Home','End'].includes(e.key))return
  const buttons=[...list.querySelectorAll('button:not([data-more])')].filter(b=>!b.disabled&&b.getClientRects().length)
  if(!buttons.length)return
  const i=buttons.indexOf(document.activeElement.closest('.device-line-item')?.querySelector('[data-choice]')||document.activeElement)
  const targets={ArrowUp:i-1,ArrowDown:i+1,Home:0,End:buttons.length-1}
  e.preventDefault();e.stopPropagation()
  focus(buttons[(targets[e.key]+buttons.length)%buttons.length])
 },ops)
 document.addEventListener('scroll',e=>{if(!list.contains(e.target))position()},ops)
 window.addEventListener('resize',position,ops)
 window.visualViewport?.addEventListener('resize',position,ops)
 parent.addEventListener('close',()=>closeChoices(),ops)
 const observer=new MutationObserver(()=>{
  if(!trigger.isConnected||trigger.disabled||trigger.getAttribute('aria-disabled')==='true'||!trigger.getClientRects().length)closeChoices()
 })
 observer.observe(parent,{childList:true,subtree:true,attributes:true,attributeFilter:['disabled','hidden','aria-disabled']})
 stop.signal.addEventListener('abort',()=>observer.disconnect(),{once:true})
 return {list,position,signal:stop.signal}
}
export function openOnArrow(e){
 if(!e.defaultPrevented&&(e.key==='ArrowDown'||e.key==='ArrowUp')&&e.target.matches('button[aria-haspopup=menu]')){
  e.preventDefault()
  if(e.target.getAttribute('aria-expanded')!=='true')e.target.click()
 }
}
document.addEventListener('keydown',openOnArrow)
