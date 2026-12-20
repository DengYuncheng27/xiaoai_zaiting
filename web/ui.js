import {pushLayer} from './layers.js'
import {icon} from './icons.js'

export const $ = (s, node = document) => node.querySelector(s)
export const esc = s => String(s ?? '').replace(/[&<>"']/g, ch => ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'}[ch]))
export const brand = '<span class="brand"><img src="/icon.svg" alt="" width="35" height="35">在听</span>'
export const app = $('#app'), sheet = $('#sheet')
let toastTimer
export function clearToast(){
 clearTimeout(toastTimer)
 $('#toast').hidden=true
}
document.addEventListener('click',()=>{
 const notice=$('#toast')
 if(notice?.classList.contains('mode-notice')&&!notice.hidden)clearToast()
},true)
export function toast(msg,{glyph,undo}={}) {
  clearTimeout(toastTimer)
  const notice = $('#toast')
  if (sheet.open) sheet.append(notice)
  notice.classList.toggle('mode-notice',!!glyph)
  notice.replaceChildren()
  if(glyph)notice.insertAdjacentHTML('beforeend',icon(glyph,19))
  notice.append(document.createTextNode(msg))
  if(undo){
    const button=document.createElement('button')
    button.textContent='撤销'
    button.onclick=async()=>{
      button.disabled=true
      try{await undo();if(button.isConnected)clearToast()}catch(e){toast(e.message)}
    }
    notice.append(button)
  }
  notice.hidden = false
  if(!matchMedia('(prefers-reduced-motion: reduce)').matches){
    notice.getAnimations().forEach(a=>a.cancel())
    notice.animate([{opacity:0,translate:'0 9px'},{opacity:1,translate:'0 0'}],{duration:190,easing:'ease-out'})
  }
  toastTimer = setTimeout(() => { notice.hidden = true }, glyph?1700:4200)
}
// The profile is a music preference. Household permissions stay in the
// HttpOnly login cookie. Each tab pins its choice until the user changes it.
let profile='home'
try{profile=localStorage.getItem('zaiting:profile')||profile}catch{}
export const selectedProfile=()=>profile
export function rememberProfile(id){
  profile=id
  try{localStorage.setItem('zaiting:profile',id)}catch{}
}
export async function api(path,body,signal,owner=profile) {
  const headers={'X-Zaiting-Profile':owner}
  const opts = {signal:signal||AbortSignal.timeout(42000),headers}
  if (body!==undefined) {
    Object.assign(headers,{'X-Zaiting':'1','Content-Type':'application/json'})
    Object.assign(opts,{method:'POST',body:JSON.stringify(body)})
  }
  let r
  try { r = await fetch('/api/'+path,opts) }
  catch (e) {
    if (e.name==='AbortError') throw e
    throw new Error('连接中断了，请检查家庭网络')
  }
  if (r.status===401&&path!=='session') { location.reload(); throw new Error('请重新登录') }
  if(r.ok && /^(image\/|application\/zip)/.test(r.headers.get('Content-Type'))) return r.blob()
  const data = await r.json()
  if (!r.ok) throw Object.assign(new Error(data.error||'操作没有完成'),{status:r.status,steps:data.steps})
  return data
}
// Keep the parent DOM, including its loaded rows, scroll offset and focus.
// Nothing is serialized, and a successful action can dismiss the entire stack.
const panels=[]
export function dismiss(){panels[0]?.leave()}
export function backPanel(){panels.at(-1)?.leave()}
export function panel(title,body,onClose) {
 const parent=panels.at(-1)
 const notice=$('#toast')
 clearToast()
 if(parent){
  parent.scroll=$('.inside',sheet).scrollTop
  parent.focus=document.activeElement
  document.body.append(notice)
  parent.nodes=[...sheet.childNodes]
 }
 const back=parent?'<button type="button" id="back" aria-label="返回'+esc(parent.title)+'">'+icon('right',21)+'</button>':''
 sheet.innerHTML='<header class="panel-title">'+back+'<h2 id="sheet-title">'+esc(title)+'</h2><button type="button" class="close" aria-label="关闭">'+icon('close',21)+'</button></header><div class="inside">'+body+'</div>'
 const entry={title}
 panels.push(entry)
 entry.leave=pushLayer(()=>{
  panels.pop()
  onClose?.()
  document.body.append(notice)
  if(!parent){
   sheet.close()
   sheet.replaceChildren()
   return
  }
  sheet.replaceChildren(...parent.nodes)
  parent.nodes=null
  if(!notice.hidden)sheet.append(notice)
  $('.inside',sheet).classList.add('returning')
  $('.inside',sheet).scrollTop=parent.scroll
  if(parent.focus?.isConnected)parent.focus.focus({preventScroll:true})
 })
 $('.close',sheet).onclick=dismiss
 if(parent){
  $('#back',sheet).onclick=backPanel
  $('#back',sheet).focus({preventScroll:true})
 }else sheet.showModal()
}
sheet.addEventListener('cancel',e=>{e.preventDefault();backPanel()})
sheet.addEventListener('click',e=>{
  if(e.target!==sheet)return
  const b=sheet.getBoundingClientRect()
  if(e.clientY<b.top || e.clientY>b.bottom || e.clientX<b.left || e.clientX>b.right)dismiss()
})
