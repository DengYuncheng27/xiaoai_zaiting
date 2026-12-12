// SPDX-License-Identifier: AGPL-3.0-only
import {setTimeout as sleep} from 'node:timers/promises'
import {parseArgs} from 'node:util'
import {align,arm,sharedEpoch} from './clock.mjs'
import {loadAudio,macOutput,macSender,now,worker} from './transport.mjs'
import {signal} from './signal.mjs'

const env=process.env
const {values:args}=parseArgs({options:{
 four:{type:'boolean'},signal:{type:'string',default:'silent'},seconds:{type:'string',default:'18'},
 'boost-db':{type:'string',default:'0'},
 'win-ms':{type:'string',default:'0'},'mac-ms':{type:'string',default:'0'},
 'win-gain':{type:'string',default:'0.72'},'mac-gain':{type:'string',default:'0.2'}
}})
function setting(key,min,max){
 const n=Number(args[key])
 if(!Number.isFinite(n)||n<min||n>max)throw Error('Invalid '+key)
 return n
}
async function idle(){
 const res=await fetch(new URL('/api/state',env.ZAITING_TEST_HOME),{redirect:'error',signal:AbortSignal.timeout(2500)})
 if(!res.ok)throw Error('Cannot verify home playback')
 const s=await res.json()
 if(s.demo||s.setup||s.pairOnly||s.group||!s.multiroom||s.rooms?.length!==2||
    s.rooms.some(r=>r.player?.playing!==false||r.player.busy||!(/^[a-f0-9]{16}$/.test(r.id))))
  throw Error('Test requires two idle bound speakers and no active group')
 return s.rooms.map(d=>d.id).sort().join(',')
}
async function run(peers){
 const audio=signal(args.signal,Number(args.seconds),setting('boost-db',0,4))
 const ids=args.four?await idle():null
 if(closing)throw Error('Test interrupted before startup')
 if(!env.ZAITING_TEST_OUTPUT||!env.ZAITING_TEST_WIN)throw Error('Specify Windows executable and device')
 const w=worker(env.ZAITING_TEST_WIN,[env.ZAITING_TEST_OUTPUT],'Win')
 peers.push(w)
 const m=macOutput(env.ZAITING_SSH)
 peers.push(m)
 const outputs=[w,m]
 const x=args.four?macSender(env.ZAITING_SSH,env.ZAITING_TEST_SENDER):null
 if(x)peers.push(x)
 w.advance=setting('win-ms',-250,250)*1000
 m.advance=setting('mac-ms',-250,250)*1000
 const [win,mac]=await Promise.all([
  loadAudio(w,audio.win,setting('win-gain',0,1)),loadAudio(m,audio.mac,setting('mac-gain',0,1)),
  x&&(async()=>{
   if(!(await x.read(30000)).boot)throw Error('Sender boot failed')
   x.send('prepare '+ids+' '+audio.aac.length+'\n')
   x.send(audio.aac)
   if(!(await x.read(18000)).ready)throw Error('Sender preparation failed')
  })()
 ])
 if(args.signal!=='silent'&&(win.muted===1||mac.muted===1||win.volume===0||mac.volume===0))
    throw Error('An output is muted; volume left unchanged')
 const timing=await Promise.all(peers.map(p=>align(p,12)))
 console.log('ready',JSON.stringify({win,mac,rttUs:timing.map(t=>t.rtt),spreadUs:timing.map(t=>t.spread)}))
 if(x&&ids!==await idle())throw Error('Speaker selection changed')
 let current=x?await x.call('start',25000):null
 const start=x?sharedEpoch(current,x.offset):now()+850000
 console.log('start',JSON.stringify({aheadUs:start-now(),speakers:current?.receivers}))
 await arm(outputs,start)
 const duration=audio.frames*1e6/48000
 let epoch=start, sample=0, worst=0,maxSkew=0, reportAt=0, nextSync=now()+1900000
 let stats,lastFrames=0, stalled=0, recheck=now()+1800000
 do{
  await sleep(130)
  if(now()>=recheck&&x){
   if(await idle()!==ids)throw Error('Home playback changed')
   recheck=now()+2400000
  }
  if(now()>=nextSync){
   await Promise.all(peers.map(p=>align(p,6)))
   nextSync=now()+2200000
  }
  if(x){
   current=await x.call('stats')
   epoch=sharedEpoch(current,x.offset)
   const [a,b]=current.receivers
   if(a.written===lastFrames)stalled++
   else stalled=0
   if(stalled>4)throw Error('MiPlay stream stalled')
   lastFrames=a.written
   maxSkew=Math.max(maxSkew,Math.abs(a.written-b.written))
   if(Math.abs(epoch-start)>80000)throw Error('MiPlay clock jumped')
  }
  await arm(outputs,epoch)
  stats=await Promise.all(outputs.map(p=>p.call('stats')))
  for(const s of stats){
   if(s.head-s.time < -50000 || s.head-s.time>500000)throw Error('Desktop clock stopped')
  }
  sample++
  worst=Math.max(worst,Math.abs(stats[0].error-stats[1].error))
  if(now()>reportAt){
   console.log('progress',JSON.stringify({atMs:Math.round((now()-epoch)/1000),
    written:current?.receivers.map(r=>r.written),shiftUs:epoch-start,
    phaseUs:stats.map(s=>s.error),gaps:stats.map(s=>s.gaps)}))
   reportAt=now()+5000000
  }
 }while(now()<epoch+duration+350000)
 const desktop=stats.map((s,i)=>({peakUs:s.peak,signalFrames:s.signals,buffers:s.buffers,
  firstMs:s.first?Math.round((s.first-outputs[i].anchor)/1000):null,
  gaps:s.gaps,xruns:s.xruns,jumps:s.jumps}))
 const stable=desktop.every(d=>d.buffers>15&&!d.jumps&&!d.xruns&&!d.gaps&&
  (args.signal==='silent'?d.signalFrames===0:d.signalFrames>0))
 console.log('summary',JSON.stringify({stable,sample,worstPhaseDifferenceUs:worst,maxFrameDifference:maxSkew,
  win:desktop[0],mac:desktop[1],receivers:current?.receivers.map(({written,timers,volume})=>({written,timers,volume}))}))
 if(!stable)process.exitCode=2
}
const peers=[]
let closing
function close(){
 return closing??=Promise.all(peers.map(p=>p.close())).then(codes=>{
  if(codes.some(c=>c!==0))process.exitCode=1
  console.log('closed',JSON.stringify(codes))
 })
}
function interrupt(){process.exitCode=1;void close()}
process.once('SIGINT',interrupt)
process.once('SIGTERM',interrupt)
try{await run(peers)}
catch(err){console.error('Lab stopped:',err.message);process.exitCode=1}
finally{await close()}
