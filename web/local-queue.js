// A browser session has its own queue and native clock. This pure reducer
// mirrors the player queue rules without sending commands to any speaker.
export const blank=()=>({mode:'order',base:[],promoted:[],current:{song:{}},next:[],history:[],revision:0,finish:false,dailyFor:false})
export const cycling=q=>!!q.base?.length&&q.mode!=='order'
export const mixing=q=>!!q.base?.[0]?.reason
export const autoNext=q=>!q.finish&&(q.mode==='one'||!!q.next.length||!!q.dailyFor||cycling(q)||mixing(q))
export const canGoBack=q=>q.history.length>0||cycling(q)&&q.base.length>1

export function upgrade(q){
 if(!q.mode)q.mode='order'
 if(!Array.isArray(q.promoted))q.promoted=[]
 if(!q.base){
  q.base=[]
  for(const it of [...q.history,q.current,...q.next]){
   if(!it.inserted&&it.song.id){it.slot=q.base.length+1;q.base.push(it)}
  }
 }
 if(q.base.length)q.dailyFor=false
 const requested=new Set(q.next.filter(it=>it.inserted).map(it=>it.song.id))
 if(q.current.inserted)requested.add(q.current.song.id)
 if(requested.size){
  const taken=new Set(q.promoted),booked=new Set()
  for(const it of q.base)if(requested.has(it.song.id))taken.add(it.song.id)
  q.promoted=[...taken]
  q.next=q.next.filter(it=>{
   if(!it.inserted)return !requested.has(it.song.id)
   if(booked.has(it.song.id))return false
   booked.add(it.song.id)
   return true
  })
 }
 return q
}
function mix(items,avoid){
 for(let i=items.length-1;i>0;i--){
  const j=Math.floor(Math.random()*(i+1))
  ;[items[i],items[j]]=[items[j],items[i]]
 }
 if(items[0]?.song.id===avoid){
  const i=items.findIndex(it=>it.song.id!==avoid)
  if(i>0)[items[i],items[0]]=[items[0],items[i]]
 }
 return items
}
function arrange(q){
 const pins=q.next.filter(t=>t.inserted)
 const reserved=new Set([...q.promoted,...pins.map(t=>t.song.id)])
 if(q.current.inserted)reserved.add(q.current.song.id)
 const anchor=q.current.slot||[...q.history].reverse().find(it=>it.slot)?.slot||q.anchor||0
 const rest=q.base.filter(it=>{
  if(it.slot===anchor||(q.mode!=='shuffle'&&it.slot<=anchor))return false
  return !reserved.has(it.song.id)
 })
 q.next=[...pins,...(q.mode==='shuffle'?mix(rest,q.current.song.id):rest)]
 return q
}

