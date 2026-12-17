export const phases=['input','music','send','output']
export const states={pending:'进行中',ok:'已完成',warn:'有重试',pass:'未接管',error:'失败',off:'未经过'}
export const atTime=ts=>new Date(ts).toLocaleTimeString('zh-CN',{hour12:false,hour:'2-digit',minute:'2-digit',second:'2-digit'})
export const prettyMS=ms=>ms>=1000?(ms/1000).toFixed(2)+' 秒':Math.round(ms)+' ms'
export const elapsed=ms=>ms<1000?'+'+ms+'ms':'+'+(ms/1000).toFixed(2)+'s'
const statusRank={ok:1,pass:2,warn:3,pending:4,error:5}

// A handoff can finish with successful speaker cleanup. Link back to the
// actual blocker, not to the last housekeeping step or an earlier retry.
export function issueFor({steps,state,error}){
 if(state!=='error'&&state!=='pass')return
 let index=steps.findLastIndex(s=>s.state==='error')
 if(state==='pass'){
  index=steps.findLastIndex(s=>s.label==='已取消点歌')
  if(index<0)index=steps.findLastIndex(s=>s.phase==='music'&&s.state==='warn'&&/整曲|试听/.test(s.detail))
  if(index<0)index=steps.findLastIndex(s=>s.state==='warn'&&s.label!=='小爱系统声音')
 }
 if(index<0)index=steps.length-1
 const step=steps[index]
 if(!step)return
 return {index,label:step.label,detail:error||step.detail||states[state]}
}

// Both the overview and the list must reflect the selected point in time.
// Never show a later failure or a successful retry when scrubbing the past.
export function frame(run,at=run.ms){
 const ms=Math.min(run.ms,Math.max(0,at))
 const done=ms>=run.ms
 const steps=[]
 const groups={}
 for(const original of run.steps){
  if(original.at>ms)break
  const step={...original}
  if(!done&&step.at+step.ms>ms){
   step.state='pending'
   step.ms=ms-step.at
   step.detail=''
  }
  steps.push(step)
  const g=groups[step.phase]??={ms:0,state:'ok',index:steps.length-1}
  g.ms+=step.ms
  if(statusRank[step.state]>statusRank[g.state]){g.state=step.state;g.index=steps.length-1}
 }
 return {ms,steps,groups,state:done?run.state:'pending',error:done?run.error:''}
}
