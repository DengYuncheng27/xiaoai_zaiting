import {choose} from './choices.js'
import {$,esc,api,panel,sheet} from './ui.js'
import {icon,outputIcon} from './icons.js'
import {voiceLabel} from './format.js'
import {phases,frame,prettyMS,elapsed,states,atTime,issueFor} from './flow.js'

const runLabel=r=>r.heard||r.action+(r.title?' · '+r.title:'')
const runName=r=>atTime(r.when)+'　'+r.action+(r.title?' · '+r.title:'')+'　'+states[r.state]
function nodes(room,run,groups,demo){
 const names=[run.origin,demo?'示例曲库':'音乐平台',room.local?'读取音频':'推送',room.name]
 const icons=[run.origin==='自动续播'?'clock':run.origin==='网页'?'device':'speech','note','pulse',outputIcon(room)]
 return phases.map((phase,i)=>{
  const g=groups[phase]
  const state=g?.state||'off'
  const name=esc(names[i])
  return '<button class="flow-node" data-state="'+state+'" '+(g?'data-row="'+g.index+'"':'disabled')+
   ' title="'+name+' · '+states[state]+'"><span>'+icon(icons[i],22)+'</span><b class="one-line">'+name+'</b><small>'+
   (state==='error'?'失败':state==='pending'?'进行中':g?prettyMS(g.ms):'—')+'</small></button>'
 }).join('')
}
function rows(f,run){
 const max=Math.max(1,...run.steps.map(s=>s.ms))
 return f.steps.map((step,i)=>{
  const label=esc(step.label)
  const extra=step.detail?'<small>'+esc(step.detail)+'</small>':''
  const desc=step.state==='warn'?'注意':states[step.state]
  return '<li class="trace-step" data-state="'+step.state+'"><time title="开始于第 '+step.at+' 毫秒">'+elapsed(step.at)+'</time>'+
   '<span class="event-dot" aria-label="'+desc+'">'+(step.state==='warn'||step.state==='error'?'!':'')+'</span>'+
   '<div><b>'+label+'</b>'+extra+'</div><span class="event-bar" aria-hidden="true"><i style="width:'+100*step.ms/max+'%"></i></span>'+
   '<time>'+prettyMS(step.ms)+'</time></li>'
 }).join('')
}

