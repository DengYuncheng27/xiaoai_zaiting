// SPDX-License-Identifier: AGPL-3.0-only
// Synthetic, bounded signals only. Never read a music account or user file.
import {execFileSync} from 'node:child_process'
const rate=48000
function note(buffer,at,hz,duration=.13,peak=.24){
 const start=Math.round(at*rate)
 for(let k=0;k<rate*duration;k++){
  const t=k/rate, x=2*Math.PI*hz*t
  const envelope=Math.min(1,t/.002)*Math.exp(-5*t/duration)*Math.min(1,(duration-t)/.008)
  const val=Math.round(32767*peak*envelope*(.74*Math.sin(x)+.18*Math.sin(2*x)+.08*Math.sin(3*x)))
  for(const ch of [0,2])buffer.writeInt16LE(val,(start+k)*4+ch)
 }
}
function convert(data,args){
 return execFileSync('ffmpeg',['-hide_banner','-nostdin','-loglevel','error',...args,'pipe:1'],
    {input:data,maxBuffer:24*1024*1024,windowsHide:true})
}
export function signal(mode,seconds,boostDB=0){
 if(!Number.isFinite(boostDB)||boostDB<0||boostDB>4)throw Error('Invalid boost')
 const gain=10**(boostDB/20)
 if(!['silent','beats','cues'].includes(mode)||!Number.isInteger(seconds)||seconds>85||seconds<5||
    (mode==='cues'&&seconds<14))throw Error('Invalid signal or duration')
 const raw=Buffer.alloc(seconds*rate*4)
 const lead=mode==='cues'?6:1
 if(mode==='cues'){
  note(raw,4.1,523,.26,.24*gain);note(raw,4.55,659,.26,.24*gain)
 }
 if(mode!=='silent'){
  let i=0
  for(let t=lead;t<seconds-.65;t+=.68){
   note(raw,t,[740,587,587,587][i++%4],.112,.32*gain)
  }
 }
 // Decode the very same AAC frames as MiPlay including encoder priming.
 // Otherwise even perfectly aligned clocks would start a frame apart.
 const aac=convert(raw,['-f','s16le','-ar','48000','-ac','2','-i','pipe:0','-c:a','aac','-b:a','192k','-f','adts'])
 const pcm=convert(aac,['-f','aac','-i','pipe:0','-ar','48000','-ac','2','-f','s16le'])
 const win=Buffer.from(pcm),mac=Buffer.from(pcm)
 if(mode==='cues'){
  win.fill(0,0,rate*4*5.5);mac.fill(0,0,rate*4*5.5)
  note(mac,.7,523,.26,.24*gain);note(mac,1.15,659,.26,.24*gain)
  note(win,2.4,523,.26,.24*gain);note(win,2.85,659,.26,.24*gain)
 }
 return {win,mac,aac,frames:pcm.length/4}
}
