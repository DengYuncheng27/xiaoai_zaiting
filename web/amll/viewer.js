// SPDX-License-Identifier: AGPL-3.0-only
// Standalone, display-only player. Its sole input is a lyric score and clock
// sent by the embedding page over a private MessagePort. It never plays audio.
import {LyricPlayer,LayoutReason,LayoutReasonStrategyMap} from './core.js'

// Never spring from guessed line heights to measured bilingual text. Normal
// playback still animates between adjacent lines.
for(const reason of [LayoutReason.Resize,LayoutReason.Seek,LayoutReason.RebuildView]){
 LayoutReasonStrategyMap[reason].snapPosY=true
}

let port,player,frame=0,last=0,settleUntil=0,anchor
// The viewer virtualizes rows. Use the same wrapper-to-score mapping as
// its line-click handler; the nth rendered node is not the nth lyric.
let browsing=false,candidate
function clearPreview(){
 browsing=false
 candidate?.classList.remove('cue-line')
 candidate=null
}
function preview(){
 const row=document.elementFromPoint(innerWidth/2,innerHeight*.45)?.closest('[data-amll-role="line-wrapper"]')
 if(row===candidate)return
 candidate?.classList.remove('cue-line')
 candidate=row
 const group=player.lyricGroupElementMap?.get(row)
 const index=group&&player.lyricLinesIndexes?.get(group.mainLine)
 if(index!=null)row.classList.add('cue-line')
 port.postMessage({preview:index??-1})
}
function animate(now){
 frame=0
 if(!player||document.hidden)return
 player.update(last?Math.max(0,now-last):0)
 last=now
 if(browsing)preview()
 if(player.getIsPlaying()||now<settleUntil)frame=requestAnimationFrame(animate)
}
function wake(){
 settleUntil=performance.now()+1500
 if(!frame&&!document.hidden){last=0;frame=requestAnimationFrame(animate)}
}
function clock({at,playing,seek=false}){
 const wasPlaying=player.getIsPlaying()
 if(playing!==wasPlaying){
  if(playing)player.resume()
  else player.pause()
 }
 // A seek preview can arrive before audio resumes. The mask is a Web
 // Animation, so it keeps running during that wait. Correct accumulated
 // drift against the supplied media time, without resetting every frame.
 const now=document.timeline?.currentTime??performance.now()
 const drift=anchor?at-anchor.at-(now-anchor.now):0
 const align=seek||!playing||playing!==wasPlaying||!anchor||Math.abs(drift)>55
 if(align)anchor={at,now}
 player.setCurrentTime(at,align)
 wake()
}
// Virtual lines receive their measured heights over multiple frames. Keep
// the accessible fallback visible until the new layout can replace it.
function reveal(instance){
 let attempts=0,stable=0
 function check(){
  if(player!==instance)return
  const visible=[...player.getElement().querySelectorAll('[data-amll-role="line-wrapper"]')]
   .map(el=>el.getBoundingClientRect()).filter(r=>r.height&&r.bottom>0&&r.top<innerHeight)
  const fits=visible.length>0&&visible.every((r,i)=>!i||r.top>=visible[i-1].bottom-2)
  stable=fits?stable+1:0
  if(stable>=2)port.postMessage({ready:true})
  else if(++attempts<80)requestAnimationFrame(check)
  else fail()
 }
 requestAnimationFrame(check)
}
function configure(msg){
 clearPreview()
 document.body.classList.toggle('center',msg.center)
 document.body.style.setProperty('--amll-lp-font-size',msg.size+'px')
 player?.dispose()
 player=new LyricPlayer()
 document.body.append(player.getElement())
 player.setOptimizeOptions({tryAdvanceStartTime:false,resetLineTimestamps:false})
 player.setAlignAnchor('center')
 player.setAlignPosition(.45)
 player.setEnableBlur(false)
 player.setWordFadeWidth(.38)
 player.addEventListener('line-click',event=>port.postMessage({line:event.lineIndex}))
 player.setLyricLines(msg.lines,msg.at)
 clock({...msg,seek:true})
 reveal(player)
}
function fail(){
 port?.postMessage({failed:true})
 cancelAnimationFrame(frame)
 player?.dispose()
 player=null
}
window.addEventListener('message',e=>{
 if(port||parent===window||e.source!==parent||e.origin!==location.origin||e.data!=='lyric-view'||!e.ports[0])return
 port=e.ports[0]
 port.onmessage=({data})=>{
  try{
   if(data.lines)configure(data)
   else if(data.follow){clearPreview();player.resetScroll();wake()}
   else clock(data)
  }catch{fail()}
 }
 window.addEventListener('error',fail)
 window.addEventListener('unhandledrejection',fail)
 window.addEventListener('resize',wake)
 document.addEventListener('visibilitychange',wake)
 document.addEventListener('pointerdown',()=>port.postMessage({dismiss:true}))
 for(const type of ['wheel','touchmove'])document.addEventListener(type,()=>{
  wake()
  browsing=true
  port.postMessage({browse:true})
 },{passive:true})
 window.addEventListener('pagehide',()=>{
  cancelAnimationFrame(frame)
  player?.dispose()
  player=null
  port.close()
 },{once:true})
 port.postMessage({connected:true})
})
