import {$,esc,sheet} from './ui.js'
import {pushLayer} from './layers.js'
import {icon} from './icons.js'

const hints=['随便放点音乐','播放我喜欢的音乐','播放邓紫棋的泡沫','下一首播放成都','只播放晴天','播放周杰伦的歌','换一首','继续播放','单曲循环','列表循环','随机播放','顺序播放']
const prompt='搜歌曲或歌手'

export function searchBar(){
 return '<form class="finder" role="search" aria-label="搜索与点歌" autocomplete="off">'+
  '<button class="find-back" type="button" aria-label="退出搜索">'+icon('right',20)+'</button>'+
  '<div class="find-box">'+icon('search',18)+
  '<input id="keyword" aria-label="'+prompt+'" type="search" placeholder="'+prompt+'" maxlength="100" aria-keyshortcuts="/" enterkeyhint="search" autocomplete="off" autocapitalize="off" spellcheck="false">'+
  '<kbd aria-hidden="true">/</kbd><button type="button" class="find-clear" aria-label="清空输入" hidden>'+icon('close',17)+'</button></div>'+
  '<button type="button" class="phrase" aria-label="一句话点歌" title="一句话点歌" aria-pressed="false">'+icon('speech',20)+'</button>'+
  '<button class="send-phrase" hidden>发送</button></form>'
}

export function examples(live=[]){
 const choices=live.some(p=>p.id==='qq')?['用QQ音乐播放我喜欢的歌','播放QQ音乐的每日推荐',...hints]:hints
 return '<div class="examples">'+choices.map(text=>'<button class="soft" data-example>'+esc(text)+'</button>').join('')+'</div>'
}

// A single history entry covers the whole edit. Neither queries nor commands
// are persisted. Submitting a normal search never controls a player.
export function createSearch(preview,send){
 const form=$('.finder'),bar=$('.top'),input=$('#keyword')
 const tone=$('.phrase',form),submit=$('.send-phrase',form),erase=$('.find-clear',form)
 const opener=$('[data-do=search]')
 let leave,composing=false,command=false,busy=false
 function update(){
  erase.hidden=!input.value
  submit.hidden=!command
  submit.disabled=busy||!input.value.trim()
  tone.setAttribute('aria-pressed',String(command))
  tone.title=command?'切回歌曲搜索':'一句话点歌'
  tone.setAttribute('aria-label',tone.title)
  input.placeholder=command?'输入点歌指令':prompt
  input.setAttribute('aria-label',input.placeholder)
  input.enterKeyHint=command?'send':'search'
 }
 function begin(){
  if(leave)return
  bar.classList.add('finding')
  opener.setAttribute('aria-expanded','true')
  leave=pushLayer(()=>{
   leave=null
   composing=command=false
   input.value=''
   update()
   preview('')
   bar.classList.remove('finding')
   opener.setAttribute('aria-expanded','false')
   if(form.contains(document.activeElement)){
    input.blur()
    if(opener.offsetWidth)opener.focus({preventScroll:true})
   }
  })
 }
 function open(){
  if(opener.offsetWidth)begin()
  input.focus({preventScroll:true})
  input.select()
 }
 function refresh(immediate=false){
  update()
  const term=input.value.trim()
  if(command||term)begin()
  if(command)preview('speak')
  else if(term)preview('search',term,immediate)
  else if(leave){
   if($('.find-back',form).offsetWidth)preview('')
   else {leave();input.focus({preventScroll:true})}
  }
 }
 function fill(text){
  input.value=text
  refresh()
  input.focus({preventScroll:true})
 }
 function close(){
  if(leave)leave()
  else input.blur()
 }
 $('.find-back',form).onclick=close
 tone.onclick=()=>{
  command=!command
  fill(input.value)
 }
 erase.onclick=()=>fill('')
 // IMEs may emit the final input before or after compositionend.
 input.addEventListener('compositionstart',()=>{composing=true})
 input.addEventListener('compositionend',()=>{composing=false;refresh()})
 input.oninput=e=>{if(!composing&&!e.isComposing)refresh()}
 input.onkeydown=e=>{
  if(e.isComposing||composing||e.keyCode===229){e.stopPropagation();return}
  if(e.key==='Escape'){e.preventDefault();close()}
  if(e.key==='ArrowDown'&&!command&&input.value.trim()){
   const first=$('#library.finding .track')
   if(first){e.preventDefault();first.focus()}
  }
 }
 form.onsubmit=async event=>{
  event.preventDefault()
  if(composing||busy)return
  const query=input.value.trim()
  if(!query){input.focus();return}
  if(!command){
   refresh(true)
   input.blur()
   return
  }
  const current=leave
  busy=true;update()
  try{
   const ok=await send({kind:'speak',query})
   if(ok&&leave===current&&command&&input.value.trim()===query&&!sheet.open)close()
  }finally{busy=false;update()}
 }
 function compose(text){
  command=true
  fill(text)
 }
 return {open,close,fill,compose,active:()=>!!leave}
}