export function diagnostics(rooms,selected,demo=false,target=null){
 let room=selected
 let timer,raf,request,stopped=false,history=[],run,live=true,cursor=null
 const tabs=rooms.map((d,i)=>'<button data-target="'+i+'">'+icon(outputIcon(d),16)+'<span class="one-line">'+esc(d.name)+'</span></button>').join('')
 panel('播放诊断','<div class="trace-toolbar"><div class="trace-targets" role="group" aria-label="查看设备记录">'+tabs+'</div>'+
  '<button id="follow" title="跟随最新记录">实时</button></div>'+
  '<p class="empty" id="trace-empty">正在读取…</p><div id="trace-main" hidden>'+
  '<button id="past-runs" class="choice-field" aria-haspopup="menu" aria-expanded="false" aria-label="最近的操作"><span></span>'+icon('down',17)+'</button>'+
  '<section class="flow-box"><div id="trace-heard" hidden>'+icon('speech',18)+'<span>小爱听到</span><bdi></bdi></div>'+
  '<div class="trace-heading"><div><strong class="one-line"></strong><small class="one-line"></small></div>'+
  '<b id="outcome"></b></div><div class="flow-nodes"></div>'+
  '<div class="replay-bar"><button id="replay"></button><input id="event-time" aria-label="回看操作过程" type="range" min="0" step="1"><time></time></div></section>'+
  '<button id="run-issue" hidden><span></span>'+icon('down',16)+'</button><ol id="trace-steps"></ol></div>'+
  '<div class="trace-foot"></div>',()=>{
   stopped=true;stop();clearTimeout(timer);request?.abort()
   sheet.classList.remove('diagnosis')
  })
 sheet.classList.add('diagnosis')
 const body=$('#trace-main'),empty=$('#trace-empty'),menu=$('#past-runs'),follow=$('#follow')
 const play=$('#replay'),slider=$('#event-time'),title=$('.trace-heading strong'),by=$('.trace-heading small')
 const issue=$('#run-issue'),list=$('#trace-steps'),result=$('#outcome'),flow=$('.flow-nodes'),readout=$('.replay-bar time')
 const labelPlay=()=>{
  const label=raf?'暂停回看':cursor!==null&&cursor<run.ms?'继续回看':'回看过程'
  play.innerHTML=icon(raf?'pause':'play',14)+label
  play.title=label+'，不会播放音乐'
 }
 function showMode(){
  follow.setAttribute('aria-pressed',String(live))
  follow.textContent=live?'实时':'回到实时'
 }
 function stop(){
  cancelAnimationFrame(raf)
  raf=0
 }
 function draw(){
  if(!run)return
  const f=frame(run,cursor??run.ms)
  const retried=f.steps.some(s=>s.state==='warn')
  const final=f.state==='ok'&&retried?'完成 · 有提醒':states[f.state]
  result.textContent=final+' · '+prettyMS(f.ms)
  result.dataset.state=f.state==='ok'&&retried?'warn':f.state
  flow.innerHTML=nodes(room,run,f.groups,demo)
  const problem=issueFor(f)
  issue.hidden=!problem
  if(problem){
   issue.dataset.row=problem.index
   issue.dataset.state=f.state==='pass'?'warn':'error'
   $('span',issue).textContent=problem.label+' · '+problem.detail
  }
  list.innerHTML=rows(f,run)
  slider.value=f.ms
  slider.style.setProperty('--progress',(run.ms?f.ms/run.ms*100:100)+'%')
  slider.setAttribute('aria-valuetext',prettyMS(f.ms))
  readout.textContent=f.ms<1000?prettyMS(f.ms):(f.ms/1000).toFixed(2)+'s'
 }

 function show(record){
  run=record
  list.style.minHeight=''
  body.hidden=!run
  empty.hidden=!!run
  if(!run){
   empty.textContent=room.local?'这个网页还没有播放操作。选「此浏览器」点一首歌后，就能在这里看到过程。':
    room.members?'这个组合还没有播放记录。点一首歌后，就能在这里看到播放过程。':
    room.output?'选择这台电脑扬声器播放一首歌，就能看到播放过程。':
    (room.voice?'还没有收到新的点歌或播放操作。':'这台音箱还没在「在听」开启小爱点歌。')+'通过「在听」网页播放一次后，就能在这里看到过程。'
   return
  }
  $('span',menu).textContent=runName(run)
  menu.setAttribute('aria-label','最近的操作，'+runName(run))
  $('#trace-heard').hidden=!run.heard
  $('#trace-heard bdi').textContent=run.heard||''
  title.textContent=run.title||run.action
  by.textContent=[...new Set([run.artist,run.title?run.action:'',run.origin].filter(Boolean))].join(' · ')
  slider.max=Math.max(1,run.ms)
  play.disabled=slider.disabled=run.state==='pending'||!run.ms
  labelPlay();draw()
 }
 function reset(pin=null){
  stop();clearTimeout(timer);request?.abort()
  target=pin
  cursor=null;live=true;showMode()
  for(const b of sheet.querySelectorAll('[data-target]'))b.setAttribute('aria-pressed',String(rooms[+b.dataset.target]===room))
  const active=$('.trace-targets [aria-pressed=true]')
  if(active)active.parentElement.scrollLeft=active.offsetLeft-active.parentElement.offsetLeft
  const label=room.local?'当前标签页':room.output?voiceLabel(room,demo):[room.hardware,voiceLabel(room,demo)].filter(Boolean).join(' · ')
  $('.trace-foot').textContent=label+'　仅保留最近 12 次操作，回看不会出声。'
  body.hidden=true;empty.hidden=false;empty.textContent='正在读取…'
  history=[];$('span',menu).textContent=''
  poll()
 }
 async function poll(){
  if(stopped||!live)return
  const signal=(request=new AbortController()).signal
  try{
   const items=room.local?room.trace.read():(await api('diagnostics?room='+encodeURIComponent(room.id),undefined,signal)).runs
   if(stopped||signal.aborted||!live)return
   if(target){
    // Another user may already have changed playback. Follow just this
    // request up to its final state, even across a newer web operation.
    history=items
    const item=history.find(r=>r.id===target.id&&r.when===target.when)
    show(item)
    if(!item)empty.textContent='这条记录已过期，点「回到实时」查看最新操作。'
    if(item?.state!=='pending')freeze()
   }else if(!history.length||history[0].id!==items[0]?.id||history[0]?.when!==items[0]?.when||history[0].state==='pending'||items[0]?.state==='pending'||body.hidden){
    history=items
    show(history[0])
   }
  }catch(err){
   if(stopped||signal.aborted||!live)return
   empty.hidden=false;body.hidden=true
   empty.textContent=err.message+'，正在重试…'
  }
  if(!stopped&&!signal.aborted&&live)timer=setTimeout(poll,room.local?500:1100)
 }
 function freeze(){
  if(!list.style.minHeight)list.style.minHeight=list.offsetHeight+'px'
  stop();live=false;showMode();clearTimeout(timer);request?.abort()
 }
 $('.trace-targets').onclick=e=>{
  const b=e.target.closest('[data-target]')
  if(b){room=rooms[+b.dataset.target];reset()}
 }
 follow.onclick=()=>reset()
 menu.onclick=()=>choose(menu,history.map(r=>({key:String(r.id),label:runLabel(r),hint:atTime(r.when)+' · '+r.origin+' · '+states[r.state]})),String(run.id),id=>{
  const item=history.find(r=>r.id===+id)
  if(!item||item.state==='pending'){reset(item);return}
  freeze();cursor=null;show(item)
 },{wide:true})
 slider.oninput=()=>{
  freeze();cursor=+slider.value;labelPlay();draw()
 }
 play.onclick=()=>{
  const paused=!!raf
  freeze()
  if(paused){labelPlay();return}
  const start=performance.now(),from=cursor!==null&&cursor<run.ms?cursor:0
  // Short operations play in slow motion, so a quick lookup is still readable.
  const duration=Math.min(16000,Math.max(1800,run.ms))
  let last=0
  const tick=t=>{
   if(t-last>=60){
    last=t
    cursor=Math.min(run.ms,from+Math.round((t-start)*run.ms/duration))
    draw()
   }
   if(cursor===run.ms){stop();labelPlay();return}
   raf=requestAnimationFrame(tick)
  }
  cursor=from;raf=requestAnimationFrame(tick);labelPlay()
 }
 flow.onclick=issue.onclick=e=>{
  const b=e.target.closest('[data-row]')
  if(!b)return
  const li=list.children[+b.dataset.row]
  if(!li)return
  li.scrollIntoView({block:'nearest'})
  li.classList.add('highlight')
 }
 reset(target)
}
