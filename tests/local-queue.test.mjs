import test from 'node:test'
import assert from 'node:assert/strict'
import {blank,collection,change,extend,upgrade,autoNext,mixing,refill,tuneMix} from '../web/local-queue.js'
import {frame,issueFor} from '../web/flow.js'
import {BrowserTrace} from '../web/trace.js'

test('voice issues point to the blocked step even after cleanup and later misses',()=>{
 const steps=[
  {phase:'input',label:'收到请求',state:'ok',at:0,ms:5},
  {phase:'music',label:'确认整曲权限',detail:'QQ 音乐 · 没有可用整曲',state:'warn',at:5,ms:610},
  {phase:'music',label:'尝试同歌手现场版',detail:'未匹配到歌曲',state:'warn',at:615,ms:300},
  {phase:'output',label:'小爱系统声音',detail:'已恢复扬声器',state:'ok',at:915,ms:5},
  {phase:'output',label:'未接管',state:'pass',at:920,ms:0}]
 const run={steps,state:'pass',ms:920}
 assert.equal(issueFor(frame(run,500)),undefined)
 assert.equal(issueFor(frame({...run,state:'ok'})),undefined)
 assert.deepEqual(issueFor(frame(run)),{index:1,label:'确认整曲权限',detail:'QQ 音乐 · 没有可用整曲'})
 steps[4].label='已取消点歌'
 assert.equal(issueFor(frame(run)).index,4)
 steps[2]={...steps[2],phase:'send',state:'error',label:'推送音频'}
 assert.deepEqual(issueFor(frame({...run,state:'error',error:'音箱未响应'})),{index:2,label:'推送音频',detail:'音箱未响应'})
})

const song=id=>({id,title:'歌'+id})
const list={name:'日推',songs:['a','b','c','d'].map(song)}
const ids=q=>[q.current,...q.next].map(it=>it.song.id)
test('browser requests keep the existing list with FIFO inserts',()=>{
 const old=collection(list)
 let q=change(old,{kind:'enqueue'},song('x'))
 q=change(q,{kind:'enqueue'},song('y'))
 q=change(q,{kind:'enqueue'},song('b'))
 assert.deepEqual(ids(q),['a','x','y','b','c','d'])
 q=change(q,{kind:'play'},song('x'))
 assert.deepEqual(ids(q),['x','y','b','c','d'])
 assert.deepEqual(ids(change(q,{kind:'previous'})),['a','x','y','b','c','d'])
 assert.deepEqual(ids(old),['a','b','c','d'])
})
test('temporary requests keep the original listener for daily continuation',()=>{
 const binding={owner:'a',provider:'netease',linked_ms:123}
 let q=change(blank(),{kind:'play',binding},song('c'))
 q=change(q,{kind:'play',binding:{...binding,owner:'b'}},song('x'))
 assert.equal(q.current.owner,'b')
 assert.deepEqual(q.dailyFor,binding)
 q=change(extend(q,{...list,binding:q.dailyFor}),{kind:'next'})
 assert.equal(q.current.owner,'a')
 assert.equal(q.current.linked_ms,123)
})
test('only, daily extension and restoring the playlist',()=>{
 let q=change(blank(),{kind:'play'},song('c'))
 assert.ok(q.dailyFor)
 q=change(extend(q,list),{kind:'next'})
 assert.deepEqual(ids(q),['a','b','d'])
 assert.equal(q.dailyFor,false)
 q=change(q,{kind:'only'},song('y'))
 assert.ok(q.finish)
 assert.equal(change(q,{kind:'finish',value:0}).finish,false)
 assert.equal(change(blank(),{kind:'only'},song('b')).dailyFor,false)
 assert.throws(()=>extend(q,{songs:[song('y')]}))
})
test('temporary requests, repeats and corrections never grow the playlist',()=>{
 const saved=collection(list)
 let q=change(saved,{kind:'enqueue'},song('d'))
 q=change(q,{kind:'enqueue'},song('x'))
 q=change(q,{kind:'enqueue'},song('d'))
 assert.deepEqual(ids(q),['a','d','x','b','c'])
 q=change(q,{kind:'play'},song('y'))
 q=change(q,{kind:'play',correcting:true},song('z'))
 assert.deepEqual(q.history.map(it=>it.song.id),['a'])
 assert.deepEqual(ids(q),['z','d','x','b','c'])
 q=change(q,{kind:'next'})
 q=change(q,{kind:'mode',query:'shuffle'})
 q=change(q,{kind:'mode',query:'order'})
 assert.deepEqual(ids(q),['d','x','b','c'])
 q=upgrade(JSON.parse(JSON.stringify(q)))
 assert.deepEqual(ids(q),['d','x','b','c'])
 for(let i=0;i<3;i++)q=change(q,{kind:'next'})
 assert.equal(q.dailyFor,false)
 q=change(q,{kind:'mode',query:'loop'})
 q=change(q,{kind:'next'})
 assert.deepEqual(ids(q),['a','b','c','d'])
 assert.deepEqual(ids(saved),['a','b','c','d'])
 assert.deepEqual(saved.promoted,[])
})

test('one saved list after many temporary requests and switching order',()=>{
 let q=collection(list,1)
 for(let i=0;i<160;i++)q=change(q,{kind:'play'},song('t'+i))
 assert.equal(q.history.length,50)
 assert.equal(q.base.length,4)
 assert.equal(q.promoted.length,0)
 q=change(q,{kind:'mode',query:'shuffle'})
 q=change(q,{kind:'mode',query:'order'})
 assert.deepEqual(ids(q),['t159','c','d'])
 q=change(q,{kind:'play'},song('d'))
 q=change(q,{kind:'play'},song('c'))
 assert.deepEqual(ids(q),['c'])
 assert.equal(q.dailyFor,false)
})