export function collection(list,start=0,mode='order'){
 if(!list.songs?.length)throw new Error('这里没有可以播放的歌曲')
 if(!list.songs[start])throw new Error('列表已更新，请重新选择')
 const items=list.songs.map((song,i)=>({song,slot:i+1,from:list.name,...list.mix?.[i],...list.binding}))
 if(mode==='shuffle'&&!list.mix?.length)return arrange({...blank(),base:items,mode,current:items[start]})
 return {...blank(),mode,base:items,current:items[start],history:items.slice(Math.max(0,start-50),start),next:items.slice(start+1)}
}
// Append a fresh batch only after the previous one has actually ended.
// Prior slots no longer refer to the active rotation.
export function refill(old,list){
 const next=collection(list)
 if(next.base.length===1&&old.current.song.id===next.current.song.id)throw new Error('暂时没有更多歌曲')
 next.history=[...old.history,old.current].slice(-50).map(item=>({...item,slot:0}))
 next.skippedPicks=old.skippedPicks
 return next
}
export function tuneMix(q,quick){
 if(!mixing(q)||q.mode!=='order'||!q.current.fresh)return q
 const skippedPicks=quick?(q.skippedPicks||0)+1:0
 if(skippedPicks<2)return {...q,skippedPicks}
 const next=q.next.slice(),i=next.findIndex(item=>item.fresh)
 let j=i
 while(i>=0&&j<i+2&&next[j+1]&&!next[j+1].fresh&&!next[j+1].inserted)j++
 if(j>i&&next[j+1]?.fresh)j--
 if(j===i)return {...q,skippedPicks}
 next.splice(j,0,...next.splice(i,1))
 return {...q,next,skippedPicks:0}
}
export function change(old,a,song){
 const q={...old,history:[...old.history],next:[...old.next]}
 const remember=()=>{
  if(q.current.slot)q.anchor=q.current.slot
  if(q.current.song.id)q.history=[...q.history,q.current].slice(-50)
 }
 const forward=()=>{
  if(!q.next.length&&cycling(q)){
   q.promoted=[]
   q.next=q.base.map(it=>({...it}))
   if(q.mode==='shuffle')mix(q.next,q.current.song.id)
   else if(q.current.inserted&&q.next.length>1&&q.next[0].song.id===q.current.song.id)q.next.shift()
  }
  if(!q.next.length)throw new Error('已经是最后一首')
  remember()
  q.current=q.next.shift()
  q.finish=false
 }
 switch(a.kind){
  case 'mode':
   if(!['order','one','shuffle','loop'].includes(a.query))throw new Error('不支持的播放模式')
   q.mode=a.query
   if(q.base?.length&&((old.mode==='shuffle')!==(q.mode==='shuffle')))arrange(q)
   break
  case 'enqueue': case 'only': case 'play': {
   const enqueue=a.kind==='enqueue'&&q.current.song.id
   const item={song,from:enqueue?'预约播放':'临时点歌',inserted:true,...a.binding}
   if(enqueue&&q.next.some(it=>it.inserted&&it.song.id===song.id))break
   if(!q.promoted.includes(song.id)&&q.base.some(it=>it.song.id===song.id))q.promoted=[...q.promoted,song.id]
   q.next=q.next.filter(it=>it.song.id!==song.id)
   if(enqueue){
    let i=0
    while(q.next[i]?.inserted)i++
    q.next.splice(i,0,item)
    q.finish=false
   }else{
    if(!a.correcting)remember()
    q.current=item
    q.finish=a.kind==='only'
    if(!q.base.length&&!q.next.length&&!q.finish&&!q.dailyFor)q.dailyFor=a.binding||true
   }
   break
  }
  case 'next':forward();break
  case 'previous':
   if(!q.history.length){
    if(!canGoBack(q))throw new Error('已经是第一首')
    q.current=q.base.at(q.current.slot===q.base.at(-1).slot?-2:-1);q.finish=false
    return arrange(q)
   }
   q.next.unshift(q.current)
   q.current=q.history.pop()
   q.finish=false
   break
  case 'finish':q.finish=!!a.value;break
  case 'jump':case 'remove':
   if(!q.next[a.value]||a.revision!==old.revision)throw new Error('队列已变化，请重新选择')
   if(a.kind==='remove'){
    const [{slot}]=q.next.splice(a.value,1)
    if(slot){
     q.base=q.base.filter(it=>it.slot!==slot)
     q.history=q.history.filter(it=>it.slot!==slot)
    }
   }
   else for(let j=0;j<=a.value;j++)forward()
   break
  default:throw new Error('不支持此操作')
 }
 return q
}
export function extend(q,daily){
 const heard=new Set([q.current.song.id,...q.history.filter(it=>it.inserted).map(it=>it.song.id)])
 const base=(daily.songs||[]).map((song,i)=>({song,slot:i+1,from:daily.name,...daily.binding}))
 const next=base.filter(it=>!heard.has(it.song.id))
 if(!next.length)throw new Error('今天没有更多推荐了')
 const promoted=base.filter(it=>heard.has(it.song.id)).map(it=>it.song.id)
 return {...q,base,promoted,anchor:0,next:q.mode==='shuffle'?mix(next,q.current.song.id):next,dailyFor:false}
}
