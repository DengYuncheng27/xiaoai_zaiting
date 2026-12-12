export const phases=['input','music','send','output']
export const prettyMS=ms=>ms>=1000?(ms/1000).toFixed(2)+' 秒':Math.round(ms)+' ms'
export const elapsed=ms=>ms<1000?'+'+ms+'ms':'+'+(ms/1000).toFixed(2)+'s'
const statusRank={ok:1,pass:2,warn:3,pending:4,error:5}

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
