// The player remains the only owner of time, audio and transport. The
// optional viewer receives a score and clock, never a song ID or stream URL.
export function score(lines,translation){
 const rows=[],indexes=[]
 for(const [i,line] of lines.entries()){
  for(const part of [line,line.background]){
   if(!part?.words?.length)continue
   rows.push({
    startTime:part.at,endTime:part.end,
    words:part.words.map(w=>({startTime:w.at,endTime:w.end,word:w.text})),
    translatedLyric:translation?part.translation||'':'',romanLyric:'',
    isBG:part!==line,isDuet:false
   })
   indexes.push(i)
  }
 }
 return {rows,indexes}
}

export function canRender(lines){
 // In a mixed score the core would animate an untimed sentence as a
 // single long word. Use the accessible view for those recordings.
 return lines.length>0&&lines.length<=600&&lines.every(l=>l.words?.length&&l.end>l.at&&
  l.words.every(w=>w.end>w.at))&&lines.some(l=>l.words.length>1)
}

export function wordView(box,lines,{choose,browse,dismiss,preview}){
 const frame=document.createElement('iframe')
 frame.title='逐字歌词'
 frame.tabIndex=-1
 frame.setAttribute('aria-hidden','true')
 frame.className='word-view'
 const {port1:port,port2}=new MessageChannel()
 let ready=false,closed=false,lastStyle='',indexes=[],at=0,playing=false,timer
 function close(){
  if(closed)return
  closed=true
  clearTimeout(timer)
  port.close()
  frame.remove()
  box.classList.remove('has-view')
 }
 function layout(){
  if(!ready||closed||!box.offsetWidth)return
  const style=getComputedStyle(box.firstElementChild)
  const size=parseFloat(style.fontSize),center=style.textAlign==='center'
  const translated=box.classList.contains('translated')
  const key=[size,center,translated].join('/')
  if(lastStyle===key)return
  lastStyle=key
  clearTimeout(timer)
  timer=setTimeout(close,5000)
  box.classList.remove('has-view')
  const data=score(lines,translated)
  indexes=data.indexes
  port.postMessage({lines:data.rows,size,center,at,playing})
 }
 timer=setTimeout(close,5000)
 // WebKit attributes a synchronous postMessage during iframe load to the
 // child itself. Start the handshake in the parent's next task.
 frame.onload=()=>window.setTimeout(()=>{
  if(!closed)frame.contentWindow?.postMessage('lyric-view',location.origin,[port2])
 },0)
 frame.onerror=close
 port.onmessage=({data})=>{
  if(closed)return
  if(data.connected){clearTimeout(timer);ready=true;layout()}
  if(data.failed){close();return}
  if(data.ready){
   clearTimeout(timer)
   box.classList.add('has-view')
  }
  if(data.browse)browse()
  if(Number.isInteger(data.preview))preview(indexes[data.preview])
  if(data.dismiss)dismiss()
  if(Number.isInteger(data.line)&&indexes[data.line]!==undefined)choose(indexes[data.line])
 }
 frame.src='/amll/viewer.html'
 box.after(frame)
 return {
  close,layout,
  follow(){if(ready&&lastStyle&&!closed)port.postMessage({follow:true})},
  clock(time,play,jump=false){
   if(closed)return
   const next=Math.max(0,Math.round(time))
   if(next===at&&play===playing&&!jump)return
   at=next;playing=play
   if(ready&&lastStyle)port.postMessage({at,playing,seek:jump})
  }
 }
}
