import {esc} from './ui.js'

// Small silhouettes that remain distinct beside a device or queue row.
// Only the palette index is saved. No external avatar requests.
const faces=[
 ['唱片','#ffceaf','#3d302b','#fff2dd','<circle cx="24" cy="24" r="19"/><circle cx="24" cy="24" r="13" fill="#ed643d"/>'],
 ['橘猫','#ffe3bd','#f39739','#572819','<path d="M8 24 9 6l10 7q5-2 10 0L39 6l1 18a16 14 0 1 1-32 0"/>'],
 ['小熊','#f5ddc8','#975934','#fff6d8','<circle cx="12" cy="14" r="8"/><circle cx="36" cy="14" r="8"/><circle cx="24" cy="26" r="16"/>'],
 ['青蛙','#d2f0d4','#60ae6f','#193d29','<ellipse cx="24" cy="27" rx="19" ry="13"/><circle cx="15" cy="16" r="9"/><circle cx="33" cy="16" r="9"/>'],
 ['兔子','#f0d2e4','#fffaf4','#783145','<ellipse cx="17" cy="15" rx="6" ry="13"/><ellipse cx="31" cy="15" rx="6" ry="13"/><ellipse cx="24" cy="28" rx="16" ry="13"/>'],
 ['小鸟','#d5e7fc','#4481be','#fff','<path d="M8 32Q7 7 26 8a15 15 0 0 1 15 15q-1 20-28 15l-12-5Z"/>'],
 ['太阳','#ffe6a6','#f58034','#632914','<path d="M24 2 30 10 40 8 38 18 46 24 38 30 40 40 30 38 24 46 18 38 8 40 10 30 2 24 10 18 8 8 18 10Z"/>'],
 ['月亮','#403d67','#ffdd8a','#594225','<path d="M28 5a18 18 0 0 0 15 25A19 19 0 1 1 28 5Z"/><circle cx="37" cy="13" r="3"/>'],
 ['小花','#ffe2da','#e2657b','#672631','<circle cx="24" cy="13" r="9"/><circle cx="13" cy="21" r="9"/><circle cx="35" cy="21" r="9"/><circle cx="17" cy="34" r="9"/><circle cx="31" cy="34" r="9"/><circle cx="24" cy="25" r="11" fill="#ffcd76"/>'],
 ['树芽','#c5e4de','#387a64','#fffde2','<path d="M24 16Q10 16 10 4q11-2 14 10Q25 3 38 4q0 12-14 12Z"/><ellipse cx="24" cy="28" rx="16" ry="14"/>'],
 ['云朵','#acd6ec','#fffdf6','#39527b','<circle cx="14" cy="27" r="11"/><circle cx="24" cy="21" r="13"/><circle cx="34" cy="27" r="11"/><path d="M14 27h20v11H14Z"/>'],
 ['星星','#6a658e','#ffd676','#654239','<path d="M24 3 31 16 46 19 35 29 37 44 24 37 11 44 13 29 2 19 17 16Z"/>'],
 ['黑猫','#c3c8ed','#342d46','#ffc86e','<path d="M8 24 9 6l10 7q5-2 10 0L39 6l1 18a16 15 0 1 1-32 0"/>'],
 ['苹果','#fabec0','#c83c4a','#ffeed7','<path d="M24 13Q26 3 37 5q-1 10-13 8M24 16C3 5 3 39 19 41l5-1 5 1C45 39 45 5 24 16Z"/>'],
 ['水滴','#bedfee','#327786','#fff','<path d="M24 3 36 18a16 15 0 1 1-24 0Z"/>'],
 ['耳机','#e2d0fa','#7860b1','#fff','<circle cx="24" cy="26" r="15"/><path d="M7 29v-5a17 17 0 1 1 34 0v5" fill="none" stroke="#44325e" stroke-width="4"/><path d="M4 22h7v12H4zm33 0h7v12h-7z" fill="#44325e"/>']
]
export const avatarNames=faces.map(f=>f[0])
export function avatar(index){
 const [,bg,fill,ink,body]=faces[index]||faces[0]
 const [x,y]=index===7?[19,24]:index===3?[24,19]:[24,index===4||index>=9&&index!==12?25:23]
 return '<span class="listener-avatar" aria-hidden="true"><svg viewBox="0 0 48 48" fill="'+fill+'">'+
  '<circle cx="24" cy="24" r="24" fill="'+bg+'"/>'+body+
  '<g transform="translate('+x+' '+y+')" fill="'+ink+'"><circle cx="-6" r="2"/><circle cx="6" r="2"/>'+
  '<path d="M-3 5q3 4 6 0" stroke="'+ink+'" stroke-width="2" stroke-linecap="round" fill="none"/></g></svg></span>'
}
export const playingOwner=(room,state)=>room.player.current?.song?.id?
 state.profiles?.find(p=>p.id===room.player.current.owner):null
export function requester(profile){
 if(!profile)return ''
 const title='点播人 · '+esc(profile.name)
 return '<span role="img" class="requester" title="'+title+'" aria-label="'+title+'">'+avatar(profile.avatar)+'</span>'
}