test('upgrade repairs duplicate reservations without reordering the rest',()=>{
 const q=collection(list)
 q.dailyFor=true
 delete q.promoted
 const request={song:song('d'),inserted:true,from:'点歌'}
 q.next=[request,request,...q.next.reverse()]
 const restored=upgrade(q)
 assert.deepEqual(ids(restored),['a','d','c','b'])
 assert.deepEqual(restored.promoted,['d'])
 assert.equal(restored.dailyFor,false)
 assert.deepEqual(upgrade(structuredClone(restored)),restored)
})

test('daily fallback excludes recently inserted tracks, full list returns next cycle',()=>{
 let q=change(blank(),{kind:'play'},song('a'))
 q=change(q,{kind:'enqueue'},song('d'))
 q=change(q,{kind:'next'})
 q=change(extend(q,list),{kind:'next'})
 assert.deepEqual(ids(q),['b','c'])
 assert.equal(q.base.length,4)
 assert.deepEqual(q.promoted,['a','d'])
})

test('queue mutations reject outdated or invalid targets',()=>{
 const q={...collection(list,1),revision:12}
 assert.throws(()=>change(q,{kind:'remove',value:0,revision:11}))
 assert.throws(()=>change(q,{kind:'jump',value:-1,revision:12}))
 assert.throws(()=>collection(list,5))
 assert.deepEqual(ids(change(q,{kind:'remove',value:0,revision:12})),['b','d'])
 const jumped=change(q,{kind:'jump',value:1,revision:12})
 assert.deepEqual(ids(jumped),['d'])
 assert.deepEqual(jumped.history.map(s=>s.song.id),['a','b','c'])
 assert.deepEqual(ids(q),['b','c','d'])
})
test('trace replay hides future results, including failure and retry',()=>{
 const r={ms:2400,state:'error',error:'取流失败',steps:[
  {phase:'input',at:0,ms:30,state:'ok'},
  {phase:'send',at:30,ms:90,state:'ok'},
  {phase:'output',at:120,ms:1200,state:'warn',detail:'首次未取流'},
  {phase:'send',at:1320,ms:80,state:'ok'},
  {phase:'output',at:1400,ms:1000,state:'error'},
 ]}
 const before=frame(r,300)
 assert.equal(before.state,'pending')
 assert.equal(before.error,'')
 assert.equal(before.steps[2].detail,'')
 assert.equal(before.steps[2].ms,180)
 assert.equal(before.steps[2].state,'pending')
 assert.equal(before.steps.length,3)
 assert.equal(frame(r,1380).groups.output.state,'warn')
 assert.equal(frame(r).groups.send.ms,170)
 assert.equal(frame(r).groups.output.state,'error')
 assert.equal(frame(r).error,'取流失败')
 assert.equal(r.steps[2].detail,'首次未取流')
})
test('browser history is bounded and omits user input and stream paths',()=>{
 const t=new BrowserTrace()
 for(let i=0;i<17;i++){
  const op=t.begin({kind:'speak',query:'do-not-log'},false)
  op.song({title:'歌',artist:'人',path:'/private'})
  op.step('output','确认')
  op.end()
 }
 const h=t.read()
 assert.equal(h.length,12)
 assert.equal(h[0].id,17)
 assert.equal(h[11].id,6)
 assert.doesNotMatch(JSON.stringify(h),/do-not-log|private/)
})

test('mix keeps its first phrase, respects bookings and rolls without growing the queue',()=>{
 const batch=n=>({
  name:'随便听听',songs:Array.from({length:10},(_,i)=>song(String(10*n+i))),
  mix:Array.from({length:10},(_,i)=>[2,5,8].includes(i)?{reason:'私人雷达',fresh:true}:{reason:'常听'})
 })
 const mix=collection(batch(0),0,'shuffle')
 assert.deepEqual(ids(mix),batch(0).songs.map(s=>s.id))
 let q=change(mix,{kind:'mode',query:'order'})
 assert.ok(mixing(q))
 q=change(q,{kind:'enqueue'},song('booked'))
 q=change(q,{kind:'play'},song('now'))
 assert.deepEqual(ids(q).slice(0,3),['now','booked','1'])
 for(let i=1;i<=7;i++){
  while(q.next.length)q=change(q,{kind:'next'})
  assert.ok(autoNext(q))
  assert.ok(!autoNext({...q,finish:true}))
  const last=q.current.song.id
  q=refill(q,batch(i))
  assert.equal(q.current.song.id,String(10*i))
  assert.equal(change(q,{kind:'previous'}).current.song.id,last)
 }
 assert.equal(q.history.length,50)
 assert.equal(q.base.length,10)
 assert.equal(q.next.length,9)
 assert.ok(q.history.every(t=>t.slot===0))
 assert.ok(!mixing(collection(list)))
})

test('local early skips defer a discovery without mutating the saved list',()=>{
 const q=collection({name:'随便听听',songs:[1,2,3,4,5].map(song),mix:[true,false,true,false,false].map(fresh=>({reason:'选歌',fresh}))})
 const one=tuneMix(q,true)
 assert.equal(one.skippedPicks,1)
 assert.equal(tuneMix(one,false).skippedPicks,0)
 const two=tuneMix(one,true)
 assert.deepEqual(ids(two),[1,2,4,5,3])
 assert.deepEqual(ids(q),[1,2,3,4,5])
 assert.equal(two.skippedPicks,0)
 assert.deepEqual(two.base,q.base)
 const spaced={...one,next:[...one.next,{song:song(6),fresh:true}]}
 assert.deepEqual(ids(tuneMix(spaced,true)),[1,2,4,3,5,6])
})
