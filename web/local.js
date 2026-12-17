import {api} from './ui.js'
import {modes} from './modes.js'
import {blank,change,collection,extend,upgrade,autoNext,cycling,canGoBack,mixing,tuneMix,refill} from './local-queue.js'
import {BrowserTrace} from './trace.js'
import {primary,platforms,currentChanged} from './platforms.js'

// Audio, queue and time belong to this tab. Only the short-lived access path
// is assigned to audio.src. It is never written into the saved queue.
export class LocalPlayer{
 id='local'
 name='此浏览器'
 local=true
 hardware='浏览器'
 trace=new BrowserTrace()
 tab=Array.from(crypto.getRandomValues(new Uint8Array(12)),b=>b.toString(16).padStart(2,'0')).join('')
 q=blank()
 histories={}
 at=0
 busy=''
 problem=''
 ended=false
 buffering=false
 active=false
 lastWrite=0
 destroyed=false
 constructor(state,paint){
  this.paint=paint
  this.demo=state.demo
  this.state=state
  this.key='zaiting:local:'+state.user.id+':queue'
  const audio=this.audio=new Audio()
  audio.preload='auto'
  try{audio.volume=.55}catch{}
  this.canSetVolume=Math.abs(audio.volume-.55)<.01
  try{
   const oldKey='zaiting:local:'+state.user.id+':'+(state.music.linked_ms||0)
   const saved=JSON.parse(sessionStorage.getItem(this.key)||(!state.profile||state.profile.id==='home'?sessionStorage.getItem(oldKey):null))
   if(saved?.q?.current?.song && Array.isArray(saved.q.next)&&Array.isArray(saved.q.history)){
    this.q=upgrade(saved.q)
    this.at=saved.at||0
    this.ended=!!saved.ended
    this.histories=saved.histories||{home:saved.recent||[]}
    if(!saved.histories){
     for(const it of [this.q.current,...this.q.history,...this.q.next,...this.q.base]){
      Object.assign(it,this.binding(it.song.provider))
     }
     if(this.q.dailyFor)this.q.dailyFor=this.binding()
     sessionStorage.removeItem(oldKey)
    }
    audio.volume=saved.volume??.55
   }
  }catch{}
  const changed=()=>{if(!this.destroyed)this.paint()}
  audio.onplaying=()=>{
   if(this.loading||this.destroyed)return
   this.active=true;this.buffering=false;this.problem='';this.ended=false
   this.save();changed()
  }
  audio.onwaiting=()=>{this.buffering=true;changed()}
  audio.onpause=()=>{this.active=false;this.buffering=false;this.save();changed()}
  audio.onvolumechange=()=>{this.save();changed()}
  audio.onloadedmetadata=()=>{
   if(!this.loading&&Number.isFinite(audio.duration)&&audio.duration>0){
    this.q.current.song.duration=Math.round(audio.duration*1000)
    changed()
   }
  }
  audio.ontimeupdate=()=>{
   if(!this.loading&&audio.readyState>0&&!audio.seeking)this.at=Math.round(audio.currentTime*1000)
   if(Date.now()-this.lastWrite>=4000)this.save()
  }
  audio.onended=()=>{
   this.active=false;this.ended=true;this.buffering=false
   this.save();changed()
   if(this.destroyed||!autoNext(this.q))return
   if(this.busy){this.advancePending=true;return}
   this.act({kind:this.q.mode==='one'?'resume':'next'},true).catch(()=>{})
  }
  audio.onerror=()=>{
   if(this.destroyed||this.busy||!audio.getAttribute('src'))return
   this.active=false;this.buffering=false;this.problem='本机音频连接中断，按播放重新加载'
   const entry=this.trace.begin({kind:'resume'},true)
   entry.song(this.q.current.song);entry.step('output','浏览器读取音频');entry.end(this.problem)
   changed()
  }
  this.onHide=()=>this.save()
  window.addEventListener('pagehide',this.onHide)
 }
 get owner(){return this.state.profile?.id||'home'}
 get recent(){return this.histories[this.owner]||[]}
 binding(platform){
  const account=platform?platforms(this.state).find(p=>p.id===platform):primary(this.state)
  return {owner:this.owner,provider:account?.id||platform||'',linked_ms:account?.linked_ms||0}
 }
 sync(state){
  const prev=this.state
  this.state=state
  if(prev.profile?.id!==state.profile?.id){
   this.trace=new BrowserTrace()
   return
  }
  // A deliberate account replacement revokes this identity's current
  // clip. Switching the active library never touches the audio element.
  if(!platforms(prev).some(p=>currentChanged(prev,state,{provider:p.id})))return
  this.histories[this.owner]=this.recent.filter(song=>!currentChanged(prev,state,song))
  if(this.q.current.owner===this.owner&&currentChanged(prev,state,this.q.current.song)){
   this.audio.pause()
   this.audio.removeAttribute('src')
   this.audio.load()
   this.active=this.buffering=false
   this.at=0
   this.requestAt=undefined
   // Keep the queue. Other listeners' tracks still have valid bindings.
  }
  this.save()
 }
 get player(){
  const q=this.q
  return {
   current:q.current,playing:this.active&&!this.audio.paused,
   mixProvider:mixing(q)?q.base[0].song.provider||'netease':'',
   position:!this.loading&&this.audio.readyState>0&&!this.audio.seeking?Math.round(this.audio.currentTime*1000):this.at,
   ended:this.ended,mode:q.mode,cycles:cycling(q)||mixing(q),next:q.next.length,hasPrevious:canGoBack(q),revision:q.revision,
   volume:this.audio.muted?0:Math.round(this.audio.volume*100),dailyAfter:q.dailyFor,
   finish:q.finish,busy:this.busy,buffering:this.buffering,problem:this.problem
  }
 }
 save(){
  if(this.destroyed)return
  this.lastWrite=Date.now()
  try{sessionStorage.setItem(this.key,JSON.stringify({q:this.q,histories:this.histories,at:this.at,ended:this.ended,volume:this.audio.volume}))}catch{}
 }
 dispose(){
  this.destroyed=true
  window.removeEventListener('pagehide',this.onHide)
  this.audio.pause();this.audio.removeAttribute('src');this.audio.load()
  try{sessionStorage.removeItem(this.key)}catch{}
 }
 async list(source,query='',binding=this.binding()){
  const {owner,provider,linked_ms}=binding
  const list=await api('library?'+new URLSearchParams({source,query,provider,linked_ms}),undefined,undefined,owner)
  return {...list,binding}
 }
 async mix(log,binding){
  const {owner,provider,linked_ms}=binding
  const recent=(this.histories[owner]||[]).slice(0,50).map(s=>s.id)
  const {list}=await this.request(log,'mix',{provider,recent,linked_ms},owner)
  return {...list,binding}
 }
 async request(log,path,body,owner=this.owner){
  try{
   const data=await api('local/'+path,body,undefined,owner)
   log.server(data.steps)
   return data
  }catch(err){
   log.server(err.steps)
   throw err
  }
 }
 async act(action,auto=false){
  if(this.busy||this.destroyed)throw new Error('本机正在处理上一次操作')
  this.busy=action.kind;this.problem='';this.paint()
  const issued=Date.now()
  const log=this.trace.begin(action,auto)
  try{
   const a=action.kind==='speak'?
    (log.step('input','解析文字点歌'),(await this.request(log,'interpret',{phrase:action.query})).action):action
   await this.perform(a,log,issued)
   log.end()
   this.save()
  }catch(e){
   const message=e.name==='NotAllowedError'?'浏览器需要你点一下播放，请再按一次播放键':
    e.name==='NotSupportedError'||e.name==='AbortError'?'浏览器无法读取这首歌，请重新播放':e.message
   this.problem=message||'本机播放失败'
   this.buffering=false
   log.end(this.problem)
   throw new Error(this.problem)
  }finally{
   this.busy=''
   if(!this.destroyed)this.paint()
   if(this.advancePending){
    this.advancePending=false
    if(this.ended&&autoNext(this.q))this.act({kind:this.q.mode==='one'?'resume':'next'},true).catch(()=>{})
   }
  }
 }
 async perform(a,log,issued){
  let q=this.q,request=null
  const audio=this.audio
  if(a.revision&&q.revision!==a.revision)throw new Error('队列已变化，请重新选择')
  if(!q.current.song.id&&!['play','only','enqueue','start','volume','mode'].includes(a.kind))throw new Error('请先点一首歌')
  log.song(q.current.song)
  if(a.kind==='volume'){
   log.step('output','调整本机播放器音量')
   if(!this.canSetVolume)throw new Error('请用本机音量键调节')
   audio.volume=Math.max(0,Math.min(1,a.value/100))
   audio.muted=false;return
  }
  if(a.kind==='pause'||a.kind==='stop'){
   log.step('output',a.kind==='stop'?'停止本机播放':'暂停本机播放')
   audio.pause();this.active=false
   if(a.kind==='stop'){this.at=0;this.ended=false;if(audio.readyState)audio.currentTime=0}
   else this.at=this.player.position
   return
  }
  if(a.kind==='seek'){
   log.step('output','定位本机音频',Math.round(a.value/1000)+' 秒')
   if(!Number.isFinite(a.value)||a.value<0||a.value>=q.current.song.duration)throw new Error('无效的跳转位置')
   this.ended=false
   if(!audio.readyState){this.at=a.value;return}
   if(Math.abs(audio.currentTime*1000-a.value)>25){
    await waitEvent(audio,'seeked',()=>{audio.currentTime=a.value/1000})
   }
   this.at=Math.round(audio.currentTime*1000)
   return
  }
  if(a.kind==='resume'){
   const ms=this.ended?0:this.at
   if(audio.getAttribute('src')&&!audio.error&&Date.now()-this.prepared<18*60*1000){
    log.step('output','继续本机播放')
    if(this.ended)audio.currentTime=0
    await this.confirm()
    return
   }
   return this.load(q,ms,log,false)
  }
  if(a.kind==='start'){
   log.step('music',this.demo?'读取示例列表':'读取平台列表')
   const binding=this.binding(a.provider)
   const list=a.source==='mix'?await this.mix(log,binding):await this.list(a.source,a.query,binding)
   log.step('input','建立播放队列',(list.songs?.length||0)+' 首')
   const start=!list.mix?.length&&q.mode==='shuffle'&&!a.picked&&!a.value?Math.floor(Math.random()*(list.songs?.length||0)):a.value
   q=collection(list,start,q.mode)
  }else if(['play','only','enqueue'].includes(a.kind)){
   if(!a.song)log.step('music','读取歌曲详情')
   const binding=this.binding(a.song?.provider||a.provider||(a.query?.includes(':')?a.query.split(':')[0]:'netease'))
   const song=a.song||(await this.list('song',a.query,binding)).songs?.[0]
   if(!song)throw new Error('没有找到歌曲')
   log.song(song)
   if(this.ended&&a.kind==='enqueue')a={...a,kind:'play'}
   if(a.kind!=='enqueue'||!q.current.song.id){
    const age=issued-this.requestAt
    const correcting=q.current.inserted&&q.current.owner===binding.owner&&!this.ended&&age>=0&&age<=15000
    request={correcting:!!correcting}
    a={...a,...request}
   }
   q=change(q,{...a,binding},song)
   log.step('input',request?.correcting?'纠正临时点歌':'更新播放队列')
  }else{
   if(a.kind==='mode')log.step('input','切换播放模式',modes[a.query])
   if(a.kind==='next')q=tuneMix(q,this.player.playing&&this.player.position<45000)
   if(a.kind==='next'&&!q.next.length&&mixing(q)&&!cycling(q)){
    log.step('music','接着随便听听')
    const {owner,provider,linked_ms}=q.base[0]
    q=refill(q,await this.mix(log,{owner,provider,linked_ms}))
   }else{
    if(a.kind==='next'&&!q.next.length&&q.dailyFor&&!cycling(q)){
     log.step('music','衔接每日推荐')
     q=extend(q,await this.list('daily','',q.dailyFor))
    }
    q=change(q,a)
   }
  }
  q.revision=this.q.revision+1
  if(q.current===this.q.current){this.q=q;return}
  await this.load(q,0,log,['start','next'].includes(a.kind),request)
 }
 async load(q,ms,log,skip,request){
  let src
  for(let i=0;;i++){
   const song=q.current.song
   log.song(song)
   log.step('music',this.demo?'准备静音音频':'请求音频')
   try{src=(await this.request(log,'prepare',{id:song.id,tab:this.tab,linked_ms:q.current.linked_ms},q.current.owner)).path;break}
   catch(err){
    if(err.status!==422||!skip||i>=4||!q.next.length)throw err
    log.warn('跳过不可播曲目 · '+err.message)
    q={...q,current:q.next[0],next:q.next.slice(1)}
   }
  }
  if(this.destroyed)return
  log.step('send','浏览器读取音频')
  const audio=this.audio
  // Keep the saved queue and recent plays intact until this audio can play.
  // If a bad stream has displaced the old URL, resume from its saved position.
  this.at=this.player.position
  this.loading=true
  this.active=false
  const ready=()=>log.step('output','等待浏览器开始播放')
  try{
   audio.pause()
   audio.src=src
   audio.addEventListener('canplay',ready,{once:true})
   if(ms>0){
    if(audio.readyState===0)await waitEvent(audio,'loadedmetadata',()=>audio.load())
    audio.currentTime=ms/1000
   }
   await this.confirm()
   if(this.destroyed)return
   if(q!==this.q){
    const song=q.current.song
    const owner=q.current.owner
    const prior=request?.correcting?this.beforeRequest:this.histories[owner]||[]
    this.beforeRequest=request?prior:null
    this.requestAt=request?Date.now():undefined
    this.histories[owner]=[song,...prior.filter(s=>s.id!==song.id)].slice(0,50)
   }
   this.q=q;this.at=ms;this.ended=false;this.buffering=false;this.active=true
   this.prepared=Date.now()
   if(Number.isFinite(audio.duration)&&audio.duration>0)q.current.song.duration=Math.round(audio.duration*1000)
   log.step('output','浏览器确认播放','进度来自本机音频时钟')
  }catch(err){
   audio.pause()
   audio.removeAttribute('src')
   audio.load()
   throw err
  }finally{
   this.loading=false
   audio.removeEventListener('canplay',ready)
  }
 }
 async confirm(){
  const audio=this.audio
  let timer
  try{
   await Promise.race([audio.play(),new Promise((_,reject)=>{
    timer=setTimeout(()=>{audio.pause();reject(new Error('本机加载超时，按播放重试'))},23000)
   })])
  }finally{clearTimeout(timer)}
 }
}
function waitEvent(audio,name,trigger){
 return new Promise((resolve,reject)=>{
  const finish=err=>{
   clearTimeout(timer)
   audio.removeEventListener(name,ok);audio.removeEventListener('error',fail)
   if(err)reject(err);else resolve()
  }
  const ok=()=>finish(),fail=()=>finish(new Error('本机读取音频失败，请重试'))
  const timer=setTimeout(fail,12500)
  audio.addEventListener(name,ok)
  audio.addEventListener('error',fail)
  try{trigger()}catch{fail()}
 })
}
