import {test} from 'node:test'
import assert from 'node:assert/strict'
import {linesFor,lineAt,communityLines} from '../web/lrc.js'
import {score,canRender} from '../web/word-view.js'
import {restAt,tokensFor} from '../web/singing.js'
import {autoNext,blank,canGoBack,change,collection,cycling,upgrade} from '../web/local-queue.js'

test('LRC supports multiple stamps, offsets, fractions, credits and translation alignment',()=>{
 const rows=linesFor({
  original:'[ar:测试]\n[offset:+200]\r\n[00:03.01][01:00.115]乙\n[00:01.2]甲\n[00:03.010]和声\n[00:04.00] ',
  translation:'[00:01.100]A\n[00:03.020]B\n[00:09.0]No match'
 })
 assert.deepEqual(rows,[
  {at:1000,text:'甲',translation:'A'},
  {at:2810,end:3800,text:'乙\n和声',translation:'B'},
  {at:59915,text:'乙'}
 ])
 assert.equal(lineAt(rows,0),-1)
 assert.equal(lineAt(rows,1000),0)
 assert.equal(lineAt(rows,2810),1)
 assert.equal(lineAt(rows,500000),2)
})
test('plain text and instrumentals do not produce fictitious timestamps',()=>{
 assert.deepEqual(linesFor({instrumental:true,original:'[00:01]Music'}),[])
 assert.deepEqual(linesFor({original:'[by:owner]\n\n'}),[])
 const plain=linesFor({original:'第一行\n第二行'})
 assert.equal(plain[0].at,null)
 assert.equal(lineAt(plain,9000),-1)
})
test('word timestamps supersede LRC estimates without losing translations or a quiet beat',()=>{
 const rows=linesFor({
  original:'[00:00]作词 : 甲\n[00:00.3]作曲 : 乙\n[00:09]晨光\n[00:20]下一站',
  translation:'[00:09]Morning\n[00:20]The next stop',
  yrc:'[9600,10400](9600,180,0)晨(10200,2100,0)光\n[20200,1800](20200,670,0)下(20870,500,0)一(21370,630,0)站',
  ytranslation:'[00:09.6]Sunrise'
 })
 assert.equal(rows.length,2)
 assert.equal(rows[0].translation,'Sunrise')
 assert.equal(rows[1].translation,'The next stop')
 assert.equal(rows[0].at,9600)
 assert.equal(rows[0].end,12300)
 assert.deepEqual(tokensFor(rows[0],20200),[
  {at:9600,end:9780,text:'晨'},{at:10200,end:12300,text:'光'}
 ])
 assert.equal(lineAt(rows,9599),-1)
 assert.deepEqual(restAt(rows,-1,4800),{index:0,progress:.5})
 assert.equal(restAt(rows,0,12299),null)
 assert.deepEqual(restAt(rows,0,16250),{index:1,progress:.5})
 assert.equal(restAt(rows,1,24000),null,'never show dots in an outro')
})
test('blank stamps mark breaks, not every long note is an interlude',()=>{
 const rows=linesFor({original:'[00:01]起\n[00:14]落\n[00:17]\n[00:25]回\n[00:27]\n[00:28]来'})
 assert.equal(restAt(rows,-1,0),null)
 assert.equal(restAt(rows,0,10000),null)
 assert.deepEqual(restAt(rows,1,21000),{index:2,progress:.5})
 assert.equal(restAt(rows,2,27001),null)
 assert.equal(restAt(rows,3,31000),null)
 assert.deepEqual(tokensFor(rows[1],25000),[])
})
test('enhanced LRC markers, offsets and trailing boundaries never leak into the lyric',()=>{
 const rows=linesFor({original:'[offset:100]\n[0:4.00]<0:4.00>向<0:4.12>前<0:6.30>\n[0:12.02]走'})
 assert.equal(rows[0].text,'向前')
 assert.deepEqual(rows[0].words,[{at:3900,end:4020,text:'向'},{at:4020,end:6200,text:'前'}])
 assert.equal(rows[0].end,6200)
 assert.equal(restAt(rows,0,7020).index,1)
 assert.equal(linesFor({original:'[00:03.00]<00:02.00>字'})[0].text,'字')
})
test('broken or incomplete YRC cannot erase the base text or mistime a repeated line',()=>{
 const rows=linesFor({original:'[00:02]春风\n[00:06]苹果\n[00:10]春风',
  yrc:'[2000,600](2300,200,0)春(2100,200,0)风\n[6000,250](6000,250,0)不符\n[9900,1200](9900,300,0)春(10200,900,0)风'})
 assert.deepEqual(rows.map(l=>l.text),['春风','苹果','春风'])
 assert.deepEqual(rows.map(l=>l.at),[2000,6000,9900])
 assert.deepEqual(rows.map(l=>!!l.words),[false,false,true])
 assert.equal(linesFor({yrc:'[2000,200](2000,200,0)来'})[0].text,'来')
 assert.deepEqual(linesFor({yrc:'invalid'}),[])
})
test('line-only lyrics never turn silence into estimated word timing',()=>{
 const text='晚风，hello e\u0301 👩‍🎤\n回家'
 const words=tokensFor({at:1000,text},4600)
 assert.deepEqual(words,[])
 assert.deepEqual(tokensFor({at:null,text},4600),[])
})
test('a real final syllable ends before silence, even if the next LRC line is much later',()=>{
 const base=linesFor({original:'[00:01.346]Light up\n[00:09.18]Morning',translation:'[00:01.346]亮起来'})
 const words=[{at:1176,end:1450,text:'Light '},{at:3749,end:4753,text:'up'}]
 const line={at:1176,end:4753,text:'Light up',words}
 const next={at:8861,end:9800,text:'Morning',words:[{at:8861,end:9290,text:'Morn'},{at:9290,end:9800,text:'ing'}]}
 const rows=communityLines({lines:[line,next]},base,12000)
 assert.equal(rows[0].translation,'亮起来')
 assert.ok(canRender(rows))
 assert.ok(!canRender(base))
 assert.ok(!canRender([line,base[1]]))
 assert.equal(restAt(rows,0,4752),null)
 assert.equal(restAt(rows,0,4753).index,1)
 assert.equal(restAt(rows,0,8861),null)
 const translated=score(rows,true)
 assert.equal(translated.rows[0].words[1].startTime,3749)
 assert.equal(translated.rows[0].endTime,4753)
 assert.equal(translated.rows[0].translatedLyric,'亮起来')
 assert.equal(score(rows,false).rows[0].translatedLyric,'')
 assert.equal(communityLines({lines:[line,next]},base,5100),null)
 assert.equal(communityLines({lines:[line,next]},linesFor({original:'[00:02]另一个版本'}),12000),null)
 assert.equal(communityLines({},base,12000),null)
 assert.equal(communityLines({lines:[...base]},base,12000),null)
 assert.equal(communityLines({lines:rows},[],12000).length,2)
 const backing={...line,background:{...line,words:[words[0]]}}
 const duet=score([backing,next],true)
 assert.deepEqual(duet.indexes,[0,0,1])
 assert.deepEqual(duet.rows.map(l=>l.isBG),[false,true,false])
})
const songs=Array.from({length:105},(_,i)=>({id:String(i+1),title:'示例'+i}))
const list={songs,name:'列表'}
const mode=(q,query)=>change(q,{kind:'mode',query})
const next=q=>change(q,{kind:'next'})
test('manual next, one, stop after track, previous and full-list loop',()=>{
 const order=collection(list,104)
 assert.equal(autoNext(order),false)
 assert.equal(autoNext(mode(order,'one')),true)
 assert.equal(autoNext(change(mode(order,'one'),{kind:'finish',value:1})),false)
 assert.equal(next(mode(order,'one')).current.song.id,'1')
 const loop=mode(order,'loop')
 assert.equal(cycling(loop),true)
 assert.equal(next(loop).current.song.id,'1')
 const first=collection(list,0,'loop')
 assert.ok(canGoBack(first))
 assert.equal(change(first,{kind:'previous'}).current.song.id,'105')
 assert.throws(()=>mode(loop,'invalid'))
})
test('shuffle playlist cycles do not repeat at the boundary or bring back removed items',()=>{
 let q=mode(collection(list,20),'shuffle')
 assert.equal(q.current.slot,21)
 const removed=q.next[0].slot
 q=change(q,{kind:'remove',value:0,revision:q.revision})
 for(let j=0;j<3;j++){
  const heard=new Set()
  for(let i=0;i<104;i++){
   assert.ok(!heard.has(q.current.slot))
   assert.notEqual(q.current.slot,removed)
   heard.add(q.current.slot)
   const last=q.current.slot
   q=next(q)
   assert.notEqual(q.current.slot,last)
  }
 }
 const ordered=mode(q,'order')
 assert.deepEqual(ordered.next.map(it=>it.slot),ordered.base.filter(it=>it.slot>ordered.current.slot).map(it=>it.slot))
})
test('shuffling keeps explicit insertions at the front and restores old queues',()=>{
 const old=blank()
 delete old.mode
 delete old.base
 old.current={song:songs[0]}
 old.next=[{song:songs[1]},{song:songs[2]}]
 let q=upgrade(old)
 assert.equal(q.mode,'order')
 assert.equal(q.base.length,3)
 q=change(q,{kind:'enqueue'},{id:'X'})
 q=change(q,{kind:'enqueue'},{id:'Y'})
 q=mode(q,'shuffle')
 assert.deepEqual(q.next.slice(0,2).map(it=>it.song.id),['X','Y'])
 assert.equal(q.current.song.id,'1')
})
