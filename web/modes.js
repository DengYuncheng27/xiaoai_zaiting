import {icon} from './icons.js'
import {choose} from './choices.js'
import {toast} from './ui.js'

// Cycle and post-acknowledgement feedback adapted from TrackFerry's Deck
// and Speaker components (MIT, © 2026 madrays, LICENSES/trackferry.txt).
export const modes={order:'顺序播放',loop:'列表循环',one:'单曲循环',shuffle:'随机播放'}
const hints={order:'播完列表就停下',loop:'播到末尾后从头开始',one:'重复当前歌曲，仍可手动切歌',shuffle:'打乱顺序，每轮听完再重新打乱'}
const options=Object.entries(modes).map(([key,label])=>({key,label,glyph:key,hint:hints[key]}))
const next={order:'loop',loop:'one',one:'shuffle',shuffle:'order'}

export function modePicker(){
 return '<button type="button" class="mode-picker" aria-label="播放模式" aria-keyshortcuts="ArrowDown ArrowUp"></button>'
}
export function syncMode(el,value,busy){
 const key=Object.hasOwn(modes,value)?value:'order'
 if(el.dataset.mode!==key){
  el.dataset.mode=key
  el.innerHTML=icon(key,23)
  el.title=modes[key]+' · 点击切到'+modes[next[key]]+'，右键选择'
  el.setAttribute('aria-label','播放模式，当前为'+modes[key]+'，切到'+modes[next[key]])
 }
 // Retain keyboard focus during a round trip.
 el.setAttribute('aria-disabled',String(!!busy))
}
export async function setMode(send,revision,query){
 if(!await send({kind:'mode',query,revision}))return false
 toast(modes[query],{glyph:query})
 return true
}
export function cycleMode(b,send,revision){
 if(b.getAttribute('aria-disabled')==='true')return
 return setMode(send,revision,next[b.dataset.mode])
}
export function pickMode(b,onPick){
 if(b.getAttribute('aria-disabled')==='true')return
 choose(b,options,b.dataset.mode,onPick,{title:'播放模式'})
}
