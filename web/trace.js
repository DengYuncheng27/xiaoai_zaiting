const names={mode:'播放模式',start:'播放列表',only:'只播一首',play:'立即插播',speak:'文字点歌',enqueue:'下一首播放',previous:'上一首',next:'下一首',pause:'暂停',stop:'停止',resume:'继续播放',volume:'调节音量',seek:'跳转进度',finish:'设置播完停止',jump:'跳到指定歌曲',remove:'移出队列'}
export class BrowserTrace{
 serial=0
 entries=[]
 begin(a,auto){
  const origin=auto?'自动续播':a.kind==='speak'?'文字点歌':'网页'
  const from={mix:'随便听听',daily:'每日推荐',liked:'我喜欢的音乐',artist:'歌手热门歌曲',playlist:'我的歌单'}
  const action=a.kind==='start'&&from[a.source]?from[a.source]:names[a.kind]||'播放'
  const started=performance.now()
  const run={id:++this.serial,when:Date.now(),origin,action,state:'pending',ms:0,steps:[]}
  this.entries.unshift(run)
  this.entries.length=Math.min(this.entries.length,12)
  const update=state=>{
   run.ms=Math.max(run.ms,Math.round(performance.now()-started))
   const last=run.steps.at(-1)
   if(!last)return
   last.ms=run.ms-last.at
   if(last.state==='pending')last.state=state
  }
  const step=(phase,label,detail='')=>{
   update('ok')
   run.steps.push({phase,label,detail,at:run.ms,ms:0,state:'pending'})
  }
  step('input','收到请求')
  return {
   step,
   server(steps){
    if(!steps?.length)return
    const prev=run.steps.at(-1)
    const tail=steps.at(-1)
    // Place the measured backend portion inside this request. The remaining
    // time belongs to the browser request, including the network round trip.
    const now=Math.round(performance.now()-started)
    const first=steps[0].at
    const start=Math.max(prev.at,now-(tail.at+tail.ms-first))
    prev.ms=start-prev.at
    prev.state='ok'
    for(const s of steps)run.steps.push({...s,at:start+s.at-first})
    run.ms=start+tail.at+tail.ms-first
   },
   song(s){run.title=s?.title||'';run.artist=s?.artist||''},
   warn(message){Object.assign(run.steps.at(-1),{state:'warn',detail:message})},
   end(error=''){
    run.state=error?'error':'ok'
    run.error=error
    update(run.state)
   }
  }
 }
 read(){
  return this.entries.map(r=>{
   if(r.state!=='pending')return r
   const ms=Math.max(0,Date.now()-r.when)
   const steps=r.steps.map(s=>s.state==='pending'?{...s,ms:ms-s.at}:s)
   return {...r,ms,steps}
  })
 }
}
