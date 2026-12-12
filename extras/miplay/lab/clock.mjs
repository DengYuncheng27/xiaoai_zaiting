// SPDX-License-Identifier: AGPL-3.0-only
import {now} from './transport.mjs'

// Remote clock = coordinator clock + offset. Never use wall-clock time.
// Filter out queued replies before estimating the midpoint.
export function estimate(samples){
 const best=samples.filter(({sent,received,time})=>received>=sent&&[sent,received,time].every(Number.isSafeInteger))
  .map(({sent,received,time})=>({rtt:received-sent,offset:time-(sent+received)/2}))
  .sort((a,b)=>a.rtt-b.rtt).slice(0,3)
 if(best.length<3||best[2].rtt>30000)throw Error('Unstable clock link')
 const offsets=best.map(s=>s.offset).sort((a,b)=>a-b)
 return {offset:Math.round(offsets[1]),rtt:best[0].rtt,spread:Math.round(offsets[2]-offsets[0])}
}

export async function align(peer,n=9){
 const samples=[]
 for(let i=0;i<n;i++){
  const sent=now()
  const {time}=await peer.call('ping')
  samples.push({time,sent,received:now()})
 }
 const sample=estimate(samples)
 // Ignore transient path asymmetry and smooth small changes at each refresh.
 if(peer.offset===undefined){
  if(sample.spread>=2000)throw Error('Clock samples too far apart')
  peer.offset=sample.offset
 }
 else if(sample.spread<2000)peer.offset+=Math.round(Math.max(-1000,Math.min(1000,sample.offset-peer.offset))*.35)
 return sample
}

export function sharedEpoch(reply,offset){
 const rs=reply.receivers
 if(!Number.isSafeInteger(offset)||rs?.length!==2||
    rs.some(s=>!Number.isSafeInteger(s.epoch)||!Number.isSafeInteger(s.written)||s.written<1))
  throw Error('Incomplete speaker timing')
 if(Math.abs(rs[0].written-rs[1].written)>3||Math.abs(rs[0].epoch-rs[1].epoch)>8000)
  throw Error('MiPlay receiver clocks diverged')
 return rs[0].epoch-offset
}

export async function arm(outputs,epoch){
 await Promise.all(outputs.map(async p=>{
  const t=Math.round(epoch+p.offset-p.advance)
  if(!(await p.call('anchor '+t)).armed)throw Error('Missed desktop deadline')
  p.anchor=t
 }))
}
