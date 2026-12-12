import {test} from 'node:test'
import assert from 'node:assert/strict'
import {linesFor,lineAt} from '../web/lrc.js'
import {autoNext,blank,canGoBack,change,collection,cycling,upgrade} from '../web/local-queue.js'

test('LRC supports multiple stamps, offsets, fractions, credits and translation alignment',()=>{
 const rows=linesFor({
  original:'[ar:测试]\n[offset:+200]\r\n[00:03.01][01:00.115]乙\n[00:01.2]甲\n[00:03.010]和声\n[00:04.00] ',
  translation:'[00:01.100]A\n[00:03.020]B\n[00:09.0]No match'
 })
 assert.deepEqual(rows,[
  {at:1000,text:'甲',translation:'A'},
  {at:2810,text:'乙\n和声',translation:'B'},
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
